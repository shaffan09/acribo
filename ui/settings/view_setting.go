package settings

import (
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

	"acribo/i18n"
	"acribo/service"
	"acribo/ui/dialog"
	"acribo/widgets"
)

var (
	SettingViewID = view.NewViewID("Settings")
)

// Tab identifies a page of the settings.
type Tab int

const (
	GeneralTab Tab = iota
	EditorTab
	ShortcutsTab
	TypstTab
	LspTab
	TpixTab
	AgentTab
	GrammarTab
	AboutTab
)

// Intent returns the request to show a page of the settings.
func Intent(tab Tab) view.Intent {
	return view.Intent{Target: SettingViewID, Params: map[string]any{"tabIdx": int(tab)}}
}

type (
	C = layout.Context
	D = layout.Dimensions
)
type SettingsView struct {
	*view.BaseView
	subSettings []SubSettingView
	current     int
	clicks      []widget.Clickable
	lists       []widget.List
}

func (sv *SettingsView) ID() view.ViewID {
	return SettingViewID
}

func (sv *SettingsView) Title() string {
	return i18n.Translate("Settings")
}

func (sv *SettingsView) OnNavTo(intent view.Intent) error {
	sv.BaseView.OnNavTo(intent)

	if idx, ok := intent.Params["tabIdx"].(int); ok && idx >= 0 && idx < len(sv.subSettings) {
		sv.current = idx
	}
	return nil
}

const (
	settingsNavWidth = unit.Dp(200)
	settingsMaxWidth = unit.Dp(720)
)

func (sv *SettingsView) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	for i := range sv.clicks {
		if sv.clicks[i].Clicked(gtx) {
			sv.current = i
		}
	}

	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Max.X = min(gtx.Dp(settingsNavWidth), gtx.Constraints.Max.X/3)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return sv.layoutNav(gtx, th)
		}),
		layout.Flexed(1, func(gtx C) D {
			list := &sv.lists[sv.current]
			list.Axis = layout.Vertical
			style := material.List(th.Theme, list)
			style.AnchorStrategy = material.Overlay
			style.Indicator.MinorWidth = unit.Dp(6)
			style.Indicator.Color = widgets.LineColor(th)
			style.Indicator.HoverColor = widgets.FaintColor(th)
			return style.Layout(gtx, 1, func(gtx C, _ int) D {
				inset := layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(40), Left: unit.Dp(16), Right: unit.Dp(24)}
				return inset.Layout(gtx, func(gtx C) D { return sv.layoutPage(gtx, th) })
			})
		}),
	)
}

func (sv *SettingsView) layoutNav(gtx C, th *theme.Theme) D {
	children := []layout.FlexChild{
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*1.2, sv.Title())
				lb.Font.Weight = font.SemiBold
				return lb.Layout(gtx)
			})
		}),
	}
	for i, page := range sv.subSettings {
		children = append(children, layout.Rigid(func(gtx C) D {
			inset := layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(10), Right: unit.Dp(10)}
			return widgets.Row(gtx, th, &sv.clicks[i], i == sv.current, inset, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				lb := material.Label(th.Theme, th.TextSize, page.Title())
				lb.MaxLines = 1
				if i == sv.current {
					lb.Font.Weight = font.Medium
				}
				return lb.Layout(gtx)
			})
		}))
	}
	return layout.Inset{Top: unit.Dp(20), Left: unit.Dp(16), Right: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(2))}.Layout(gtx, children...)
	})
}

func (sv *SettingsView) layoutPage(gtx C, th *theme.Theme) D {
	gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(settingsMaxWidth))
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	page := sv.subSettings[sv.current]
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Bottom: unit.Dp(18)}.Layout(gtx, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*1.4, page.Title())
				lb.Font.Weight = font.SemiBold
				return lb.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D { return page.Layout(gtx, th) }),
	)
}

func NewSettingsView(srv *service.ServiceFacade) *SettingsView {
	general := srv.Settings().General()
	editor := srv.Settings().Editor()

	subSettings := []SubSettingView{
		GeneralTab: &GeneralView{setting: general, layout: srv.Settings().Layout(), showSetup: func() {
			srv.RequestSwitch(view.Intent{Target: dialog.SetupDialogViewID, ShowAsModal: true})
		}},
		EditorTab:    &EditorView{setting: editor},
		ShortcutsTab: NewShortcutsView(srv.Keymap()),
		TypstTab:     &TypstSettingsView{setting: srv.Settings().Typst()},
		LspTab:       &LspSettingsView{setting: srv.Settings().Lsp()},
		TpixTab:      &TpixSettingsView{srv: srv},
		AgentTab:     &AgentView{setting: srv.Settings().AcpAgent()},
		GrammarTab:   &GrammarSettingsView{setting: srv.Settings().Grammar(), grammar: srv.Grammar(), installer: srv.Installer()},
		AboutTab:     &HelpView{},
	}

	return &SettingsView{
		BaseView:    &view.BaseView{},
		subSettings: subSettings,
		clicks:      make([]widget.Clickable, len(subSettings)),
		lists:       make([]widget.List, len(subSettings)),
	}
}
