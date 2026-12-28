package references

import (
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"

	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/service"
	"acribo/typst"
	"acribo/ui/dialog"
	"acribo/utils"
	"acribo/widgets"
)

// StyleMenu selects the style of the citations in the document.
type StyleMenu struct {
	Menu widgets.DropMenu

	srv      *service.ServiceFacade
	btn      widget.Clickable
	queue    utils.UIQueue
	choosing atomic.Bool
}

func NewStyleMenu(srv *service.ServiceFacade) *StyleMenu {
	m := &StyleMenu{srv: srv}
	m.Menu.Width = unit.Dp(290)
	m.queue.Invalidate = srv.RefreshWindow
	return m
}

// StyleTitle returns the name of a style for the user.
func StyleTitle(style string) string {
	if strings.EqualFold(filepath.Ext(style), ".csl") {
		return filepath.Base(style)
	}
	found, _ := typst.FindCitationStyle(style)
	return found.Title
}

func (m *StyleMenu) set(style string) { notify(m.srv, m.srv.References().SetStyle(style)) }

func (m *StyleMenu) items(current string) []widgets.MenuItem {
	selected, known := typst.FindCitationStyle(current)
	items := []widgets.MenuItem{{Label: i18n.Translate("Citation Style")}}
	add := func(common bool) {
		for _, s := range typst.CitationStyles {
			if s.Common == common {
				items = append(items, widgets.MenuItem{Label: s.Title, Checked: s.Name == selected.Name, OnClick: func() { m.set(s.Name) }})
			}
		}
	}
	add(true)
	items = append(items, widgets.MenuItem{}, widgets.MenuItem{Label: i18n.Translate("Other Style")})
	if !known {
		items = append(items, widgets.MenuItem{Label: StyleTitle(current), Checked: true, OnClick: func() {}})
	}
	items = append(items, widgets.MenuItem{Label: i18n.Translate("Choose a CSL File…"), Icon: fileIcon,
		Description: i18n.Translate("Thousands of styles are available at zotero.org/styles."), OnClick: m.chooseFile})
	items = append(items, widgets.MenuItem{}, widgets.MenuItem{Label: i18n.Translate("More Styles")})
	add(false)
	return items
}

// chooseFile lets the user select a file with a style.
func (m *StyleMenu) chooseFile() {
	if !dialog.StartChoosing(&m.choosing) {
		return
	}
	dir := m.srv.CurrentProjectDir()
	go func() {
		defer m.choosing.Store(false)
		file, err := dialog.ChooseOpenPath(m.srv, dir)
		if file == "" && err == nil {
			return
		}
		m.queue.Post(func() {
			if err == nil {
				err = m.useFile(file)
			}
			notify(m.srv, err)
		})
	}()
}

func (m *StyleMenu) useFile(file string) error {
	if !strings.EqualFold(filepath.Ext(file), ".csl") {
		return errors.New(i18n.Translate("Choose a file with the extension .csl."))
	}
	path, err := m.srv.References().StylePath(file)
	if err != nil {
		return err
	}
	return m.srv.References().SetStyle(path)
}

// Layout lays out the button with the current style.
func (m *StyleMenu) Layout(gtx C, th *theme.Theme) D {
	m.queue.Run()
	if m.btn.Clicked(gtx) {
		m.Menu.Toggle(gtx)
	}
	refs := m.srv.References().Get()
	return m.Menu.Layout(gtx, th, func(gtx C) D {
		return layoutMenuButton(gtx, th, &m.btn, StyleTitle(refs.Style))
	}, m.items(refs.Style))
}
