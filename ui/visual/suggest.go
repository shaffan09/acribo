package visual

import (
	"image"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/typst/markup"
	"looz.ws/typstify/typst/richdoc"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

// Citation is an entry of the bibliography.
type Citation struct{ Key, Title string }

// suggestion is an entry of the list which is displayed while typing. The text between the
// two offsets is the typed one.
type suggestion struct {
	title, detail string
	// keywords are other names which are found too.
	keywords string
	icon     *icons.SvgIcon
	apply    func(start, end int)
}

// suggest is a list below the caret. It is opened with / for new elements, and with @ for
// references. The text after this character is the filter.
type suggest struct {
	trigger  string // empty if it is closed
	start    richdoc.Pos
	query    string
	all      []suggestion
	shown    []suggestion
	selected int
	top      int // the first visible entry
	scroll   float32
	row      int // the height of an entry
}

const visibleSuggestions = 8

func (s *suggest) close() { *s = suggest{} }

// openSuggest opens the list if one of its characters was typed before the caret.
func (v *View) openSuggest(typed string) {
	if typed != "/" && typed != "@" || v.caret != v.anchor {
		return
	}
	at := v.doc.PosAt(v.caret)
	b := &v.doc.Blocks[at.Block]
	if !b.Kind.IsText() || at.Index == 0 {
		return
	}
	items := v.doc.Items(at.Block)
	if it := items[at.Index-1]; it.Text != typed || !it.IsText() || it.Style&markup.Code != 0 {
		return
	}
	if at.Index > 1 {
		before := items[at.Index-2]
		r := []rune(before.Text)[0]
		if typed == "/" && !unicode.IsSpace(r) || before.IsText() && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return
		}
	}
	v.suggest = suggest{trigger: typed, start: richdoc.Pos{Block: at.Block, Index: at.Index - 1}}
	if typed == "@" {
		v.suggest.all = v.references()
		v.loadCitations()
	} else if b.Element == nil {
		v.suggest.all = v.newElements()
	}
	v.updateSuggest()
}

// updateSuggest filters the list, and closes it if the caret has left the filter.
func (v *View) updateSuggest() {
	s := &v.suggest
	if s.trigger == "" {
		return
	}
	at := v.doc.PosAt(v.caret)
	if v.caret != v.anchor || at.Block != s.start.Block || at.Index <= s.start.Index || !v.doc.Blocks[at.Block].Kind.IsText() {
		s.close()
		return
	}
	items := v.doc.Items(at.Block)
	var query strings.Builder
	for _, it := range items[s.start.Index+1 : at.Index] {
		query.WriteString(it.Text)
	}
	if items[s.start.Index].Text != s.trigger || strings.HasPrefix(query.String(), " ") {
		s.close()
		return
	}
	if s.shown == nil || s.query != query.String() {
		s.query, s.selected, s.top = query.String(), 0, 0
	}
	s.shown = filterSuggestions(s.all, s.query)
	s.selected = min(s.selected, max(len(s.shown)-1, 0))
	if len(s.shown) == 0 && s.query != "" {
		s.close()
	}
}

// filterSuggestions returns the entries with all words of a text. The ones whose title starts
// with it are the first.
func filterSuggestions(all []suggestion, query string) []suggestion {
	words := strings.Fields(strings.ToLower(query))
	var first, others []suggestion
	for _, s := range all {
		title := strings.ToLower(s.title)
		text := title + " " + strings.ToLower(s.detail+" "+s.keywords)
		if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
			continue
		}
		if len(words) > 0 && strings.HasPrefix(title, words[0]) {
			first = append(first, s)
		} else {
			others = append(others, s)
		}
	}
	return append(first, others...)
}

func (v *View) acceptSuggestion(index int) {
	s := v.suggest
	v.suggest.close()
	if index < len(s.shown) {
		s.shown[index].apply(v.doc.Offset(s.start), v.caret)
	}
}

// finishReference inserts the reference if its name was typed completely, before other text.
func (v *View) finishReference(text string) bool {
	s := &v.suggest
	if s.trigger != "@" || s.query == "" || text == "" {
		return false
	}
	if r := []rune(text)[0]; unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_:.", r) {
		return false
	}
	for i, it := range s.shown {
		if it.detail == "@"+s.query {
			v.acceptSuggestion(i)
			return true
		}
	}
	return false
}

// suggestKey handles a key while the list is displayed.
func (v *View) suggestKey(name key.Name) bool {
	s := &v.suggest
	if s.trigger == "" || len(s.shown) == 0 {
		return false
	}
	switch name {
	case key.NameUpArrow, key.NameDownArrow:
		delta := 1
		if name == key.NameUpArrow {
			delta = -1
		}
		s.selected = (s.selected + delta + len(s.shown)) % len(s.shown)
		s.top = min(max(s.top, s.selected-visibleSuggestions+1), s.selected)
	case key.NameReturn, key.NameEnter, key.NameTab:
		v.acceptSuggestion(s.selected)
	case key.NameEscape:
		s.close()
	default:
		return false
	}
	return true
}

// newElements returns everything which can be inserted. The English names are found too.
func (v *View) newElements() []suggestion {
	entry := func(title, keywords string, icon *icons.SvgIcon, run func()) suggestion {
		return suggestion{title: title, keywords: keywords, icon: icon, apply: func(start, end int) {
			if v.apply(v.doc.Delete(start, end)) {
				run()
			}
		}}
	}
	kind := func(kind richdoc.Kind, level int) func() {
		return func() { v.apply(v.doc.SetKind(v.caret, v.caret, kind, level)) }
	}
	source := func(source string) func() { return func() { v.insertBlock(source) } }
	list := []suggestion{}
	for level := 1; level <= 3; level++ {
		number := strconv.Itoa(level)
		list = append(list, entry(i18n.Translate("Heading %d", level), "heading "+number+" title h"+number, headingIcon, kind(richdoc.Heading, level)))
	}
	return append(list,
		entry(i18n.Translate("Table"), "table grid", tableIcon, source(richdoc.TableSource(3, 3, true))),
		entry(i18n.Translate("Image"), "image picture figure photo", imageIcon, v.insertImage),
		entry(i18n.Translate("Formula"), "formula math equation", formulaIcon, func() { v.host.EditFormula(v.caret) }),
		entry(i18n.Translate("Bullet List"), "bullet list", bulletIcon, kind(richdoc.Bullet, 0)),
		entry(i18n.Translate("Numbered List"), "numbered list", numberedIcon, kind(richdoc.Numbered, 0)),
		entry(i18n.Translate("Code Block"), "code block", codeIcon, source("```\n\n```")),
		entry(i18n.Translate("Quote"), "quote citation", quoteIcon, func() { v.apply(v.doc.ToggleQuote(v.caret)) }),
		entry(i18n.Translate("Reference"), "reference link citation label", linkIcon, v.insertReference),
		entry(i18n.Translate("Footnote"), "footnote", nil, v.insertFootnote),
		entry(i18n.Translate("Horizontal Line"), "horizontal line divider", nil, source("#line(length: 100%)")),
		entry(i18n.Translate("Page Break"), "page break", nil, source("#pagebreak()")),
		entry(i18n.Translate("Table of Contents"), "table of contents outline toc", nil, source("#outline()")),
	)
}

// insertReference opens the list with the references at the caret.
func (v *View) insertReference() {
	v.focus = true
	at := v.doc.PosAt(max(v.caret, v.anchor))
	if !v.doc.Blocks[at.Block].Kind.IsText() {
		return
	}
	text := "@"
	if at.Index > 0 && strings.TrimSpace(v.doc.Items(at.Block)[at.Index-1].Text) != "" {
		text = " @"
	}
	offset := v.doc.Offset(at)
	if v.typeText(offset, offset, text) {
		v.openSuggest("@")
	}
}

func (v *View) references() []suggestion {
	var list []suggestion
	for _, t := range v.doc.Targets() {
		s := suggestion{title: t.Title, keywords: "reference " + t.Label, apply: func(start, end int) { v.apply(v.doc.InsertReference(start, end, t)) }}
		if t.Label != "" {
			s.detail = "@" + t.Label
		}
		switch {
		case t.Kind == richdoc.Heading:
			s.icon = headingIcon
		case t.Kind == richdoc.Math:
			s.icon = formulaIcon
		default:
			e := v.doc.Blocks[t.Block].Element
			s.icon = map[markup.ElementKind]*icons.SvgIcon{markup.TableElement: tableIcon, markup.CodeElement: codeIcon}[e.Kind]
			if s.icon == nil {
				s.icon = imageIcon
			}
			name := figureName(e.Kind, v.figures[t.Block])
			s.title = strings.TrimSpace(name + " " + s.title)
		}
		list = append(list, s)
	}
	return append(list, v.citations...)
}

// loadCitations reads the bibliography in the background.
func (v *View) loadCitations() {
	if v.host.Citations == nil {
		return
	}
	src := string(v.doc.Src)
	go func() {
		citations := v.host.Citations(src)
		v.queue.Post(func() {
			v.citations = nil
			for _, c := range citations {
				v.citations = append(v.citations, suggestion{title: c.Title, detail: "@" + c.Key, keywords: "citation", icon: citationIcon, apply: func(start, end int) {
					v.apply(v.doc.InsertCitation(start, end, c.Key))
				}})
				if c.Title == "" {
					v.citations[len(v.citations)-1].title = c.Key
				}
			}
			if v.suggest.trigger == "@" {
				v.suggest.all = v.references()
				v.updateSuggest()
			}
		})
	}()
}

func (v *View) updateSuggestPointer(gtx C) {
	s := &v.suggest
	for {
		evt, ok := gtx.Event(pointer.Filter{Target: s, Kinds: pointer.Press | pointer.Move | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6}})
		if !ok {
			return
		}
		e, ok := evt.(pointer.Event)
		if !ok || s.row == 0 || len(s.shown) == 0 {
			continue
		}
		if e.Kind == pointer.Scroll {
			s.scroll += e.Scroll.Y / float32(s.row)
			rows := int(s.scroll)
			s.scroll -= float32(rows)
			s.top = max(min(s.top+rows, len(s.shown)-visibleSuggestions), 0)
			continue
		}
		index := s.top + int(e.Position.Y-float32(gtx.Dp(unit.Dp(4))))/s.row
		if index = min(max(index, 0), len(s.shown)-1); e.Kind == pointer.Press {
			v.acceptSuggestion(index)
			return
		}
		s.selected = index
	}
}

// layoutSuggest displays the list below the character which has opened it.
func (v *View) layoutSuggest(gtx C, th *theme.Theme) {
	s := &v.suggest
	if s.trigger == "" || s.start.Block >= len(v.doc.Blocks) {
		return
	}
	top, visible := v.tops[v.groupOf[s.start.Block]]
	if !visible || len(s.shown) == 0 {
		return
	}
	b := v.layoutBlock(gtx, th, s.start.Block)
	line, x := b.caret(s.start.Index)
	s.row = gtx.Dp(unit.Dp(28))
	pad, gap := gtx.Dp(unit.Dp(4)), gtx.Dp(unit.Dp(4))
	count := min(len(s.shown), visibleSuggestions)
	size := image.Pt(min(gtx.Dp(unit.Dp(340)), v.size.X), count*s.row+2*pad)
	at := image.Pt(v.left+int(b.x+x), top+int(b.y+line.y+line.descent)+gap)
	if above := top + int(b.y+line.y-line.ascent) - gap - size.Y; at.Y+size.Y > v.size.Y && above > -gtx.Dp(unit.Dp(80)) {
		at.Y = above
	}
	at.X = max(min(at.X, v.size.X-size.X-gap), 0)

	macro := op.Record(gtx.Ops)
	offset := op.Offset(at).Push(gtx.Ops)
	widgets.Shadow(gtx, size, unit.Dp(8))
	area := clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(unit.Dp(8))).Push(gtx.Ops)
	paint.Fill(gtx.Ops, misc.WithAlpha(th.Bg, 0xff))
	event.Op(gtx.Ops, s)
	pointer.CursorPointer.Add(gtx.Ops)
	for i := range count {
		index := s.top + i
		if index >= len(s.shown) {
			break
		}
		row := op.Offset(image.Pt(pad, pad+i*s.row)).Push(gtx.Ops)
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(size.X-2*pad, s.row))
		layoutSuggestion(gtx, th, s.shown[index], index == s.selected)
		row.Pop()
	}
	area.Pop()
	widgets.StrokeRounded(gtx, size, unit.Dp(8), unit.Dp(1), widgets.LineColor(th))
	offset.Pop()
	op.Defer(gtx.Ops, macro.Stop())
}

func layoutSuggestion(gtx C, th *theme.Theme, s suggestion, selected bool) D {
	size := gtx.Constraints.Max
	if selected {
		widgets.FillRounded(gtx, size, widgets.Radius, widgets.ActiveColor(th))
	}
	label := func(text string, muted bool) layout.Widget {
		return func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			lb := material.Label(th.Theme, th.TextSize, text)
			lb.MaxLines = 1
			if muted {
				lb.TextSize *= 0.85
				lb.Color = widgets.FaintColor(th)
			}
			return lb.Layout(gtx)
		}
	}
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if s.icon == nil {
					return D{Size: image.Pt(gtx.Sp(th.TextSize*1.1), 0)}
				}
				return s.icon.Layout(gtx, widgets.MutedColor(th), th.TextSize*1.1)
			}),
			layout.Flexed(1, label(s.title, false)),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(140)))
				return label(s.detail, true)(gtx)
			}),
		)
	})
}
