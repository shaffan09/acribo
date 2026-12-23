package visual

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/typst/richdoc"
	"looz.ws/typstify/widgets"
)

// finder searches the displayed text, and replaces it.
type finder struct {
	open           bool
	focus          bool
	input, replace widget.Editor
	matchCase      bool

	matches []richdoc.Match
	current int
	// blocks are the indexes of the first match of every block.
	blocks map[int]int
	// The matches belong to this document and text.
	doc      *richdoc.Doc
	query    string
	withCase bool

	caseBtn, prevBtn, nextBtn, replaceBtn, allBtn, closeBtn widgets.IconButton
}

// OpenFind displays the search bar with the selected text.
func (v *View) OpenFind() {
	f := &v.find
	f.open, f.focus = true, true
	f.input.SingleLine, f.input.Submit = true, true
	f.replace.SingleLine, f.replace.Submit = true, true
	from, to := v.doc.PosAt(min(v.caret, v.anchor)), v.doc.PosAt(max(v.caret, v.anchor))
	if from.Block == to.Block && from != to && v.doc.Blocks[from.Block].Kind.IsText() {
		var text strings.Builder
		for _, it := range v.doc.Items(from.Block)[from.Index:to.Index] {
			text.WriteString(it.Text)
		}
		f.input.SetText(text.String())
	}
	f.input.SetCaret(f.input.Len(), 0)
}

func (v *View) closeFind() {
	v.find.open = false
	v.find.doc, v.find.matches, v.find.blocks = nil, nil, nil
	v.focus = true
}

// refreshFind searches again after a change. The current match is the first one after the
// selection, or the selected one.
func (v *View) refreshFind() (changed bool) {
	f := &v.find
	query := f.input.Text()
	if !f.open || f.doc == v.doc && f.query == query && f.withCase == f.matchCase {
		return false
	}
	changed = f.query != query || f.withCase != f.matchCase
	f.doc, f.query, f.withCase = v.doc, query, f.matchCase
	f.matches = v.doc.Find(query, f.matchCase)
	f.blocks = make(map[int]int)
	for i, m := range f.matches {
		if _, ok := f.blocks[m.Block]; !ok {
			f.blocks[m.Block] = i
		}
	}
	f.current = v.matchFrom(min(v.caret, v.anchor))
	return changed
}

// matchFrom returns the first match after an offset, or the first one of the document.
func (v *View) matchFrom(offset int) int {
	at := v.doc.PosAt(offset)
	for i, m := range v.find.matches {
		if m.Block > at.Block || m.Block == at.Block && m.From >= at.Index {
			return i
		}
	}
	return 0
}

// selectMatch selects a match. The index may be outside of the list by one.
func (v *View) selectMatch(index int) {
	f := &v.find
	if len(f.matches) == 0 {
		return
	}
	f.current = (index + len(f.matches)) % len(f.matches)
	m := f.matches[f.current]
	v.selectRange(v.doc.Offset(richdoc.Pos{Block: m.Block, Index: m.To}), v.doc.Offset(richdoc.Pos{Block: m.Block, Index: m.From}))
}

func (v *View) isMatchSelected() bool {
	f := &v.find
	if f.current >= len(f.matches) {
		return false
	}
	m := f.matches[f.current]
	return v.doc.PosAt(min(v.caret, v.anchor)) == richdoc.Pos{Block: m.Block, Index: m.From} && v.doc.PosAt(max(v.caret, v.anchor)) == richdoc.Pos{Block: m.Block, Index: m.To}
}

// stepMatch selects the next or the previous match.
func (v *View) stepMatch(delta int) {
	if !v.isMatchSelected() {
		v.find.current = v.matchFrom(min(v.caret, v.anchor))
		if delta > 0 {
			delta = 0
		}
	}
	v.selectMatch(v.find.current + delta)
}

func (v *View) replaceMatch() {
	f := &v.find
	if !v.isMatchSelected() {
		v.stepMatch(1)
		return
	}
	if v.apply(v.doc.ReplaceMatches(f.matches[f.current:f.current+1], f.replace.Text())) {
		v.refreshFind()
		v.selectMatch(v.matchFrom(v.caret))
	}
}

func (v *View) replaceAllMatches() {
	f := &v.find
	if v.apply(v.doc.ReplaceMatches(f.matches, f.replace.Text())) {
		return
	}
	// Some of them can't be replaced, so every block is changed alone.
	for end := len(f.matches); end > 0; {
		start := f.blocks[f.matches[end-1].Block]
		v.apply(v.doc.ReplaceMatches(f.matches[start:end], f.replace.Text()))
		end = start
	}
}

func (v *View) updateFind(gtx C) {
	f := &v.find
	if f.focus {
		f.focus = false
		gtx.Execute(key.FocusCmd{Tag: &f.input})
	}
	for {
		evt, ok := gtx.Event(
			key.Filter{Focus: &f.input, Name: key.NameEscape}, key.Filter{Focus: &f.replace, Name: key.NameEscape},
			key.Filter{Focus: &f.input, Name: key.NameReturn, Required: key.ModShift},
			key.Filter{Focus: &f.input, Name: key.NameTab}, key.Filter{Focus: &f.replace, Name: key.NameTab, Optional: key.ModShift},
		)
		if !ok {
			break
		}
		e, ok := evt.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		switch e.Name {
		case key.NameEscape:
			v.closeFind()
			return
		case key.NameReturn:
			v.stepMatch(-1)
		case key.NameTab:
			next := &f.input
			if gtx.Focused(&f.input) {
				next = &f.replace
			}
			gtx.Execute(key.FocusCmd{Tag: next})
		}
	}
	submitted := func(ed *widget.Editor) bool {
		result := false
		for {
			evt, ok := ed.Update(gtx)
			if !ok {
				return result
			}
			if _, ok := evt.(widget.SubmitEvent); ok {
				result = true
			}
		}
	}
	find, replace := submitted(&f.input), submitted(&f.replace)
	if f.caseBtn.Clicked(gtx) {
		f.matchCase = !f.matchCase
	}
	if v.refreshFind() {
		v.selectMatch(f.current)
		find = false
	}
	if find || f.nextBtn.Clicked(gtx) {
		v.stepMatch(1)
	}
	if f.prevBtn.Clicked(gtx) {
		v.stepMatch(-1)
	}
	if v.editor.CanEdit() {
		if replace || f.replaceBtn.Clicked(gtx) {
			v.replaceMatch()
		}
		if f.allBtn.Clicked(gtx) {
			v.replaceAllMatches()
		}
	}
	if f.closeBtn.Clicked(gtx) {
		v.closeFind()
	}
}

func (v *View) layoutFind(gtx C, th *theme.Theme) D {
	f := &v.find
	if !f.open {
		return D{}
	}
	v.updateFind(gtx)
	v.refreshFind()
	count := i18n.Translate("No results")
	// The names have to be the same as in the search bar of the source code.
	if currentMatch, matchCount := f.current, len(f.matches); matchCount > 0 {
		count = i18n.Translate("%d of %d", currentMatch+1, matchCount)
	}
	field := func(ed *widget.Editor, hint string) layout.Widget {
		return func(gtx C) D {
			gtx.Constraints = layout.Constraints{Min: image.Pt(gtx.Dp(unit.Dp(190)), 0), Max: image.Pt(gtx.Dp(unit.Dp(190)), gtx.Constraints.Max.Y)}
			border := widgets.LineColor(th)
			if gtx.Focused(ed) {
				border = misc.WithAlpha(th.ContrastBg, 0xa0)
			}
			inset := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}
			return widgets.CardStyle{Border: border, Radius: widgets.Radius, Inset: inset}.Layout(gtx, func(gtx C) D {
				style := material.Editor(th.Theme, ed, hint)
				style.HintColor = widgets.FaintColor(th)
				style.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
				return style.Layout(gtx)
			})
		}
	}
	edit := func(w layout.Widget) layout.Widget {
		return func(gtx C) D {
			if len(f.matches) == 0 || !v.editor.CanEdit() {
				gtx = gtx.Disabled()
			}
			return w(gtx)
		}
	}
	dims := layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(18), Right: unit.Dp(10)}.Layout(gtx, func(gtx C) D {
		return widgets.Flow{Gap: unit.Dp(2)}.Layout(gtx,
			field(&f.input, i18n.Translate("Find")),
			v.iconButton(th, &f.caseBtn, caseIcon, i18n.Translate("Match Case"), "", f.matchCase),
			v.iconButton(th, &f.prevBtn, upIcon, i18n.Translate("Previous Match"), "", false),
			v.iconButton(th, &f.nextBtn, nextIcon, i18n.Translate("Next Match"), "", false),
			func(gtx C) D {
				gtx.Constraints.Min = image.Pt(gtx.Dp(unit.Dp(76)), 0)
				lb := material.Label(th.Theme, th.TextSize*0.9, count)
				lb.Color = widgets.MutedColor(th)
				lb.MaxLines = 1
				return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, lb.Layout)
			},
			field(&f.replace, i18n.Translate("Replace with")),
			edit(v.iconButton(th, &f.replaceBtn, replaceIcon, i18n.Translate("Replace"), "", false)),
			edit(v.iconButton(th, &f.allBtn, replaceAllIcon, i18n.Translate("Replace All"), "", false)),
			func(gtx C) D { return layoutSeparator(gtx, th) },
			v.iconButton(th, &f.closeBtn, closeIcon, i18n.Translate("Close"), "", false),
		)
	})
	line := float32(max(1, gtx.Dp(unit.Dp(1))))
	stack := op.Offset(image.Point{}).Push(gtx.Ops)
	fillRect(gtx.Ops, 0, float32(dims.Size.Y)-line, float32(gtx.Constraints.Max.X), float32(dims.Size.Y), 0, widgets.LineColor(th))
	stack.Pop()
	return D{Size: image.Pt(gtx.Constraints.Max.X, dims.Size.Y)}
}

var matchColor = color.NRGBA{R: 0xff, G: 0x90, A: 0x60}

// paintMatches marks the places with the searched text in a block.
func (v *View) paintMatches(gtx C, l *blockLayout, block int) {
	f := &v.find
	i, ok := f.blocks[block]
	if !ok || f.doc != v.doc {
		return
	}
	for ; i < len(f.matches) && f.matches[i].Block == block; i++ {
		v.paintSelection(gtx, l, f.matches[i].From, f.matches[i].To, false, matchColor)
	}
}
