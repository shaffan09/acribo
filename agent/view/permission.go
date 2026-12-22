package view

import (
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/coder/acp-go-sdk"
	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/widgets"
)

// PermissionGrantPopup asks the user whether the agent may run a tool.
type PermissionGrantPopup struct {
	Perm *permissionState
}

func (p PermissionGrantPopup) Layout(gtx C, th *theme.Theme) D {
	toolCall := p.Perm.request.Req.ToolCall
	title := string(toolCall.ToolCallId)
	if toolCall.Title != nil && *toolCall.Title != "" {
		title = *toolCall.Title
	}

	return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
		card := widgets.CardStyle{
			Fill: widgets.ActiveColor(th), Border: th.ContrastBg,
			Radius: widgets.RadiusLarge, Inset: layout.UniformInset(unit.Dp(12)),
		}
		return card.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize, i18n.Translate("The assistant asks for permission"))
					lb.Font.Weight = font.SemiBold
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize, title)
					lb.Color = widgets.MutedColor(th)
					lb.MaxLines = 4
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx C) D { return p.layoutOptions(gtx, th) })
				}),
			)
		})
	})
}

func (p PermissionGrantPopup) layoutOptions(gtx C, th *theme.Theme) D {
	options := p.Perm.request.Req.Options
	buttons := make([]layout.Widget, 0, len(options))
	hasPrimary := false
	for i, opt := range options {
		style := widgets.ButtonStyle{Text: permissionLabel(options, i)}
		switch opt.Kind {
		case acp.PermissionOptionKindAllowOnce:
			style.Primary = !hasPrimary
			hasPrimary = true
		case acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways:
			style.Danger = true
		}
		buttons = append(buttons, func(gtx C) D { return style.Layout(gtx, th, &p.Perm.buttons[i]) })
	}
	return widgets.Flow{Gap: unit.Dp(8)}.Layout(gtx, buttons...)
}

// permissionLabel returns a short label. The name given by the agent is only used if there
// is more than one option of the same kind.
func permissionLabel(options []acp.PermissionOption, i int) string {
	for j := range options {
		if j != i && options[j].Kind == options[i].Kind && options[i].Name != "" {
			return options[i].Name
		}
	}

	switch options[i].Kind {
	case acp.PermissionOptionKindAllowOnce:
		return i18n.Translate("Allow Once")
	case acp.PermissionOptionKindAllowAlways:
		return i18n.Translate("Allow Always")
	case acp.PermissionOptionKindRejectOnce:
		return i18n.Translate("Reject")
	case acp.PermissionOptionKindRejectAlways:
		return i18n.Translate("Reject Always")
	default:
		return options[i].Name
	}
}
