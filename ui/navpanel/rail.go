package navpanel

import (
	"image"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/service"
	"acribo/widgets"
	"acribo/widgets/icons"
	"github.com/oligo/gioview/theme"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// RailWidth is the width of the rail.
const RailWidth = unit.Dp(44)

var (
	searchIcon     = icons.NewSvgIcon(icons.Search)
	pkgManagerIcon = icons.NewSvgIcon(icons.PackageOpen)
	settingsIcon   = icons.NewSvgIcon(icons.Cog)
	userIcon       = icons.NewSvgIcon(icons.User)
	referencesIcon = icons.NewSvgIcon(icons.BookOpen)
	notesIcon      = icons.NewSvgIcon(icons.MessageSquareText)
	changesIcon    = icons.NewSvgIcon(icons.GitBranch)
)

// Rail is the bar with the buttons to switch between the sections of the sidebar, and to
// open the views which do not belong to a document.
type Rail struct {
	srv *service.ServiceFacade
	run RunCommand
	// OpenAccount shows the account settings.
	OpenAccount func()

	explorer, outline, search   widgets.IconButton
	references, notes, changes  widgets.IconButton
	packages, account, settings widgets.IconButton

	// SettingsArea is the position of the button for the settings in the rail.
	SettingsArea image.Rectangle
}

func NewRail(srv *service.ServiceFacade, run RunCommand, openAccount func()) *Rail {
	return &Rail{srv: srv, run: run, OpenAccount: openAccount}
}

// Layout lays out the rail at the left or right edge of the window. The button of the
// current section is highlighted if the sidebar is visible.
func (r *Rail) Layout(gtx C, th *theme.Theme, right, visible bool, current Section) D {
	size := image.Pt(gtx.Dp(RailWidth), gtx.Constraints.Max.Y)
	gtx.Constraints = layout.Exact(size)
	widgets.FillBackground(gtx, th.Bg2)

	line := max(1, gtx.Dp(unit.Dp(1)))
	edge := size.X - line
	if right {
		edge = 0
	}
	paint.FillShape(gtx.Ops, widgets.LineColor(th), clip.Rect{Min: image.Pt(edge, 0), Max: image.Pt(edge+line, size.Y)}.Op())

	tipSide := layout.E
	if right {
		tipSide = layout.W
	}
	button := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string, id keymap.ID, active bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			if btn.Clicked(gtx) {
				r.run(id)
			}
			return btn.Layout(gtx, th, widgets.IconButtonStyle{
				Icon: icon, Tip: tip, Shortcut: r.srv.Keymap().Label(id), TipSide: tipSide, Active: active, Size: unit.Dp(32),
			})
		})
	}

	if r.account.Clicked(gtx) {
		r.OpenAccount()
	}
	account := i18n.Translate("Sign In")
	if r.srv.Authenticated() {
		account = r.srv.Settings().Tpix().Username
	}

	// It is the last button.
	bottom, btnSize := size.Y-gtx.Dp(unit.Dp(8)), gtx.Dp(unit.Dp(32))
	r.SettingsArea = image.Rect((size.X-btnSize)/2, bottom-btnSize, (size.X+btnSize)/2, bottom)
	layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
			button(&r.explorer, explorerIcon, i18n.Translate("File Explorer"), keymap.ToggleExplorer, visible && current == ExplorerSection),
			button(&r.search, searchIcon, i18n.Translate("Search"), keymap.SearchFiles, false),
			button(&r.outline, tocIcon, i18n.Translate("Outline"), keymap.ToggleOutline, visible && current == OutlineSection),
			button(&r.references, referencesIcon, i18n.Translate("References"), keymap.ToggleReferences, visible && current == ReferencesSection),
			button(&r.notes, notesIcon, i18n.Translate("Comments"), keymap.ToggleComments, visible && current == NotesSection),
			button(&r.changes, changesIcon, i18n.Translate("Changes"), keymap.ToggleChanges, visible && current == ChangesSection),
			layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)} }),
			button(&r.packages, pkgManagerIcon, i18n.Translate("Typst Package Center"), keymap.OpenPackages, false),
			layout.Rigid(func(gtx C) D {
				return r.account.Layout(gtx, th, widgets.IconButtonStyle{Icon: userIcon, Tip: account, TipSide: tipSide, Size: unit.Dp(32)})
			}),
			button(&r.settings, settingsIcon, i18n.Translate("Settings"), keymap.OpenSettings, false),
		)
	})
	return D{Size: size}
}
