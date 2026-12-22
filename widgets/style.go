package widgets

import (
	"image"
	"image/color"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
)

// Sizes shared by the panels, so that their headers line up.
const (
	HeaderHeight = unit.Dp(36)
	Radius       = unit.Dp(6)
	RadiusLarge  = unit.Dp(10)
)

// The colors of secondary elements are derived from the theme, so they work with all of
// the themes.

// MutedColor is for secondary text and icons.
func MutedColor(th *theme.Theme) color.NRGBA { return misc.WithAlpha(th.Fg, 0xc4) }

// FaintColor is for hints and placeholders.
func FaintColor(th *theme.Theme) color.NRGBA { return misc.WithAlpha(th.Fg, 0x94) }

// LineColor is for borders and separators.
func LineColor(th *theme.Theme) color.NRGBA { return misc.WithAlpha(th.Fg, 0x20) }

// HoverColor is the background of an element below the pointer.
func HoverColor(th *theme.Theme) color.NRGBA { return misc.WithAlpha(th.Fg, 0x12) }

// ActiveColor is the background of a selected or enabled element.
func ActiveColor(th *theme.Theme) color.NRGBA { return misc.WithAlpha(th.ContrastBg, 0x26) }

// FillRounded fills an area with rounded corners.
func FillRounded(gtx C, size image.Point, radius unit.Dp, fill color.NRGBA) {
	rr := clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(radius))
	paint.FillShape(gtx.Ops, fill, rr.Op(gtx.Ops))
}

// StrokeRounded draws a border inside of an area with rounded corners.
func StrokeRounded(gtx C, size image.Point, radius, width unit.Dp, stroke color.NRGBA) {
	w := max(1, gtx.Dp(width))
	rect := image.Rectangle{Max: size}.Inset(w / 2)
	rr := clip.UniformRRect(rect, gtx.Dp(radius))
	paint.FillShape(gtx.Ops, stroke, clip.Stroke{Path: rr.Path(gtx.Ops), Width: float32(w)}.Op())
}

// Shadow draws the shadow of a floating element.
func Shadow(gtx C, size image.Point, radius unit.Dp) {
	const layers = 10
	for i := range layers {
		// The layers are stacked, so the shadow gets darker towards the element.
		spread := gtx.Dp(unit.Dp(18)) * (layers - i) / layers
		rect := image.Rectangle{Max: size}.Inset(-spread).Add(image.Pt(0, gtx.Dp(unit.Dp(6))))
		rr := clip.UniformRRect(rect, gtx.Dp(radius)+spread)
		paint.FillShape(gtx.Ops, color.NRGBA{A: 5}, rr.Op(gtx.Ops))
	}
}

// CardStyle draws a background and an optional border around a widget.
type CardStyle struct {
	Fill   color.NRGBA
	Border color.NRGBA
	Radius unit.Dp
	Inset  layout.Inset
}

func (c CardStyle) Layout(gtx C, w layout.Widget) D {
	macro := op.Record(gtx.Ops)
	dims := c.Inset.Layout(gtx, w)
	call := macro.Stop()

	defer clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(c.Radius)).Push(gtx.Ops).Pop()
	if c.Fill.A > 0 {
		paint.Fill(gtx.Ops, c.Fill)
	}
	call.Add(gtx.Ops)
	if c.Border.A > 0 {
		StrokeRounded(gtx, dims.Size, c.Radius, unit.Dp(1), c.Border)
	}
	return dims
}

// HLine draws a horizontal separator.
func HLine(gtx C, th *theme.Theme) D {
	size := image.Pt(gtx.Constraints.Max.X, max(1, gtx.Dp(unit.Dp(1))))
	paint.FillShape(gtx.Ops, LineColor(th), clip.Rect{Max: size}.Op())
	return D{Size: size}
}

// PanelHeader lays out w in a header with a fixed height and a separator below.
func PanelHeader(gtx C, th *theme.Theme, bg color.NRGBA, inset layout.Inset, w layout.Widget) D {
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(HeaderHeight))
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: size}.Op())

	line := max(1, gtx.Dp(unit.Dp(1)))
	func() {
		defer op.Offset(image.Pt(0, size.Y-line)).Push(gtx.Ops).Pop()
		HLine(gtx, th)
	}()

	gtx.Constraints = layout.Exact(image.Pt(size.X, size.Y-line))
	inset.Layout(gtx, func(gtx C) D {
		return layout.W.Layout(gtx, func(gtx C) D {
			// Otherwise a row passes the height to its children, which are aligned at the top.
			gtx.Constraints.Min.Y = 0
			return w(gtx)
		})
	})
	return D{Size: size}
}

// Expand uses the available width for w, so that the following widgets are at the end of
// the row.
func Expand(gtx C, w layout.Widget) D {
	gtx.Constraints.Min.X = 0
	dims := w(gtx)
	dims.Size.X = max(dims.Size.X, gtx.Constraints.Max.X)
	return dims
}

// Flow lays out widgets in rows, and starts a new row if there is no space left.
type Flow struct {
	Gap unit.Dp
}

func (f Flow) Layout(gtx C, children ...layout.Widget) D {
	gap := gtx.Dp(f.Gap)
	maxWidth := gtx.Constraints.Max.X
	gtx.Constraints.Min = image.Point{}

	type item struct {
		call op.CallOp
		size image.Point
	}
	var row []item
	var pos, total image.Point
	rowHeight := 0

	flush := func() {
		x := 0
		for _, it := range row {
			stack := op.Offset(image.Pt(x, pos.Y+(rowHeight-it.size.Y)/2)).Push(gtx.Ops)
			it.call.Add(gtx.Ops)
			stack.Pop()
			x += it.size.X + gap
		}
		if len(row) > 0 {
			total.X = max(total.X, x-gap)
			total.Y = pos.Y + rowHeight
			pos = image.Pt(0, total.Y+gap)
		}
		row, rowHeight = row[:0], 0
	}

	for _, child := range children {
		macro := op.Record(gtx.Ops)
		dims := child(gtx)
		call := macro.Stop()
		if dims.Size.X == 0 {
			continue
		}

		if pos.X > 0 && pos.X+dims.Size.X > maxWidth {
			flush()
		}
		row = append(row, item{call: call, size: dims.Size})
		rowHeight = max(rowHeight, dims.Size.Y)
		pos.X += dims.Size.X + gap
	}
	flush()
	return D{Size: total}
}
