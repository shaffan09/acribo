package widgets

import (
	"image"
	"image/color"

	"acribo/widgets/icons"
	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
)

// IconButton is a button with an icon and a tooltip.
type IconButton struct {
	widget.Clickable
	tip TipArea
}

// IconButtonStyle configures the look of an IconButton.
type IconButtonStyle struct {
	Icon *icons.SvgIcon
	// Tip is the text of the tooltip. Shortcut is appended to it if it is not empty.
	Tip      string
	Shortcut string
	// TipSide is the side of the button where the tooltip is shown: E, W, N or S.
	TipSide layout.Direction
	// Active highlights a button which is toggled on.
	Active bool
	// Size is the width and height of the button.
	Size unit.Dp
	// Color overrides the color of the icon.
	Color color.NRGBA
}

func (b *IconButton) Layout(gtx C, th *theme.Theme, style IconButtonStyle) D {
	if style.Size == 0 {
		style.Size = unit.Dp(26)
	}
	gtx.Constraints.Min = image.Point{}

	button := func(gtx C) D {
		size := image.Pt(gtx.Dp(style.Size), gtx.Dp(style.Size))
		gtx.Constraints = layout.Exact(size)
		return b.Clickable.Layout(gtx, func(gtx C) D {
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp(style.Tip).Add(gtx.Ops)

			fg := MutedColor(th)
			if style.Color != (color.NRGBA{}) {
				fg = style.Color
			}
			switch {
			case style.Active:
				fg = th.ContrastBg
				FillRounded(gtx, size, Radius, ActiveColor(th))
			case b.Hovered() && gtx.Enabled():
				FillRounded(gtx, size, Radius, HoverColor(th))
				if style.Color == (color.NRGBA{}) {
					fg = th.Fg
				}
			}
			if !gtx.Enabled() {
				fg = misc.WithAlpha(fg, 0x50)
			} else {
				pointer.CursorPointer.Add(gtx.Ops)
			}

			return layout.Center.Layout(gtx, func(gtx C) D {
				return style.Icon.Layout(gtx, fg, th.TextSize*1.2)
			})
		})
	}

	if style.Tip == "" {
		return button(gtx)
	}
	b.tip.Direction = style.TipSide
	tip := style.Tip
	if style.Shortcut != "" {
		tip += "   " + style.Shortcut
	}
	return TipIconButton(th, &b.tip, tip).Layout(gtx, button)
}

// ButtonStyle is a button with a text and an optional icon.
type ButtonStyle struct {
	Text string
	Icon *icons.SvgIcon
	// Primary marks the main action of a view.
	Primary bool
	// Danger marks an action which refuses or removes something.
	Danger bool
}

func (s ButtonStyle) Layout(gtx C, th *theme.Theme, click *widget.Clickable) D {
	fg, bg, border := th.Fg, color.NRGBA{}, LineColor(th)
	switch {
	case s.Primary:
		fg, bg, border = th.ContrastFg, th.ContrastBg, color.NRGBA{}
		if click.Hovered() {
			bg = misc.WithAlpha(bg, 0xe0)
		}
	case s.Danger:
		fg = DangerColor
		fallthrough
	default:
		if click.Hovered() {
			bg = HoverColor(th)
		}
	}
	if !gtx.Enabled() {
		fg = misc.WithAlpha(fg, 0x70)
		bg = misc.WithAlpha(bg, bg.A/2)
	}

	return click.Layout(gtx, func(gtx C) D {
		semantic.Button.Add(gtx.Ops)
		card := CardStyle{
			Fill: bg, Border: border, Radius: Radius,
			Inset: layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(12), Right: unit.Dp(12)},
		}
		return card.Layout(gtx, func(gtx C) D {
			pointer.CursorPointer.Add(gtx.Ops)
			gtx.Constraints.Min = image.Point{}
			label := func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize, s.Text)
				lb.Color = fg
				lb.Font.Weight = font.Medium
				lb.MaxLines = 1
				return lb.Layout(gtx)
			}
			if s.Icon == nil {
				return label(gtx)
			}
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return s.Icon.Layout(gtx, fg, th.TextSize*1.1) }),
				layout.Rigid(label),
			)
		})
	})
}

// Colors for the state of an operation, readable on light and dark backgrounds.
var (
	DangerColor  = color.NRGBA{R: 0xd9, G: 0x4a, B: 0x4a, A: 0xff}
	SuccessColor = color.NRGBA{R: 0x2f, G: 0xa3, B: 0x6b, A: 0xff}
)

var keyIcons = map[string]*icons.SvgIcon{
	"⌘": icons.NewSvgIcon(icons.KeyCommand),
	"⌥": icons.NewSvgIcon(icons.KeyOption),
	"⇧": icons.NewSvgIcon(icons.KeyShift),
	"⌃": icons.NewSvgIcon(icons.KeyControl),
}

// KeyCaps draws the keys of a shortcut.
func KeyCaps(gtx C, th *theme.Theme, keys []string) D {
	gtx.Constraints.Min = image.Point{}
	height := gtx.Sp(th.TextSize * 0.85 * 1.35)
	children := make([]layout.FlexChild, 0, len(keys))
	for _, k := range keys {
		children = append(children, layout.Rigid(func(gtx C) D {
			minWidth := gtx.Dp(unit.Dp(20))
			card := CardStyle{
				Fill: HoverColor(th), Border: LineColor(th), Radius: unit.Dp(4),
				Inset: layout.Inset{Top: unit.Dp(1), Bottom: unit.Dp(1), Left: unit.Dp(5), Right: unit.Dp(5)},
			}
			return card.Layout(gtx, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.85, k)
				lb.Color = MutedColor(th)
				lb.Alignment = text.Middle
				lb.MaxLines = 1

				// All keys have the same height.
				macro := op.Record(gtx.Ops)
				var dims D
				if icon := keyIcons[k]; icon != nil {
					dims = icon.Layout(gtx, lb.Color, th.TextSize*0.8)
				} else {
					dims = lb.Layout(gtx)
				}
				call := macro.Stop()
				size := image.Pt(max(dims.Size.X, minWidth-gtx.Dp(unit.Dp(10))), height)
				defer op.Offset(size.Sub(dims.Size).Div(2)).Push(gtx.Ops).Pop()
				call.Add(gtx.Ops)
				return D{Size: size}
			})
		}))
	}
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(3))}.Layout(gtx, children...)
}

// Row is a clickable row with a rounded highlight.
func Row(gtx C, th *theme.Theme, click *widget.Clickable, selected bool, inset layout.Inset, w layout.Widget) D {
	return click.Layout(gtx, func(gtx C) D {
		macro := op.Record(gtx.Ops)
		dims := inset.Layout(gtx, w)
		call := macro.Stop()

		defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
		switch {
		case selected:
			FillRounded(gtx, dims.Size, Radius, ActiveColor(th))
		case click.Hovered():
			FillRounded(gtx, dims.Size, Radius, HoverColor(th))
		}
		pointer.CursorPointer.Add(gtx.Ops)
		call.Add(gtx.Ops)
		return dims
	})
}

// Choice is a small button which can be selected.
func Choice(gtx C, th *theme.Theme, btn *widget.Clickable, text string, active bool) D {
	gtx.Constraints.Min = image.Point{}
	inset := layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(8), Right: unit.Dp(8)}
	return Row(gtx, th, btn, active, inset, func(gtx C) D {
		lb := material.Label(th.Theme, th.TextSize*0.92, text)
		lb.MaxLines = 1
		if active {
			lb.Color = th.ContrastBg
		}
		return lb.Layout(gtx)
	})
}

// FillBackground fills the available area.
func FillBackground(gtx C, fill color.NRGBA) {
	paint.FillShape(gtx.Ops, fill, clip.Rect{Max: gtx.Constraints.Max}.Op())
}

// Check is a checkbox without a text.
func Check(gtx C, th *theme.Theme, btn *widget.Clickable, on bool) D {
	return btn.Layout(gtx, func(gtx C) D {
		return layout.UniformInset(unit.Dp(5)).Layout(gtx, func(gtx C) D {
			size := image.Pt(gtx.Dp(unit.Dp(16)), gtx.Dp(unit.Dp(16)))
			gtx.Constraints = layout.Exact(size)
			if !on {
				StrokeRounded(gtx, size, unit.Dp(4), unit.Dp(1), FaintColor(th))
				return D{Size: size}
			}
			FillRounded(gtx, size, unit.Dp(4), th.ContrastBg)
			return layout.Center.Layout(gtx, func(gtx C) D { return checkIcon.Layout(gtx, th.ContrastFg, unit.Sp(12)) })
		})
	})
}
