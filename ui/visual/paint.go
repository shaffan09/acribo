package visual

import (
	"image/color"
	"strconv"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/typst/markup"
	"acribo/typst/richdoc"
	"acribo/ui/formula"
	"acribo/widgets"
)

// paintGroup displays the blocks of a group between two heights, with the selection.
func (v *View) paintGroup(gtx C, th *theme.Theme, l *groupLayout, index int, caret, anchor richdoc.Pos, focused bool, from, to float32) {
	first := v.groups[index].first
	b := &v.doc.Blocks[first]
	radius := float32(gtx.Dp(unit.Dp(6)))
	thin := float32(max(1, gtx.Dp(unit.Dp(1))))
	if !l.card.empty() {
		fillRect(gtx.Ops, l.card.x0, l.card.y0, l.card.x1, l.card.y1, radius, misc.WithAlpha(th.Fg, 0x0a))
		if name := b.Element.Name; name != "" {
			v.paintLabel(gtx, th, name, l.card.x1-radius, l.card.y0+radius, 1)
		}
	}
	if !l.bar.empty() {
		fillRect(gtx.Ops, l.bar.x0, l.bar.y0, l.bar.x1, l.bar.y1, 0, misc.WithAlpha(th.Fg, 0x40))
	}
	if b.Element != nil && b.Element.Table != nil {
		for _, s := range b.Element.Table.Sections {
			fillRect(gtx.Ops, l.columns[0], l.rows[s.First], l.columns[len(l.columns)-1], l.rows[min(s.Last, len(l.rows)-1)], 0, misc.WithAlpha(th.Fg, 0x0c))
		}
	}

	selection := misc.WithAlpha(th.ContrastBg, 0x50)
	if !focused {
		selection = misc.WithAlpha(th.ContrastBg, 0x30)
	}
	for i := range l.blocks {
		p := &l.blocks[i]
		if p.area.y1 < from || p.area.y0 > to {
			continue
		}
		if v.doc.IsPartSelected(caret, anchor, first+i) {
			fillRect(gtx.Ops, p.area.x0, p.area.y0, p.area.x1, p.area.y1, 0, selection)
		}
		area := clip.Rect(rectangle(p.area.x0, p.area.y0-p.area.y1, 2*p.area.x1+1, 2*p.area.y1)).Push(gtx.Ops)
		stack := op.Affine(f32.AffineId().Offset(f32.Pt(p.x, p.y))).Push(gtx.Ops)
		v.paintBlock(gtx, th, p.blockLayout, first+i, caret, anchor, focused, selection)
		stack.Pop()
		area.Pop()
	}
	if b.Element != nil && b.Element.Table != nil {
		alpha := uint8(0x50)
		if b.Element.Table.NoStroke || b.Element.Table.Name == "grid" {
			alpha = 0x1c
		}
		line := misc.WithAlpha(th.Fg, alpha)
		for i, p := range b.Element.Parts {
			if a := l.blocks[i].area; p.RowSpan > 0 && a.y1+thin >= from && a.y0 <= to {
				fillRect(gtx.Ops, a.x0, a.y1, a.x1+thin, a.y1+thin, 0, line)
				fillRect(gtx.Ops, a.x1, a.y0, a.x1+thin, a.y1, 0, line)
				if p.Row == 0 {
					fillRect(gtx.Ops, a.x0, a.y0, a.x1, a.y0+thin, 0, line)
				}
				if p.Col == 0 {
					fillRect(gtx.Ops, a.x0, a.y0+thin, a.x0+thin, a.y1, 0, line)
				}
			}
		}
	}
}

// paintLabel displays a small text at a position: at its right if align is 1.
func (v *View) paintLabel(gtx C, th *theme.Theme, label string, x, y, align float32) {
	glyphs := v.shapeLabel(gtx, th, label)
	ascent := float32(0)
	for _, g := range glyphs {
		ascent = max(ascent, px(g.Ascent))
	}
	paintGlyphs(gtx.Ops, th.Shaper, glyphs, x-v.labelWidth(gtx, th, label)*align, y+ascent, widgets.FaintColor(th))
}

func (v *View) shapeLabel(gtx C, th *theme.Theme, label string) []text.Glyph {
	style := textStyle{face: th.Face, size: float32(gtx.Sp(th.TextSize * 0.85))}
	f, size := style.font(0, false)
	return v.shaper.shape(f, size, label)
}

func (v *View) labelWidth(gtx C, th *theme.Theme, label string) float32 {
	width := float32(0)
	for _, g := range v.shapeLabel(gtx, th, label) {
		width += px(g.Advance)
	}
	return width
}

// paintPlaceholder displays an image which is not available, or a divider.
func (v *View) paintPlaceholder(gtx C, th *theme.Theme, l *blockLayout) {
	x0, y0, x1, y1 := l.origin.X, l.origin.Y, l.origin.X+l.size.X, l.origin.Y+l.size.Y
	if !l.isDivider {
		fillRect(gtx.Ops, x0, y0, x1, y1, float32(gtx.Dp(unit.Dp(6))), misc.WithAlpha(th.Fg, 0x0c))
		v.paintLabel(gtx, th, chipText(l.label), (x0+x1)/2, (y0+y1)/2-float32(gtx.Sp(th.TextSize*0.55)), 0.5)
		return
	}
	middle, thin := (y0+y1)/2, float32(max(1, gtx.Dp(unit.Dp(1))))
	line := misc.WithAlpha(th.Fg, 0x50)
	if l.label == "" {
		fillRect(gtx.Ops, x0, middle, x1, middle+thin, 0, line)
		return
	}
	gap := v.labelWidth(gtx, th, l.label)/2 + float32(gtx.Dp(unit.Dp(12)))
	fillRect(gtx.Ops, x0, middle, (x0+x1)/2-gap, middle+thin, 0, line)
	fillRect(gtx.Ops, (x0+x1)/2+gap, middle, x1, middle+thin, 0, line)
	v.paintLabel(gtx, th, l.label, (x0+x1)/2, middle-float32(gtx.Sp(th.TextSize*0.55)), 0.5)
}

// paintBlock displays a block with the selection.
func (v *View) paintBlock(gtx C, th *theme.Theme, l *blockLayout, index int, caret, anchor richdoc.Pos, focused bool, selection color.NRGBA) {
	size := v.doc.Len(index)
	if l.kind == richdoc.Source {
		fill := misc.WithAlpha(th.Fg, 0x0a)
		fillRect(gtx.Ops, 0, l.cardTop, float32(v.width), l.cardBottom, float32(gtx.Dp(unit.Dp(6))), fill)
	}
	v.paintMatches(gtx, l, index)
	if !v.doc.IsPartSelected(caret, anchor, index) {
		start, end := v.doc.Span(caret, anchor, index)
		first, last := min(caret.Block, anchor.Block), max(caret.Block, anchor.Block)
		continues := first <= index && index < last && v.doc.Blocks[index].Element == nil
		v.paintSelection(gtx, l, start, end, continues, selection)
	}

	switch {
	case l.image == nil && l.size.X > 0 && l.formula == nil:
		v.paintPlaceholder(gtx, th, l)
	case l.image != nil:
		scale := l.scale
		if scale == 0 {
			scale = 1
		}
		stack := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(scale, scale)).Offset(l.origin)).Push(gtx.Ops)
		area := clip.Rect{Max: l.image.Size()}.Push(gtx.Ops)
		l.image.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		area.Pop()
		stack.Pop()
	case l.formula != nil:
		stack := op.Affine(f32.AffineId().Offset(l.origin)).Push(gtx.Ops)
		l.formula.Paint(gtx.Ops, th.Shaper, formula.ThemeColors(th))
		stack.Pop()
	}
	if l.kind.IsList() {
		v.paintMarker(gtx, th, l, index)
	}
	if len(l.prefix) > 0 {
		width := float32(0)
		for _, g := range l.prefix {
			width += px(g.Advance)
		}
		paintGlyphs(gtx.Ops, th.Shaper, l.prefix, l.lines[0].stops[0]-width, l.lines[0].y, widgets.MutedColor(th))
	}
	for i := range l.lines {
		v.paintLine(gtx, th, l, &l.lines[i])
	}

	if caret != anchor || caret.Block != index {
		return
	}
	if size == 0 && focused {
		v.paintHint(gtx, th, l, index)
	}
	if focused && formula.Blink(gtx, v.blinkStart) {
		line, x := l.caret(caret.Index)
		width := float32(max(1, gtx.Dp(unit.Dp(1.5))))
		fillRect(gtx.Ops, x-width/2, line.y-line.ascent, x+width/2, line.y+line.descent, 0, th.ContrastBg)
	}
}

func (v *View) paintSelection(gtx C, l *blockLayout, start, end int, continues bool, fill color.NRGBA) {
	if start == end && !continues {
		return
	}
	if len(l.lines) == 0 {
		if start < end {
			fillRect(gtx.Ops, l.origin.X-2, l.origin.Y-2, l.origin.X+l.size.X+2, l.origin.Y+l.size.Y+2, 3, fill)
		}
		return
	}
	for i, line := range l.lines {
		if line.to() < start || line.from > end {
			continue
		}
		x0 := line.stops[max(start-line.from, 0)]
		x1 := line.stops[min(end, line.to())-line.from]
		if end > line.to() || continues && i == len(l.lines)-1 {
			x1 += float32(gtx.Dp(unit.Dp(4))) // the line break
		}
		fillRect(gtx.Ops, x0, line.y-line.ascent, x1, line.y+line.descent, 0, fill)
	}
}

func (v *View) paintMarker(gtx C, th *theme.Theme, l *blockLayout, index int) {
	first := &l.lines[0]
	if v.doc.Blocks[index].Kind == richdoc.Bullet {
		r := float32(gtx.Dp(unit.Dp(2.5)))
		x, y := l.markerX-r*2, first.y-first.ascent*0.32
		if v.doc.Blocks[index].Level%2 == 0 {
			fillRect(gtx.Ops, x-r, y-r/3, x+r, y+r/3, 0, th.Fg)
		} else {
			fillRect(gtx.Ops, x-r, y-r, x+r, y+r, r, th.Fg)
		}
		return
	}
	style := textStyle{face: th.Face, size: float32(gtx.Sp(th.TextSize * 1.15))}
	f, size := style.font(0, false)
	glyphs := v.shaper.shape(f, size, strconv.Itoa(v.numbers[index])+".")
	width := float32(0)
	for _, g := range glyphs {
		width += px(g.Advance)
	}
	paintGlyphs(gtx.Ops, th.Shaper, glyphs, l.markerX-width, first.y, th.Fg)
}

func (v *View) paintHint(gtx C, th *theme.Theme, l *blockLayout, index int) {
	hint := ""
	switch v.doc.Blocks[index].Kind {
	case richdoc.Empty:
		hint = i18n.Translate("Write, or type = for a heading, - for a list, or # for code.")
	case richdoc.Heading:
		hint = i18n.Translate("Heading")
	case richdoc.Quote:
		hint = i18n.Translate("Quote")
	case richdoc.Caption:
		hint = i18n.Translate("Caption")
	default:
		return
	}
	line := &l.lines[0]
	style := textStyle{face: th.Face, size: line.ascent}
	f, size := style.font(0, false)
	paintGlyphs(gtx.Ops, th.Shaper, v.shaper.shape(f, size, hint), line.stops[0], line.y, misc.WithAlpha(th.Fg, 0x60))
}

// paintNote displays the marker of a comment, a small speech bubble.
func paintNote(gtx C, th *theme.Theme, p piece, line *line) {
	fill := misc.WithAlpha(th.Fg, 0x50)
	if p.cite {
		fill = color.NRGBA{R: 0xe8, G: 0xa3, B: 0x17, A: 0xff}
	}
	size := p.width * 0.72
	x0, y1 := p.x+(p.width-size)/2, line.y-size*0.1
	y0 := y1 - size*0.72
	fillRect(gtx.Ops, x0, y0, x0+size, y1, size*0.2, fill)
	var tail clip.Path
	tail.Begin(gtx.Ops)
	tail.MoveTo(f32.Pt(x0+size*0.2, y1-1))
	tail.LineTo(f32.Pt(x0+size*0.55, y1-1))
	tail.LineTo(f32.Pt(x0+size*0.2, y1+size*0.28))
	tail.Close()
	paint.FillShape(gtx.Ops, fill, clip.Outline{Path: tail.End()}.Op())
	for i := range 3 {
		x, y, r := x0+size*(0.26+0.24*float32(i)), (y0+y1)/2, max(size*0.06, 1)
		fillRect(gtx.Ops, x-r, y-r, x+r, y+r, r, misc.WithAlpha(th.Bg, 0xff))
	}
}

func (v *View) paintLine(gtx C, th *theme.Theme, l *blockLayout, line *line) {
	thin := float32(max(1, gtx.Dp(unit.Dp(1))))
	radius := float32(gtx.Dp(unit.Dp(4)))
	for _, p := range line.pieces {
		fg, x := th.Fg, p.x
		switch {
		case p.formula != nil:
			stack := op.Affine(f32.AffineId().Offset(f32.Pt(p.x, line.y-float32(p.formula.Baseline())))).Push(gtx.Ops)
			p.formula.Paint(gtx.Ops, th.Shaper, formula.ThemeColors(th))
			stack.Pop()
			continue
		case p.kind == markup.Comment:
			paintNote(gtx, th, p, line)
			continue
		case p.chip:
			fg = widgets.MutedColor(th)
			fill := misc.WithAlpha(th.Fg, 0x10)
			switch {
			case p.missing:
				fg, fill = widgets.DangerColor, misc.WithAlpha(widgets.DangerColor, 0x18)
			case p.kind == markup.Reference || p.cite:
				fg, fill = th.ContrastBg, misc.WithAlpha(th.ContrastBg, 0x18)
			}
			fillRect(gtx.Ops, p.x+thin, line.y-line.ascent*0.95, p.x+p.width-thin, line.y+line.descent*0.95, radius, fill)
			width := float32(0)
			for _, g := range p.glyphs {
				width += px(g.Advance)
			}
			x += (p.width - width) / 2
		case p.style&markup.Highlight != 0:
			fill := color.NRGBA{R: 0xff, G: 0xd6, A: 0x70}
			if th.Bg.R < 128 {
				fill.A = 0x30 // The text is bright.
			}
			fillRect(gtx.Ops, p.x, line.y-line.ascent*0.95, p.x+p.width, line.y+line.descent*0.95, 0, fill)
		case p.style&markup.Code != 0:
			fillRect(gtx.Ops, p.x-thin, line.y-line.ascent*0.95, p.x+p.width+thin, line.y+line.descent*0.95, radius, misc.WithAlpha(th.Fg, 0x12))
		case l.kind.IsCode():
			fg = widgets.MutedColor(th)
		}
		if p.style&markup.Link != 0 {
			fg = th.ContrastBg
		}
		y := line.y
		if p.style&markup.Super != 0 {
			y -= line.ascent * 0.35
		} else if p.style&markup.Sub != 0 {
			y += line.descent * 0.5
		}
		paintGlyphs(gtx.Ops, th.Shaper, p.glyphs, x, y, fg)
		if p.style&(markup.Underline|markup.Link) != 0 {
			y := line.y + line.descent*0.4
			fillRect(gtx.Ops, p.x, y, p.x+p.width, y+thin, 0, fg)
		}
		if p.style&markup.Strike != 0 {
			y := line.y - line.ascent*0.3
			fillRect(gtx.Ops, p.x, y, p.x+p.width, y+thin, 0, fg)
		}
	}
}
