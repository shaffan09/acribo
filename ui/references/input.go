// Package references displays and edits the references of a project.
package references

import (
	"image"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"acribo/service"
	"acribo/service/bus"
	"acribo/ui/statusbar"
	"acribo/widgets"
	"acribo/widgets/icons"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var (
	addIcon     = icons.NewSvgIcon(icons.Plus)
	citeIcon    = icons.NewSvgIcon(icons.Quote)
	editIcon    = icons.NewSvgIcon(icons.Pencil)
	searchIcon  = icons.NewSvgIcon(icons.Search)
	downIcon    = icons.NewSvgIcon(icons.ChevronDown)
	checkIcon   = icons.NewSvgIcon(icons.Check)
	problemIcon = icons.NewSvgIcon(icons.TriangleAlert)
	importIcon  = icons.NewSvgIcon(icons.FileDown)
	removeIcon  = icons.NewSvgIcon(icons.Trash)
	closeIcon   = icons.NewSvgIcon(icons.X)
	bookIcon    = icons.NewSvgIcon(icons.BookOpen)
	fileIcon    = icons.NewSvgIcon(icons.FileCode)
)

var codeFont = font.Font{Typeface: "Hack, monospace"}

// layoutInput draws a text field with a border.
func layoutInput(gtx C, th *theme.Theme, ed *widget.Editor, hint string, invalid bool) D {
	border := widgets.LineColor(th)
	switch {
	case invalid:
		border = widgets.DangerColor
	case gtx.Focused(ed):
		border = misc.WithAlpha(th.ContrastBg, 0xa0)
	}
	inset := layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(8), Right: unit.Dp(8)}
	return widgets.CardStyle{Border: border, Radius: widgets.Radius, Inset: inset}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		style := material.Editor(th.Theme, ed, hint)
		style.HintColor = widgets.FaintColor(th)
		style.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
		return style.Layout(gtx)
	})
}

// mutedLabel returns a label in the muted color.
func mutedLabel(th *theme.Theme, text string) material.LabelStyle {
	lb := material.Label(th.Theme, th.TextSize*0.9, text)
	lb.Color = widgets.MutedColor(th)
	return lb
}

// layoutMenuButton is a button with a text which opens a menu.
func layoutMenuButton(gtx C, th *theme.Theme, btn *widget.Clickable, text string) D {
	gtx.Constraints.Min = image.Point{}
	inset := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(6)}
	return widgets.Row(gtx, th, btn, false, inset, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				gtx.Constraints.Min.X = 0
				lb := material.Label(th.Theme, th.TextSize, text)
				lb.MaxLines = 1
				return lb.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D { return downIcon.Layout(gtx, widgets.MutedColor(th), th.TextSize) }),
		)
	})
}

// choice is a small button which can be selected.
func choice(gtx C, th *theme.Theme, btn *widget.Clickable, text string, active bool) D {
	gtx.Constraints.Min = image.Point{}
	inset := layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(8), Right: unit.Dp(8)}
	return widgets.Row(gtx, th, btn, active, inset, func(gtx C) D {
		lb := material.Label(th.Theme, th.TextSize*0.92, text)
		lb.MaxLines = 1
		if active {
			lb.Color = th.ContrastBg
		}
		return lb.Layout(gtx)
	})
}

// notify shows an error in the status bar.
func notify(srv *service.ServiceFacade, err error) {
	if err != nil {
		srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: err.Error(), Level: 2})
	}
}
