package console

import (
	"acribo/i18n"
	"acribo/utils"
	"acribo/widgets"
	"acribo/widgets/icons"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gvcode"
	"github.com/oligo/gvcode/color"
	"github.com/oligo/gvcode/textstyle/syntax"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var (
	closeIcon = icons.NewSvgIcon(icons.X)
	clearIcon = icons.NewSvgIcon(icons.BrushCleaning)
)

type Console struct {
	state           *ConsoleState
	colorScheme     syntax.ColorScheme
	closeConsoleBtn widgets.IconButton
	clearConsoleBtn widgets.IconButton
	yScroll         widget.Scrollbar

	ShowConsole bool
	// Title replaces the title in the header if it is set.
	Title func(gtx C, th *theme.Theme) D
}

func NewConsolePanel(cs *ConsoleState) *Console {
	c := &Console{
		state: cs,
	}

	return c
}

func (c *Console) update(gtx C, th *theme.Theme) {
	if c.closeConsoleBtn.Clicked(gtx) {
		c.ShowConsole = false
	}

	if !c.ShowConsole {
		return
	}

	if c.clearConsoleBtn.Clicked(gtx) {
		c.state.Clear()
	}

	if c.colorScheme.Foreground.NRGBA() != th.Fg || c.colorScheme.Background.NRGBA() != th.Bg {
		c.colorScheme.Foreground = color.MakeColor(th.Fg)
		c.colorScheme.Background = color.MakeColor(th.Bg) // overwrite with global palette color.
		c.colorScheme.SelectColor = color.MakeColor(th.ContrastBg).MulAlpha(0x60)
		c.colorScheme.LineColor = color.MakeColor(th.ContrastBg).MulAlpha(0x30)
		c.colorScheme.LineNumberColor = c.colorScheme.Foreground.MulAlpha(0xb6)
		c.state.State.WithOptions(gvcode.WithColorScheme(c.colorScheme))
	}

	c.state.State.WithOptions(
		gvcode.WithTextSize(th.TextSize),
		gvcode.WithFont(font.Font{Typeface: th.Face, Weight: font.Medium}),
		gvcode.WithDefaultGutters(),
		gvcode.WithGutterGap(unit.Dp(8)),
	)

	c.state.Update()

	yScrollDist := c.yScroll.ScrollDistance()
	if yScrollDist != 0.0 {
		c.state.State.Scroll(gtx, 0, yScrollDist)
	}

}

func (c *Console) Layout(gtx C, th *theme.Theme) D {
	c.update(gtx, th)

	if !c.ShowConsole {
		return D{}
	}

	return layout.Flex{
		Axis: layout.Vertical,
	}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return c.layoutHeader(gtx, th)
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{
				Top:  unit.Dp(4),
				Left: unit.Dp(14),
			}.Layout(gtx, func(gtx C) D {
				return c.layoutBody(gtx, th)
			})
		}),
	)
}

func (c *Console) layoutBody(gtx C, th *theme.Theme) D {
	if c.state.State.Len() <= 0 {
		lb := material.Label(th.Theme, th.TextSize*0.9, i18n.Translate("No messages."))
		lb.Font.Typeface = th.Face

		return lb.Layout(gtx)
	}

	return layout.Flex{
		Axis: layout.Horizontal,
	}.Layout(gtx,
		layout.Flexed(1.0, func(gtx layout.Context) layout.Dimensions {
			return c.state.State.Layout(gtx, th.Shaper)
		}),

		layout.Rigid(func(gtx C) D {
			_, _, minY, maxY := c.state.State.ScrollRatio()
			scrollIndicatorColor := misc.WithAlpha(th.Fg, 0x30)

			bar := utils.MakeScrollbar(th.Theme, &c.yScroll, scrollIndicatorColor)
			return bar.Layout(gtx, layout.Vertical, minY, maxY)
		}),
	)

}

func (c *Console) layoutHeader(gtx C, th *theme.Theme) D {
	button := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, TipSide: layout.W, Size: unit.Dp(24)})
		})
	}
	return widgets.PanelHeader(gtx, th, th.Bg2, layout.Inset{Left: unit.Dp(14), Right: unit.Dp(8)}, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(2))}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				if c.Title != nil {
					return c.Title(gtx, th)
				}
				lb := material.Label(th.Theme, th.TextSize, i18n.Translate("Console"))
				lb.Font.Weight = font.SemiBold
				return lb.Layout(gtx)
			}),
			button(&c.clearConsoleBtn, clearIcon, i18n.Translate("Clear")),
			button(&c.closeConsoleBtn, closeIcon, i18n.Translate("Close")),
		)
	})
}
