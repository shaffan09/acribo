package widgets

import (
	"image"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
)

// drop is an area next to a button, on top of all other widgets.
type drop struct {
	width           unit.Dp
	alignEnd, above bool
	shift           int
	// scrim receives the events of the pointer outside of the area, and panel the ones inside.
	scrim, panel event.Tag
}

// layout lays out the content next to a button with the size.
func (d drop) layout(gtx C, th *theme.Theme, button image.Point, content layout.Widget) {
	macro := op.Record(gtx.Ops)
	scrim := clip.Rect{Min: image.Pt(-1e6, -1e6), Max: image.Pt(1e6, 1e6)}.Push(gtx.Ops)
	event.Op(gtx.Ops, d.scrim)
	scrim.Pop()

	panel := op.Record(gtx.Ops)
	size := d.layoutPanel(gtx, th, content)
	call := panel.Stop()

	gap := gtx.Dp(unit.Dp(4))
	pos := image.Pt(0, button.Y+gap)
	if d.alignEnd {
		pos.X = button.X - size.X
	}
	if d.above {
		pos.Y = -size.Y - gap
	}
	pos.X += d.shift
	offset := op.Offset(pos).Push(gtx.Ops)
	call.Add(gtx.Ops)
	offset.Pop()
	op.Defer(gtx.Ops, macro.Stop())
}

func (d drop) layoutPanel(gtx C, th *theme.Theme, content layout.Widget) image.Point {
	width := d.width
	if width == 0 {
		width = unit.Dp(220)
	}
	gtx.Constraints = layout.Constraints{
		Min: image.Pt(gtx.Dp(width), 0),
		Max: image.Pt(gtx.Dp(width), gtx.Dp(unit.Dp(380))),
	}
	macro := op.Record(gtx.Ops)
	dims := content(gtx)
	call := macro.Stop()

	Shadow(gtx, dims.Size, unit.Dp(8))
	defer clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(unit.Dp(8))).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, misc.WithAlpha(th.Bg, 0xff))
	event.Op(gtx.Ops, d.panel)
	call.Add(gtx.Ops)
	StrokeRounded(gtx, dims.Size, unit.Dp(8), unit.Dp(1), LineColor(th))
	return dims.Size
}

// DropPanel shows widgets next to a button, like DropMenu shows a list of items.
type DropPanel struct {
	Width unit.Dp
	// AlignEnd aligns the right edges of the panel and the button instead of the left ones.
	AlignEnd bool
	// Above shows the panel above the button.
	Above bool

	open bool
}

func (p *DropPanel) IsOpen() bool { return p.open }

func (p *DropPanel) Toggle() { p.open = !p.open }

// Layout lays out the button, and the panel if it is open. It is closed with Escape, or by
// pressing the pointer anywhere else.
func (p *DropPanel) Layout(gtx C, th *theme.Theme, button, content layout.Widget) D {
	for p.open {
		e, ok := gtx.Event(
			pointer.Filter{Target: &p.open, Kinds: pointer.Press},
			key.Filter{Name: key.NameEscape},
		)
		if !ok {
			break
		}
		if e, ok := e.(key.Event); ok && e.State != key.Press {
			continue
		}
		p.open = false
	}
	dims := button(gtx)
	if p.open {
		drop{width: p.Width, alignEnd: p.AlignEnd, above: p.Above, scrim: &p.open, panel: p}.layout(gtx, th, dims.Size, content)
	}
	return dims
}
