package widgets

import (
	"image"
	"image/color"

	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/oligo/gioview/theme"
)

// Dock is a panel at the left or right side of the main area which can be resized by
// dragging its inner edge.
type Dock struct {
	Width    unit.Dp
	MinWidth unit.Dp
	MaxWidth unit.Dp

	drag    gesture.Drag
	hover   gesture.Hover
	startX  float32
	resized bool
}

const dockHandleWidth = unit.Dp(6)

// Resized reports whether the user has finished to resize the dock since the last call.
func (d *Dock) Resized() bool {
	resized := d.resized
	d.resized = false
	return resized
}

// Update handles dragging and returns the width in pixels, which is at most available.
func (d *Dock) Update(gtx C, right bool, available int) int {
	minWidth := gtx.Dp(d.MinWidth)
	width := min(max(gtx.Dp(d.Width), minWidth), max(available, minWidth))

	var last *pointer.Event
	for {
		e, ok := d.drag.Update(gtx.Metric, gtx.Source, gesture.Horizontal)
		if !ok {
			break
		}
		switch e.Kind {
		case pointer.Press:
			d.startX = e.Position.X
		case pointer.Drag:
			last = &e
		case pointer.Release, pointer.Cancel:
			d.resized = true
		}
	}
	if last == nil {
		return width
	}

	// The position is relative to the handle, which has followed the previous events.
	delta := int(last.Position.X - d.startX)
	if right {
		delta = -delta
	}
	maxWidth := max(min(available, gtx.Dp(d.MaxWidth)), minWidth)
	width = min(max(width+delta, minWidth), maxWidth)
	d.Width = gtx.Metric.PxToDp(width)
	return width
}

// Layout lays out w with the given width in pixels, as returned by Update.
func (d *Dock) Layout(gtx C, th *theme.Theme, right bool, width int, bg color.NRGBA, w layout.Widget) D {
	size := image.Pt(width, gtx.Constraints.Max.Y)
	gtx.Constraints = layout.Exact(size)
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, bg)

	line := max(1, gtx.Dp(unit.Dp(1)))
	edge, content := width-line, 0
	if right {
		edge, content = 0, line
	}

	func() {
		defer op.Offset(image.Pt(content, 0)).Push(gtx.Ops).Pop()
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(width-line, size.Y))
		w(gtx)
	}()

	// The handle is on top of the content, but does not overlap the neighbor, as that may
	// be a native view which covers everything.
	handle := gtx.Dp(dockHandleWidth)
	handlePos := width - handle
	if right {
		handlePos = 0
	}

	fill, lineWidth := LineColor(th), line
	if d.hover.Update(gtx.Source) || d.drag.Dragging() {
		fill, lineWidth = th.ContrastBg, gtx.Dp(unit.Dp(2))
		if !right {
			edge = width - lineWidth
		}
	}
	paint.FillShape(gtx.Ops, fill, clip.Rect{Min: image.Pt(edge, 0), Max: image.Pt(edge+lineWidth, size.Y)}.Op())

	defer op.Offset(image.Pt(handlePos, 0)).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: image.Pt(handle, size.Y)}.Push(gtx.Ops).Pop()
	pointer.CursorColResize.Add(gtx.Ops)
	d.drag.Add(gtx.Ops)
	d.hover.Add(gtx.Ops)
	return D{Size: size}
}
