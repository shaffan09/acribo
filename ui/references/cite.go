package references

import (
	"errors"
	"image"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

	"acribo/i18n"
	"acribo/service"
	"acribo/typst/markup"
	"acribo/widgets"
)

var CiteDialogViewID = view.NewViewID("CiteView")

// CiteOptions configure the dialog.
type CiteOptions struct {
	// Citation is changed. New citations are inserted if it is nil.
	Citation *markup.Citation
	// Apply changes the document.
	Apply func(citations []markup.Citation) error
}

// CiteIntent opens the dialog for citations.
func CiteIntent(options CiteOptions) view.Intent {
	return view.Intent{Target: CiteDialogViewID, ShowAsModal: true, Params: map[string]any{"options": options}}
}

// CiteDialog selects references to cite.
type CiteDialog struct {
	*view.BaseView
	srv     *service.ServiceFacade
	options CiteOptions

	refs     *service.References
	list     List
	selected []*citedKey
	form     string
	formBtns []widget.Clickable
	// selectedList has the selected references.
	selectedList widget.List

	addBtn, cancelBtn, confirmBtn widget.Clickable
	opened                        bool
	err                           error
}

// citedKey is a selected reference.
type citedKey struct {
	key        string
	supplement widget.Editor
	removeBtn  widgets.IconButton
}

func NewCiteDialog(srv *service.ServiceFacade) view.View {
	return &CiteDialog{BaseView: &view.BaseView{}, srv: srv, formBtns: make([]widget.Clickable, len(markup.Forms))}
}

func (d *CiteDialog) ID() view.ViewID { return CiteDialogViewID }

func (d *CiteDialog) Title() string {
	if d.options.Citation != nil {
		return i18n.Translate("Edit Citation")
	}
	return i18n.Translate("Insert Citation")
}

func (d *CiteDialog) OnNavTo(intent view.Intent) error {
	d.BaseView.OnNavTo(intent)
	options, ok := intent.Params["options"].(CiteOptions)
	if !ok || options.Apply == nil {
		return errors.New("missing mandatory params")
	}
	d.options = options
	if c := options.Citation; c != nil {
		d.form = c.Form
		d.add(c.Key).supplement.SetText(c.Supplement)
		d.list.Selected = c.Key
	}
	return nil
}

func (d *CiteDialog) index(key string) int {
	return slices.IndexFunc(d.selected, func(s *citedKey) bool { return s.key == key })
}

func (d *CiteDialog) add(key string) *citedKey {
	s := &citedKey{key: key}
	s.supplement.SingleLine, s.supplement.Submit = true, true
	d.selected = append(d.selected, s)
	return s
}

// choose selects a reference. The existing citation has only one.
func (d *CiteDialog) choose(key string, toggle bool) {
	i := d.index(key)
	switch {
	case d.options.Citation != nil:
		d.selected[0].key = key
	case i < 0:
		d.add(key)
	case toggle:
		d.selected = slices.Delete(d.selected, i, i+1)
	}
	d.refresh()
}

// refresh shows the references with the current selection.
func (d *CiteDialog) refresh() {
	d.refs = d.srv.References().Get()
	var items []Item
	for i, file := range d.refs.Files {
		for j, r := range file.References {
			if !d.refs.IsDuplicate(i, j) {
				item := NewItem(r.Key, r)
				item.Uses, item.Checked = len(d.refs.Uses[r.Key]), d.index(r.Key) >= 0
				items = append(items, item)
			}
		}
	}
	d.list.SetItems(items)
}

func (d *CiteDialog) citations() []markup.Citation {
	list := make([]markup.Citation, len(d.selected))
	for i, s := range d.selected {
		list[i] = markup.Citation{Key: s.key, Form: d.form, Supplement: strings.TrimSpace(s.supplement.Text())}
	}
	return list
}

func (d *CiteDialog) confirm() {
	if len(d.selected) == 0 {
		return
	}
	if d.err = d.options.Apply(d.citations()); d.err == nil {
		d.OnFinish()
	}
}

func (d *CiteDialog) update(gtx C) {
	if !d.opened {
		d.opened = true
		d.list.Focus()
	}
	if d.refs != d.srv.References().Get() {
		first := d.refs == nil
		if d.refresh(); first {
			d.list.Reveal()
		}
	}
	for {
		evt, ok := gtx.Event(key.Filter{Name: key.NameReturn, Required: key.ModShortcut})
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			d.confirm()
			return
		}
	}
	for _, evt := range d.list.Update(gtx) {
		switch {
		case evt.Kind == Clicked:
			d.choose(evt.ID, true)
		case evt.Kind == Selected && d.options.Citation != nil:
			d.choose(evt.ID, false)
		case evt.Kind == Opened:
			d.choose(evt.ID, false)
			d.confirm()
			return
		case evt.Kind == Confirmed:
			if len(d.selected) == 0 {
				d.choose(evt.ID, false)
			}
			d.confirm()
			return
		}
	}
	for i := 0; i < len(d.selected); i++ {
		s := d.selected[i]
		for {
			evt, ok := s.supplement.Update(gtx)
			if !ok {
				break
			}
			if _, ok := evt.(widget.SubmitEvent); ok {
				d.confirm()
				return
			}
		}
		if s.removeBtn.Clicked(gtx) && d.options.Citation == nil {
			d.choose(s.key, true)
			i--
		}
	}
	for i := range d.formBtns {
		if d.formBtns[i].Clicked(gtx) {
			d.form = markup.Forms[i]
		}
	}
	if d.addBtn.Clicked(gtx) {
		d.srv.RequestSwitch(AddIntent(AddOptions{Done: func(keys []string) {
			for _, key := range keys {
				d.choose(key, false)
			}
			d.list.Focus()
		}}))
	}
	if d.cancelBtn.Clicked(gtx) {
		d.OnFinish()
	} else if d.confirmBtn.Clicked(gtx) {
		d.confirm()
	}
}

func (d *CiteDialog) Layout(gtx C, th *theme.Theme) D {
	d.update(gtx)
	gap := layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return d.list.LayoutSearch(gtx, th, i18n.Translate("Search by author, title, year or key"))
				}),
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min = image.Point{}
					return widgets.ButtonStyle{Text: i18n.Translate("Add Reference"), Icon: addIcon}.Layout(gtx, th, &d.addBtn)
				}),
			)
		}),
		gap,
		layout.Flexed(1, func(gtx C) D {
			gtx.Constraints.Min = gtx.Constraints.Max
			if d.list.Len() > 0 {
				return d.list.Layout(gtx, th, nil)
			}
			return layout.Center.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				text := i18n.Translate("No results")
				if d.srv.References().Get().IsEmpty() {
					text = i18n.Translate("The project has no references yet.")
				}
				lb := mutedLabel(th, text)
				lb.TextSize = th.TextSize
				return lb.Layout(gtx)
			})
		}),
		gap,
		layout.Rigid(func(gtx C) D { return widgets.HLine(gtx, th) }),
		gap,
		layout.Rigid(func(gtx C) D { return d.layoutSelected(gtx, th) }),
		layout.Rigid(func(gtx C) D { return d.layoutForms(gtx, th) }),
		layout.Rigid(func(gtx C) D { return d.layoutCode(gtx, th) }),
		gap,
		layout.Rigid(func(gtx C) D { return d.layoutButtons(gtx, th) }),
	)
}

func (d *CiteDialog) label(key string) string {
	if r, _ := d.refs.Find(key); r != nil {
		return r.Label()
	}
	return "@" + key
}

// layoutSelected lays out the selected references with a field for the page of each.
func (d *CiteDialog) layoutSelected(gtx C, th *theme.Theme) D {
	if len(d.selected) == 0 {
		return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, mutedLabel(th, i18n.Translate("Select one or more references.")).Layout)
	}
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(132)))
	gtx.Constraints.Min.Y = 0
	d.selectedList.Axis = layout.Vertical
	return material.List(th.Theme, &d.selectedList).Layout(gtx, len(d.selected), func(gtx C, i int) D {
		s := d.selected[i]
		return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					lb := heading(th, d.label(s.key))
					lb.MaxLines = 1
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Max.X = min(gtx.Dp(unit.Dp(240)), gtx.Constraints.Max.X/2)
					return layoutInput(gtx, th, &s.supplement, i18n.Translate("Page, for example p. 12"), false)
				}),
				layout.Rigid(func(gtx C) D {
					if d.options.Citation != nil {
						return D{}
					}
					return s.removeBtn.Layout(gtx, th, widgets.IconButtonStyle{Icon: closeIcon, Tip: i18n.Translate("Remove"), TipSide: layout.W})
				}),
			)
		})
	})
}

func formTitle(form string) string {
	switch form {
	case "prose":
		return i18n.Translate("In the Sentence")
	case "author":
		return i18n.Translate("Author Only")
	case "year":
		return i18n.Translate("Year Only")
	case "full":
		return i18n.Translate("Full Reference")
	}
	return i18n.Translate("Normal")
}

func (d *CiteDialog) layoutForms(gtx C, th *theme.Theme) D {
	children := make([]layout.Widget, len(markup.Forms))
	for i, form := range markup.Forms {
		children[i] = func(gtx C) D { return widgets.Choice(gtx, th, &d.formBtns[i], formTitle(form), form == d.form) }
	}
	return widgets.Flow{Gap: unit.Dp(4)}.Layout(gtx, children...)
}

// layoutCode shows the source code, or why it can't be inserted.
func (d *CiteDialog) layoutCode(gtx C, th *theme.Theme) D {
	return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
		if d.err != nil {
			lb := mutedLabel(th, d.err.Error())
			lb.Color = widgets.DangerColor
			return lb.Layout(gtx)
		}
		var sources []string
		for _, c := range d.citations() {
			sources = append(sources, c.Sources()[0])
		}
		// The height is reserved, so that the buttons do not move.
		lb := mutedLabel(th, strings.Join(sources, " "))
		lb.Font = codeFont
		lb.MaxLines = 1
		return lb.Layout(gtx)
	})
}

func (d *CiteDialog) layoutButtons(gtx C, th *theme.Theme) D {
	button := func(btn *widget.Clickable, style widgets.ButtonStyle, enabled bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			if !enabled {
				gtx = gtx.Disabled()
			}
			return style.Layout(gtx, th, btn)
		})
	}
	confirm := i18n.Translate("Insert")
	if d.options.Citation != nil {
		confirm = i18n.Translate("Apply")
	}
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Min.X, 0)} }),
		layout.Rigid(func(gtx C) D { return layoutConfirmKeys(gtx, th) }),
		button(&d.cancelBtn, widgets.ButtonStyle{Text: i18n.Translate("Cancel")}, true),
		button(&d.confirmBtn, widgets.ButtonStyle{Text: confirm, Primary: true}, len(d.selected) > 0),
	)
}
