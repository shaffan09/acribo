// Package search provides the palette to find files, text and commands.
package search

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"github.com/sahilm/fuzzy"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/utils"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/filetree"
	"looz.ws/typstify/widgets/icons"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

// Mode is what the palette looks for. It is selected by the first character of the query.
type Mode string

const (
	Files    Mode = ""
	Commands Mode = ">"
	Text     Mode = "%"
)

const (
	maxFileResults = 50
	// minTextQuery is the number of characters which are needed to search for text along
	// with files.
	minTextQuery   = 3
	searchDebounce = 150 * time.Millisecond
	paletteWidth   = unit.Dp(640)
)

var (
	searchIcon  = icons.NewSvgIcon(icons.Search)
	commandIcon = icons.NewSvgIcon(icons.ChevronRight)
)

// Host provides the actions for the results.
type Host interface {
	// ProjectDir returns the directory to search in, or an empty string.
	ProjectDir() string
	// OpenedFiles returns the paths of the files in the tabs.
	OpenedFiles() []string
	// OpenFile opens a file, and moves the caret if line is not negative.
	OpenFile(path string, line, col int)
	Run(id keymap.ID)
}

type result struct {
	heading   string
	icon      *icons.SvgIcon
	iconColor color.NRGBA
	title     string
	detail    string
	// marks are the byte positions in title which match the query.
	marks []int
	keys  []string
	run   func()
}

// Palette searches files, text and commands.
type Palette struct {
	host   Host
	keymap *keymap.Keymap
	queue  utils.UIQueue

	visible bool
	input   widget.Editor
	focus   bool

	project  string
	files    []string
	indexed  bool
	texts    []textMatch
	textFor  string // the query of texts
	cancel   context.CancelFunc
	indexing context.CancelFunc

	results  []result
	selected int
	clicks   []widget.Clickable
	list     widget.List
	scrim    int
}

func NewPalette(host Host, km *keymap.Keymap, invalidate func()) *Palette {
	p := &Palette{host: host, keymap: km}
	p.queue.Invalidate = invalidate
	p.input.SingleLine = true
	p.input.Submit = true
	p.list.Axis = layout.Vertical
	return p
}

func (p *Palette) IsVisible() bool { return p.visible }

// Mode returns the current mode.
func (p *Palette) Mode() Mode {
	mode, _ := p.query()
	return mode
}

func (p *Palette) query() (Mode, string) {
	text := p.input.Text()
	for _, mode := range []Mode{Commands, Text} {
		if rest, ok := strings.CutPrefix(text, string(mode)); ok {
			return mode, strings.TrimSpace(rest)
		}
	}
	return Files, strings.TrimSpace(text)
}

// Open shows the palette.
func (p *Palette) Open(mode Mode) {
	p.visible = true
	p.focus = true
	p.input.SetText(string(mode))
	end := p.input.Len()
	p.input.SetCaret(end, end)

	p.stopSearch()
	p.texts, p.textFor = nil, ""
	p.index()
	p.refresh()
}

// Type inserts text at the caret.
func (p *Palette) Type(text string) {
	p.input.Insert(text)
	p.refresh()
}

// Close hides the palette.
func (p *Palette) Close() {
	p.visible = false
	p.stopSearch()
	if p.indexing != nil {
		p.indexing()
		p.indexing = nil
	}
}

func (p *Palette) stopSearch() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
}

// index lists the files in the background. The previous list is used in the meantime.
func (p *Palette) index() {
	if project := p.host.ProjectDir(); project != p.project {
		p.project = project
		p.files = nil
	}
	p.indexed = p.files != nil || p.project == ""
	if p.indexing != nil {
		p.indexing()
	}
	if p.project == "" {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	p.indexing = cancel
	project := p.project
	go func() {
		files := listFiles(ctx, project)
		p.queue.Post(func() {
			if ctx.Err() != nil {
				return
			}
			p.files, p.indexed = files, true
			p.refresh()
			p.searchText()
		})
	}()
}

// searchText looks for the query in the files in the background.
func (p *Palette) searchText() {
	mode, query := p.query()
	if query == p.textFor {
		return
	}
	p.stopSearch()
	if mode == Commands || query == "" || mode == Files && len([]rune(query)) < minTextQuery || !p.indexed {
		p.texts, p.textFor = nil, ""
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	project, files := p.project, p.files
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(searchDebounce):
		}
		matches := searchText(ctx, project, files, query)
		p.queue.Post(func() {
			if ctx.Err() != nil {
				return
			}
			p.texts, p.textFor = matches, query
			p.cancel = nil
			p.refresh()
		})
	}()
}

// refresh updates the results for the query.
func (p *Palette) refresh() {
	mode, query := p.query()
	p.results = p.results[:0]
	switch mode {
	case Commands:
		p.addCommands(query)
	case Text:
		p.addTexts(query)
	default:
		p.addFiles(query)
		p.addTexts(query)
	}

	p.selected = slices.IndexFunc(p.results, func(r result) bool { return r.run != nil })
	p.list.Position = layout.Position{}
}

func (p *Palette) addCommands(query string) {
	var titles []string
	var commands []keymap.Command
	for _, cmd := range keymap.Commands() {
		// The commands of the editor need its focus.
		if cmd.Scope != keymap.Global || cmd.ID == keymap.CommandPalette {
			continue
		}
		commands = append(commands, cmd)
		titles = append(titles, i18n.Translate(cmd.Title))
	}

	add := func(i int, marks []int) {
		cmd := commands[i]
		r := result{
			icon: commandIcon, title: titles[i], detail: i18n.Translate(cmd.Category), marks: marks,
			run: func() { p.host.Run(cmd.ID) },
		}
		if chords := p.keymap.Bindings(cmd.ID); len(chords) > 0 {
			r.keys = chords[0].Keys()
		}
		p.results = append(p.results, r)
	}
	if query == "" {
		for i := range commands {
			add(i, nil)
		}
		return
	}
	for _, match := range fuzzy.Find(query, titles) {
		add(match.Index, match.MatchedIndexes)
	}
}

func (p *Palette) addFiles(query string) {
	var matches []fileMatch
	if query == "" {
		// Show the opened files first.
		var opened []string
		for _, file := range p.host.OpenedFiles() {
			if rel, err := filepath.Rel(p.project, file); err == nil && filepath.IsLocal(rel) {
				opened = append(opened, filepath.ToSlash(rel))
			}
		}
		for _, file := range opened {
			matches = append(matches, fileMatch{path: file})
		}
		for _, file := range p.files {
			if len(matches) >= maxFileResults {
				break
			}
			if !slices.Contains(opened, file) {
				matches = append(matches, fileMatch{path: file})
			}
		}
	} else {
		matches = matchFiles(p.files, query, maxFileResults)
	}

	if len(matches) > 0 {
		p.results = append(p.results, result{heading: i18n.Translate("Files")})
	}
	for _, match := range matches {
		name := path.Base(match.path)
		dir := path.Dir(match.path)
		if dir == "." {
			dir = ""
		}
		start := len(match.path) - len(name)
		var marks []int
		for _, i := range match.indexes {
			if i >= start {
				marks = append(marks, i-start)
			}
		}
		p.results = append(p.results, result{
			icon: filetree.ChooseFileIcon(name), title: name, detail: dir, marks: marks,
			run: func() { p.host.OpenFile(p.absolute(match.path), -1, 0) },
		})
	}
}

func (p *Palette) absolute(file string) string {
	return filepath.Join(p.project, filepath.FromSlash(file))
}

func (p *Palette) addTexts(query string) {
	if query == "" || p.textFor != query || len(p.texts) == 0 {
		return
	}
	p.results = append(p.results, result{heading: i18n.Translate("Text in Files")})
	for _, match := range p.texts {
		var marks []int
		for i := range match.length {
			marks = append(marks, match.start+i)
		}
		p.results = append(p.results, result{
			icon: filetree.ChooseFileIcon(match.path), title: match.text, marks: marks,
			detail: fmt.Sprintf("%s:%d", match.path, match.line+1),
			run:    func() { p.host.OpenFile(p.absolute(match.path), match.line, match.col) },
		})
	}
}

func (p *Palette) move(delta int) {
	for i := p.selected + delta; i >= 0 && i < len(p.results); i += delta {
		if p.results[i].run == nil {
			continue
		}
		p.selected = i
		pos := p.list.Position
		if i <= pos.First {
			// Show the heading too.
			p.list.ScrollTo(max(i-1, 0))
		} else if last := pos.First + pos.Count - 1; i >= last {
			p.list.ScrollTo(pos.First + i - last + 1)
		}
		return
	}
}

func (p *Palette) accept(i int) {
	if i < 0 || i >= len(p.results) || p.results[i].run == nil {
		return
	}
	run := p.results[i].run
	p.Close()
	run()
}

// Update handles events. It has to be called in every frame before other widgets.
func (p *Palette) Update(gtx C) {
	p.queue.Run()
	if !p.visible {
		return
	}

	for {
		e, ok := gtx.Event(
			pointer.Filter{Target: &p.scrim, Kinds: pointer.Press},
			key.Filter{Focus: &p.input, Name: key.NameUpArrow},
			key.Filter{Focus: &p.input, Name: key.NameDownArrow},
			key.Filter{Focus: &p.input, Name: key.NamePageUp},
			key.Filter{Focus: &p.input, Name: key.NamePageDown},
			key.Filter{Name: key.NameEscape},
		)
		if !ok {
			break
		}
		switch e := e.(type) {
		case pointer.Event:
			p.Close()
			return
		case key.Event:
			if e.State != key.Press {
				continue
			}
			switch e.Name {
			case key.NameUpArrow:
				p.move(-1)
			case key.NameDownArrow:
				p.move(1)
			case key.NamePageUp:
				for range 8 {
					p.move(-1)
				}
			case key.NamePageDown:
				for range 8 {
					p.move(1)
				}
			case key.NameEscape:
				p.Close()
				return
			}
		}
	}

	for {
		e, ok := p.input.Update(gtx)
		if !ok {
			break
		}
		switch e.(type) {
		case widget.ChangeEvent:
			p.refresh()
			p.searchText()
		case widget.SubmitEvent:
			p.accept(p.selected)
			return
		}
	}

	for i := range min(len(p.clicks), len(p.results)) {
		if p.clicks[i].Clicked(gtx) {
			p.accept(i)
			return
		}
	}
}

// Layout draws the palette on top of the window.
func (p *Palette) Layout(gtx C, th *theme.Theme) D {
	size := gtx.Constraints.Max
	if !p.visible {
		return D{}
	}
	if p.focus {
		p.focus = false
		gtx.Execute(key.FocusCmd{Tag: &p.input})
	}

	func() {
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
		paint.Fill(gtx.Ops, color.NRGBA{A: 0x30})
		event.Op(gtx.Ops, &p.scrim)
	}()

	width := min(gtx.Dp(paletteWidth), size.X-gtx.Dp(unit.Dp(32)))
	top := min(gtx.Dp(unit.Dp(56)), size.Y/8)
	gtx.Constraints = layout.Constraints{
		Min: image.Pt(width, 0),
		Max: image.Pt(width, min(gtx.Dp(unit.Dp(480)), size.Y-2*top)),
	}

	macro := op.Record(gtx.Ops)
	dims := p.layoutPanel(gtx, th)
	call := macro.Stop()

	defer op.Offset(image.Pt((size.X-width)/2, top)).Push(gtx.Ops).Pop()
	widgets.Shadow(gtx, dims.Size, widgets.RadiusLarge)
	defer clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(widgets.RadiusLarge)).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, misc.WithAlpha(th.Bg, 0xff))
	event.Op(gtx.Ops, p) // Do not pass clicks to the scrim.
	call.Add(gtx.Ops)
	widgets.StrokeRounded(gtx, dims.Size, widgets.RadiusLarge, unit.Dp(1), widgets.LineColor(th))
	return D{Size: size}
}

func (p *Palette) layoutPanel(gtx C, th *theme.Theme) D {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return p.layoutInput(gtx, th) }),
		layout.Rigid(func(gtx C) D { return widgets.HLine(gtx, th) }),
		layout.Flexed(1, func(gtx C) D { return p.layoutResults(gtx, th) }),
		layout.Rigid(func(gtx C) D { return widgets.HLine(gtx, th) }),
		layout.Rigid(func(gtx C) D { return p.layoutHints(gtx, th) }),
	)
}

func (p *Palette) layoutInput(gtx C, th *theme.Theme) D {
	return layout.UniformInset(unit.Dp(14)).Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(10))}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return searchIcon.Layout(gtx, widgets.MutedColor(th), th.TextSize*1.25) }),
			layout.Flexed(1, func(gtx C) D {
				ed := material.Editor(th.Theme, &p.input, i18n.Translate("Search files and text"))
				ed.TextSize = th.TextSize * 1.1
				ed.HintColor = widgets.FaintColor(th)
				ed.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
				return ed.Layout(gtx)
			}),
		)
	})
}

func (p *Palette) layoutResults(gtx C, th *theme.Theme) D {
	if len(p.results) == 0 {
		mode, query := p.query()
		message := i18n.Translate("No results")
		switch {
		case mode != Commands && p.project == "":
			message = i18n.Translate("Open a project to search its files.")
		case mode != Commands && (!p.indexed || p.cancel != nil):
			message = i18n.Translate("Searching...")
		case mode == Text && query == "":
			message = i18n.Translate("Type the text to look for.")
		}
		return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize, message)
			lb.Color = widgets.MutedColor(th)
			return lb.Layout(gtx)
		})
	}

	for len(p.clicks) < len(p.results) {
		p.clicks = append(p.clicks, widget.Clickable{})
	}
	gtx.Constraints.Min.Y = 0
	return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx C) D {
		return p.list.List.Layout(gtx, len(p.results), func(gtx C, i int) D {
			return p.layoutResult(gtx, th, i)
		})
	})
}

func (p *Palette) layoutResult(gtx C, th *theme.Theme, i int) D {
	r := p.results[i]
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	if r.run == nil {
		return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(4), Left: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.85, r.heading)
			lb.Color = widgets.FaintColor(th)
			return lb.Layout(gtx)
		})
	}

	iconColor := r.iconColor
	if iconColor == (color.NRGBA{}) {
		iconColor = widgets.MutedColor(th)
		if r.keys == nil && r.icon != commandIcon {
			name, _, _ := strings.Cut(r.title, "/")
			if strings.Contains(r.detail, ":") {
				name, _, _ = strings.Cut(r.detail, ":")
			}
			iconColor = filetree.FileIconColor(th, name)
		}
	}

	inset := layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}
	return widgets.Row(gtx, th, &p.clicks[i], i == p.selected, inset, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return r.icon.Layout(gtx, iconColor, th.TextSize*1.1) }),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = 0
				gtx.Constraints.Max.X = gtx.Constraints.Max.X * 3 / 4
				return layoutMarked(gtx, th, r.title, r.marks)
			}),
			layout.Flexed(1, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.9, r.detail)
				lb.Color = widgets.FaintColor(th)
				lb.MaxLines = 1
				return lb.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = 0
				return widgets.KeyCaps(gtx, th, r.keys)
			}),
		)
	})
}

// layoutMarked draws a line of text and highlights the characters at the given positions.
func layoutMarked(gtx C, th *theme.Theme, text string, marks []int) D {
	var spans []layout.FlexChild
	add := func(part string, marked bool) {
		if part == "" {
			return
		}
		spans = append(spans, layout.Rigid(func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize, part)
			lb.MaxLines = 1
			if marked {
				lb.Color = th.ContrastBg
				lb.Font.Weight = font.SemiBold
			}
			return lb.Layout(gtx)
		}))
	}

	start, marked := 0, false
	for i := range text {
		if is := slices.Contains(marks, i); is != marked {
			add(text[start:i], marked)
			start, marked = i, is
		}
	}
	add(text[start:], marked)
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx, spans...)
}

func (p *Palette) layoutHints(gtx C, th *theme.Theme) D {
	hint := func(keys []string, text string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(5))}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return widgets.KeyCaps(gtx, th, keys) }),
				layout.Rigid(func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize*0.85, text)
					lb.Color = widgets.FaintColor(th)
					lb.MaxLines = 1
					return lb.Layout(gtx)
				}),
			)
		})
	}
	inset := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(14), Right: unit.Dp(14)}
	return inset.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(16))}.Layout(gtx,
			hint([]string{"↑", "↓"}, i18n.Translate("Select")),
			hint([]string{"↵"}, i18n.Translate("Open")),
			hint([]string{">"}, i18n.Translate("Commands")),
			hint([]string{"%"}, i18n.Translate("Only text")),
		)
	})
}
