package visual

import (
	"image/color"
	"strconv"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/typst/markup"
	"looz.ws/typstify/typst/richdoc"
	"looz.ws/typstify/ui/formula"
	"looz.ws/typstify/widgets"
)

// paintBlock displays a block with the selection between from and to.
func (v *View) paintBlock(gtx C, th *theme.Theme, l *blockLayout, index int, from, to richdoc.Pos, focused bool) {
	size := v.doc.Len(index)
	start, end := 0, 0
	if from != to && from.Block <= index && index <= to.Block {
		end = size
		if from.Block == index {
			start = from.Index
		}
		if to.Block == index {
			end = to.Index
		}
	}
	selection := misc.WithAlpha(th.ContrastBg, 0x50)
	if !focused {
		selection = misc.WithAlpha(th.ContrastBg, 0x30)
	}

	if l.kind == richdoc.Source {
		fill := misc.WithAlpha(th.Fg, 0x0a)
		fillRect(gtx.Ops, 0, l.cardTop, float32(v.width), l.cardBottom, float32(gtx.Dp(unit.Dp(6))), fill)
	}
	continues := from != to && from.Block <= index && index < to.Block
	v.paintSelection(gtx, l, start, end, continues, selection)

	switch {
	case l.image != nil:
		stack := op.Affine(f32.AffineId().Offset(l.origin)).Push(gtx.Ops)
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
	for i := range l.lines {
		v.paintLine(gtx, th, l, &l.lines[i])
	}

	if from != to || to.Block != index {
		return
	}
	if size == 0 && focused {
		v.paintHint(gtx, th, l, index)
	}
	if focused && formula.Blink(gtx, v.blinkStart) {
		line, x := l.caret(to.Index)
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
	default:
		return
	}
	line := &l.lines[0]
	style := textStyle{face: th.Face, size: line.ascent}
	f, size := style.font(0, false)
	paintGlyphs(gtx.Ops, th.Shaper, v.shaper.shape(f, size, hint), line.stops[0], line.y, misc.WithAlpha(th.Fg, 0x60))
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
		case p.chip:
			fg = widgets.MutedColor(th)
			fill := misc.WithAlpha(th.Fg, 0x10)
			if p.kind == markup.Reference {
				fg, fill = th.ContrastBg, misc.WithAlpha(th.ContrastBg, 0x18)
			}
			fillRect(gtx.Ops, p.x+thin, line.y-line.ascent*0.95, p.x+p.width-thin, line.y+line.descent*0.95, radius, fill)
			width := float32(0)
			for _, g := range p.glyphs {
				width += px(g.Advance)
			}
			x += (p.width - width) / 2
		case p.style&markup.Code != 0:
			fillRect(gtx.Ops, p.x-thin, line.y-line.ascent*0.95, p.x+p.width+thin, line.y+line.descent*0.95, radius, misc.WithAlpha(th.Fg, 0x12))
		case l.kind == richdoc.Source:
			fg = widgets.MutedColor(th)
		}
		if p.style&markup.Link != 0 {
			fg = th.ContrastBg
		}
		paintGlyphs(gtx.Ops, th.Shaper, p.glyphs, x, line.y, fg)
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
