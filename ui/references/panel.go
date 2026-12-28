package references

import (
	"errors"
	"image"
	"io/fs"
	"path/filepath"
	"strconv"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/service"
	"acribo/widgets"
	"acribo/widgets/icons"
)

// Host connects the panel with the window.
type Host struct {
	// Open shows a position of a file.
	Open func(file string, offset int)
	// Cite inserts a citation at the caret of the current document.
	Cite func(key string)
	// Run executes a command.
	Run func(id keymap.ID)
	// Add opens the dialog for a new reference with a key, which can be empty.
	Add func(key string)
}

type filter uint8

const (
	filterAll filter = iota
	filterCited
	filterUnused
	filterProblems
	filterCount
)

// Panel is the section of the sidebar with the references of the project.
type Panel struct {
	srv  *service.ServiceFacade
	host Host

	refs   *service.References
	filter filter
	counts [filterCount]int
	list   List
	// rows are what the items stand for.
	rows   map[string]row
	styles *StyleMenu

	filterBtns               [filterCount]widget.Clickable
	addBtn, citeBtn, openBtn widgets.IconButton
	firstBtn, moreBtn        widget.Clickable
}

// row is an item of the list: a reference, or a mistake.
type row struct {
	// key is empty if there is no such reference.
	key    string
	file   string
	offset int
	// missing is a cited key without a reference.
	missing string
}

func NewPanel(srv *service.ServiceFacade, host Host) *Panel {
	return &Panel{srv: srv, host: host, styles: NewStyleMenu(srv)}
}

func (p *Panel) Title() string { return i18n.Translate("References") }

func (p *Panel) OnClose() {}

// Focus moves the keyboard focus to the search field.
func (p *Panel) Focus() { p.list.Focus() }

func (p *Panel) refresh() {
	p.refs = p.srv.References().Get()
	p.rows = map[string]row{}
	p.counts = [filterCount]int{}
	var items []Item
	add := func(item Item, r row, filters ...filter) {
		for _, f := range filters {
			p.counts[f]++
			if f == p.filter {
				items = append(items, item)
				p.rows[item.ID] = r
			}
		}
	}

	for i, file := range p.refs.Files {
		id := strconv.Itoa(i) + ":"
		name := filepath.Base(file.Path)
		if file.Err != nil {
			problem := file.Err.Error()
			if errors.Is(file.Err, fs.ErrNotExist) {
				problem = i18n.Translate("The file does not exist")
			}
			add(Item{ID: id + "file", Title: name, Problem: problem, Search: name}, row{file: file.Path}, filterProblems)
		}
		for _, offset := range file.Broken {
			add(Item{ID: id + "broken" + strconv.Itoa(offset), Title: name, Problem: i18n.Translate("An entry can't be read"), Search: name},
				row{file: file.Path, offset: offset}, filterProblems)
		}
		for j, r := range file.References {
			duplicate := p.refs.IsDuplicate(i, j)
			item := NewItem(id+r.Key, r)
			if duplicate {
				item.ID += ":" + strconv.Itoa(j)
			}
			item.Uses = len(p.refs.Uses[r.Key])
			item.Problem = Problem(r, duplicate)
			filters := []filter{filterAll, filterUnused}
			if item.Uses > 0 {
				filters[1] = filterCited
			}
			if item.Problem != "" {
				filters = append(filters, filterProblems)
			}
			add(item, row{key: r.Key, file: file.Path, offset: r.Offset}, filters...)
		}
	}
	for _, key := range p.refs.Unknown() {
		use := p.refs.Uses[key][0]
		add(Item{ID: "missing:" + key, Title: "@" + key, Key: "@" + key, Problem: i18n.Translate("Cited, but not in the bibliography"), Search: key, Uses: len(p.refs.Uses[key])},
			row{file: use.File, offset: use.Start, missing: key}, filterProblems)
	}
	p.list.SetItems(items)
}

func (p *Panel) update(gtx C) {
	if p.refs != p.srv.References().Get() {
		p.refresh()
	}
	for i := range p.filterBtns {
		if p.filterBtns[i].Clicked(gtx) {
			p.filter = filter(i)
			p.refresh()
		}
	}
	for _, evt := range p.list.Update(gtx) {
		r := p.rows[evt.ID]
		switch {
		case evt.Kind == Opened, evt.Kind != Selected && r.key == "":
			p.host.Open(r.file, r.offset)
		case evt.Kind == Confirmed:
			p.host.Cite(r.key)
		}
	}
	r := p.rows[p.list.Selected]
	if p.citeBtn.Clicked(gtx) && r.key != "" {
		p.host.Cite(r.key)
	}
	if p.openBtn.Clicked(gtx) && r.file != "" {
		p.host.Open(r.file, r.offset)
	}
	if p.moreBtn.Clicked(gtx) && r.missing != "" {
		p.host.Add(r.missing)
	}
	if p.firstBtn.Clicked(gtx) {
		p.host.Add("")
	}
}

func (p *Panel) LayoutHeader(gtx C, th *theme.Theme) D {
	// The header is drawn before update is called, and drawing a button drops its clicks.
	if p.addBtn.Clicked(gtx) {
		p.host.Add("")
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, heading(th, p.Title()).Layout)
		}),
		layout.Rigid(func(gtx C) D {
			if p.srv.CurrentProjectDir() == "" && p.srv.References().ActiveDocument() == "" {
				gtx = gtx.Disabled()
			}
			return p.addBtn.Layout(gtx, th, widgets.IconButtonStyle{Icon: addIcon, Tip: i18n.Translate("Add Reference"), Shortcut: p.srv.Keymap().Label(keymap.AddReference), TipSide: layout.W})
		}),
	)
}

func (p *Panel) Layout(gtx C, th *theme.Theme) D {
	p.update(gtx)
	if p.refs.IsEmpty() && p.counts[filterProblems] == 0 {
		return p.layoutEmpty(gtx, th)
	}
	side := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Bottom: unit.Dp(6)}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			inset := side
			inset.Top = unit.Dp(4)
			return inset.Layout(gtx, func(gtx C) D { return p.list.LayoutSearch(gtx, th, i18n.Translate("Search")) })
		}),
		layout.Rigid(func(gtx C) D {
			return side.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Min = image.Point{}
						return mutedLabel(th, i18n.Translate("Style")).Layout(gtx)
					}),
					layout.Flexed(1, func(gtx C) D { return p.styles.Layout(gtx, th) }),
				)
			})
		}),
		layout.Rigid(func(gtx C) D { return side.Layout(gtx, func(gtx C) D { return p.layoutFilters(gtx, th) }) }),
		layout.Flexed(1, func(gtx C) D {
			if p.list.Len() == 0 {
				text := i18n.Translate("No results")
				if p.filter == filterProblems && p.counts[filterProblems] == 0 {
					text = i18n.Translate("No problems were found.")
				}
				return layout.UniformInset(unit.Dp(12)).Layout(gtx, mutedLabel(th, text).Layout)
			}
			return p.list.Layout(gtx, th, func(gtx C, item Item) D { return p.layoutActions(gtx, th, item) })
		}),
	)
}

func (p *Panel) layoutFilters(gtx C, th *theme.Theme) D {
	titles := [filterCount]string{
		i18n.Translate("All"), i18n.Translate("Cited"), i18n.Translate("Not Cited"), i18n.Translate("Problems"),
	}
	children := make([]layout.Widget, filterCount)
	for i, title := range titles {
		if count := p.counts[i]; count > 0 {
			title += " " + strconv.Itoa(count)
		}
		children[i] = func(gtx C) D { return widgets.Choice(gtx, th, &p.filterBtns[i], title, p.filter == filter(i)) }
	}
	return widgets.Flow{Gap: unit.Dp(2)}.Layout(gtx, children...)
}

// layoutActions lays out the buttons of the selected row.
func (p *Panel) layoutActions(gtx C, th *theme.Theme, item Item) D {
	if item.ID != p.list.Selected {
		return D{}
	}
	r := p.rows[item.ID]
	if r.missing != "" {
		return widgets.ButtonStyle{Text: i18n.Translate("Add")}.Layout(gtx, th, &p.moreBtn)
	}
	button := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, TipSide: layout.S, Size: unit.Dp(24)})
		})
	}
	if r.key == "" {
		return D{}
	}
	return layout.Flex{}.Layout(gtx,
		button(&p.citeBtn, citeIcon, i18n.Translate("Cite at the Caret")),
		button(&p.openBtn, editIcon, i18n.Translate("Edit Reference")),
	)
}

func (p *Panel) layoutEmpty(gtx C, th *theme.Theme) D {
	return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx C) D {
		canAdd := p.srv.CurrentProjectDir() != "" || p.srv.References().ActiveDocument() != ""
		text := i18n.Translate("The books, articles and websites of the project are listed here. Add the first one, or import a BibTeX file from Zotero or another program.")
		if !canAdd {
			text = i18n.Translate("Open a project to see its references.")
		}
		return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(12))}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize, text)
				lb.Color = widgets.MutedColor(th)
				return lb.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				if !canAdd {
					return D{}
				}
				gtx.Constraints.Min = image.Point{}
				return widgets.ButtonStyle{Text: i18n.Translate("Add Reference"), Icon: addIcon}.Layout(gtx, th, &p.firstBtn)
			}),
		)
	})
}
