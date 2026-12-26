package view

import (
	"image/color"

	"acribo/widgets"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/coder/acp-go-sdk"
	"github.com/oligo/gioview/theme"
)

// diffView shows the changes of a file, with colored lines.
type diffView struct {
	*widgets.DiffView
	source *acp.ToolCallContentDiff
}

func newDiffView(content *acp.ToolCallContentDiff) *diffView {
	old := ""
	if content.OldText != nil {
		old = *content.OldText
	}
	return &diffView{DiffView: widgets.NewDiffView(old, content.NewText), source: content}
}

func (v *diffView) Layout(gtx C, th *theme.Theme, path string) D {
	label := func(text string, fg color.NRGBA) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.9, text)
			lb.Color = fg
			lb.MaxLines = 1
			return lb.Layout(gtx)
		})
	}

	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				label("+"+itoa(v.Added), widgets.SuccessColor),
				label("-"+itoa(v.Removed), widgets.DangerColor),
				label(path, widgets.MutedColor(th)),
			)
		}),
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(280)))
			card := widgets.CardStyle{Border: widgets.LineColor(th), Radius: unit.Dp(4)}
			return card.Layout(gtx, func(gtx C) D { return v.DiffView.Layout(gtx, th) })
		}),
	)
}
