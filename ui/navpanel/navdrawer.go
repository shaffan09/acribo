package navpanel

import (
	"acribo/i18n"
	"acribo/keymap"
	"acribo/service"
	"acribo/ui/changes"
	"acribo/ui/notes"
	"acribo/ui/references"
	"acribo/widgets"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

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
	ReferencesSection
	ChangesSection
	NotesSection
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
	references *references.Panel
	changes    *changes.Panel
	notes      *notes.Panel
	sections   []navSection
	current    Section
}

func NewNavDrawer(vm view.ViewManager, srv *service.ServiceFacade, run RunCommand, host references.Host, repository changes.Host) *NavDrawer {
	outline := NewOutlineNav()
	outline.SetProvider(func() OutlineProvider {
		if provider, ok := vm.CurrentView().(OutlineProvider); ok {
			return provider
		}
		return nil
	})

	explorer := NewFileTreeNav(i18n.Translate("File Explorer"), srv, vm, run)
	panel := references.NewPanel(srv, host)
	changed := changes.NewPanel(srv, repository)
	comments := notes.NewPanel(srv, notes.Host{Open: host.Open, Run: host.Run})
	return &NavDrawer{
		explorer:   explorer,
		references: panel,
		changes:    changed,
		notes:      comments,
		sections:   []navSection{ExplorerSection: explorer, OutlineSection: outline, ReferencesSection: panel, ChangesSection: changed, NotesSection: comments},
	}
}

func (nv *NavDrawer) Explorer() *FileTreeNav { return nv.explorer }

func (nv *NavDrawer) References() *references.Panel { return nv.references }

func (nv *NavDrawer) Changes() *changes.Panel { return nv.changes }

func (nv *NavDrawer) Notes() *notes.Panel { return nv.notes }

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
	)
}

func (nv *NavDrawer) Close() {
	for _, s := range nv.sections {
		s.OnClose()
	}
}
