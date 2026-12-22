package view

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
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

var (
	chevronDownIcon  = icons.NewSvgIcon(icons.ChevronDown)
	chevronRightIcon = icons.NewSvgIcon(icons.ChevronRight)
)

// CardStyle is a header which can be expanded to show details.
type CardStyle struct {
	click gesture.Click
	hover gesture.Hover

	Icon      *icons.SvgIcon
	IconColor color.NRGBA
	Expanded  bool
	// Plain draws a line next to the details instead of a border around everything.
	Plain bool
}

func (c *CardStyle) Layout(gtx C, th *theme.Theme, header, body layout.Widget) D {
	for {
		e, ok := c.click.Update(gtx.Source)
		if !ok {
			break
		}
		if e.Kind == gesture.KindClick {
			c.Expanded = !c.Expanded
		}
	}

	return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
		if c.Plain {
			return c.layoutContent(gtx, th, header, func(gtx C) D { return c.layoutQuote(gtx, th, body) })
		}

		card := widgets.CardStyle{Border: widgets.LineColor(th), Radius: widgets.Radius}
		return card.Layout(gtx, func(gtx C) D {
			return c.layoutContent(gtx, th, header, func(gtx C) D {
				inset := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(10), Left: unit.Dp(10), Right: unit.Dp(10)}
				return inset.Layout(gtx, body)
			})
		})
	})
}

func (c *CardStyle) layoutContent(gtx C, th *theme.Theme, header, body layout.Widget) D {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return c.layoutHeader(gtx, th, header) }),
		layout.Rigid(func(gtx C) D {
			if !c.Expanded {
				return D{}
			}
			return body(gtx)
		}),
	)
}

// layoutQuote draws a line at the left side of w.
func (c *CardStyle) layoutQuote(gtx C, th *theme.Theme, w layout.Widget) D {
	dims := layout.Inset{Left: unit.Dp(18), Top: unit.Dp(2), Bottom: unit.Dp(4)}.Layout(gtx, w)
	line := image.Rect(gtx.Dp(unit.Dp(7)), 0, gtx.Dp(unit.Dp(7))+max(1, gtx.Dp(unit.Dp(2))), dims.Size.Y)
	paint.FillShape(gtx.Ops, widgets.LineColor(th), clip.Rect(line).Op())
	return dims
}

func (c *CardStyle) layoutHeader(gtx C, th *theme.Theme, header layout.Widget) D {
	inset := layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(10), Right: unit.Dp(8)}
	if c.Plain {
		inset.Left, inset.Right = 0, 0
	}

	macro := op.Record(gtx.Ops)
	dims := inset.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if c.Icon == nil {
					return D{}
				}
				fg := c.IconColor
				if fg == (color.NRGBA{}) {
					fg = widgets.MutedColor(th)
				}
				return c.Icon.Layout(gtx, fg, th.TextSize*1.1)
			}),
			layout.Flexed(1, header),
			layout.Rigid(func(gtx C) D {
				icon := chevronRightIcon
				if c.Expanded {
					icon = chevronDownIcon
				}
				return icon.Layout(gtx, widgets.FaintColor(th), th.TextSize)
			}),
		)
	})
	call := macro.Stop()

	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	if c.hover.Update(gtx.Source) && !c.Plain {
		paint.Fill(gtx.Ops, widgets.HoverColor(th))
	}
	pointer.CursorPointer.Add(gtx.Ops)
	c.click.Add(gtx.Ops)
	c.hover.Add(gtx.Ops)
	call.Add(gtx.Ops)
	return dims
}
