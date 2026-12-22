package navpanel

import (
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/service"
	"looz.ws/typstify/widgets"

	"gioui.org/layout"
	"gioui.org/unit"
)

// RunCommand executes a command of the application.
type RunCommand func(id keymap.ID)

// Section identifies a panel of the sidebar.
type Section int

const (
	ExplorerSection Section = iota
	OutlineSection
)

type navSection interface {
	Title() string
	Layout(gtx C, th *theme.Theme) D
	LayoutHeader(gtx C, th *theme.Theme) D
	OnClose()
}

// NavDrawer is the sidebar, which shows one of its sections.
type NavDrawer struct {
	explorer   *FileTreeNav
	sections   []navSection
	current    Section
	updateTips *UpdateTips
}

func NewNavDrawer(vm view.ViewManager, srv *service.ServiceFacade, run RunCommand) *NavDrawer {
	outline := NewOutlineNav()
	outline.SetProvider(func() OutlineProvider {
		if provider, ok := vm.CurrentView().(OutlineProvider); ok {
			return provider
		}
		return nil
	})

	explorer := NewFileTreeNav(i18n.Translate("File Explorer"), srv, vm, run)
	return &NavDrawer{
		explorer:   explorer,
		sections:   []navSection{ExplorerSection: explorer, OutlineSection: outline},
		updateTips: &UpdateTips{srv: srv},
	}
}

func (nv *NavDrawer) Explorer() *FileTreeNav { return nv.explorer }

func (nv *NavDrawer) Current() Section { return nv.current }

func (nv *NavDrawer) Show(section Section) { nv.current = section }

func (nv *NavDrawer) Layout(gtx C, th *theme.Theme) D {
	section := nv.sections[nv.current]

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			inset := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}
			return widgets.PanelHeader(gtx, th, th.Bg2, inset, func(gtx C) D {
				return section.LayoutHeader(gtx, th)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx C) D {
				return section.Layout(gtx, th)
			})
		}),
		layout.Rigid(func(gtx C) D {
			return nv.updateTips.Layout(gtx, th)
		}),
	)
}

func (nv *NavDrawer) Close() {
	for _, s := range nv.sections {
		s.OnClose()
	}
}
