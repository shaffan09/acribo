package view

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

var (
	thoughtIcon    = icons.NewSvgIcon(icons.LightBulb)
	planIcon       = icons.NewSvgIcon(icons.List)
	planOpenIcon   = icons.NewSvgIcon(icons.Square)
	planActiveIcon = icons.NewSvgIcon(icons.ArrowRight)
	planDoneIcon   = icons.NewSvgIcon(icons.SquareCheck)
	errorIcon      = icons.NewSvgIcon(icons.CircleAlert)
)

type UserMsgStyle struct {
	selection widget.Selectable
}

func (u *UserMsgStyle) Layout(gtx C, th *theme.Theme, msg chatMessage) D {
	return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(8), Left: unit.Dp(24)}.Layout(gtx, func(gtx C) D {
		return layout.E.Layout(gtx, func(gtx C) D {
			card := widgets.CardStyle{
				Fill: widgets.ActiveColor(th), Radius: widgets.RadiusLarge,
				Inset: layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)},
			}
			return card.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				label := material.Label(th.Theme, th.TextSize, msg.Content)
				label.State = &u.selection
				label.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
				label.LineHeightScale = 1.4
				return label.Layout(gtx)
			})
		})
	})
}

type AgentMsgStyle struct {
	mdBock markdownBlock
}

func (a *AgentMsgStyle) Layout(gtx C, th *theme.Theme, msg chatMessage) D {
	if msg.Content == "" {
		return D{}
	}
	return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
		return a.mdBock.Layout(gtx, th, []byte(msg.Content))
	})
}

type ErrorMsgStyle struct {
	selection widget.Selectable
}

func (e *ErrorMsgStyle) Layout(gtx C, th *theme.Theme, msg chatMessage) D {
	return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
		card := widgets.CardStyle{
			Fill: misc.WithAlpha(widgets.DangerColor, 0x18), Border: misc.WithAlpha(widgets.DangerColor, 0x60),
			Radius: widgets.Radius, Inset: layout.UniformInset(unit.Dp(10)),
		}
		return card.Layout(gtx, func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return errorIcon.Layout(gtx, widgets.DangerColor, th.TextSize*1.2) }),
				layout.Flexed(1, func(gtx C) D {
					label := material.Label(th.Theme, th.TextSize, msg.Content)
					label.State = &e.selection
					return label.Layout(gtx)
				}),
			)
		})
	})
}

type ThoughtMsgStyle struct {
	mdBock markdownBlock
	card   CardStyle
}

func (t *ThoughtMsgStyle) Layout(gtx C, th *theme.Theme, msg chatMessage) D {
	if msg.Content == "" {
		return D{}
	}

	t.card.Icon = thoughtIcon
	t.card.Plain = true
	t.mdBock.Color = widgets.MutedColor(th)
	return t.card.Layout(gtx, th,
		func(gtx C) D {
			label := material.Label(th.Theme, th.TextSize, i18n.Translate("Thinking"))
			label.Color = widgets.MutedColor(th)
			return label.Layout(gtx)
		},
		func(gtx C) D { return t.mdBock.Layout(gtx, th, []byte(msg.Content)) },
	)
}

type PlanMsgStyle struct {
	card    CardStyle
	started bool
}

func (p *PlanMsgStyle) Layout(gtx C, th *theme.Theme, msg chatMessage) D {
	if msg.Plan == nil || len(msg.Plan.Entries) == 0 {
		return D{}
	}
	if !p.started {
		p.started = true
		p.card.Expanded = true
	}

	done := 0
	for _, entry := range msg.Plan.Entries {
		if entry.Status == "completed" {
			done++
		}
	}

	p.card.Icon = planIcon
	return p.card.Layout(gtx, th,
		func(gtx C) D {
			label := material.Label(th.Theme, th.TextSize, i18n.Translate("Plan (%d of %d done)", done, len(msg.Plan.Entries)))
			label.Font.Weight = font.Medium
			return label.Layout(gtx)
		},
		func(gtx C) D {
			rows := make([]layout.FlexChild, 0, len(msg.Plan.Entries))
			for _, entry := range msg.Plan.Entries {
				icon, iconColor, textColor := planOpenIcon, widgets.FaintColor(th), th.Fg
				switch entry.Status {
				case "in_progress":
					icon, iconColor = planActiveIcon, th.ContrastBg
				case "completed":
					icon, iconColor, textColor = planDoneIcon, widgets.SuccessColor, widgets.MutedColor(th)
				}
				rows = append(rows, layout.Rigid(func(gtx C) D { return planRow(gtx, th, icon, iconColor, textColor, entry.Content) }))
			}
			return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx, rows...)
		},
	)
}

func planRow(gtx C, th *theme.Theme, icon *icons.SvgIcon, iconColor, textColor color.NRGBA, text string) D {
	return layout.Flex{Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, func(gtx C) D { return icon.Layout(gtx, iconColor, th.TextSize) })
		}),
		layout.Flexed(1, func(gtx C) D {
			label := material.Label(th.Theme, th.TextSize, text)
			label.Color = textColor
			return label.Layout(gtx)
		}),
	)
}
