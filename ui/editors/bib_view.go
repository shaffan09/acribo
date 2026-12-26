package editors

import (
	"errors"
	"image"
	"log"
	"path/filepath"
	"slices"
	"strconv"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

	"acribo/editor"
	"acribo/i18n"
	"acribo/keymap"
	"acribo/service"
	"acribo/service/settings"
	"acribo/typst/bibtex"
	"acribo/typst/markup"
	"acribo/ui/references"
	"acribo/utils"
	"acribo/widgets"
	appIcons "acribo/widgets/icons"
)

var (
	BibEditorViewID = view.NewViewID("BibEditor")

	bibIcon     = appIcons.NewSvgIcon(appIcons.BookOpen)
	addIcon     = appIcons.NewSvgIcon(appIcons.Plus)
	undoIcon    = appIcons.NewSvgIcon(appIcons.Undo)
	redoIcon    = appIcons.NewSvgIcon(appIcons.Redo)
	removeIcon  = appIcons.NewSvgIcon(appIcons.Trash)
	sourceIcon  = appIcons.NewSvgIcon(appIcons.FileCode)
	backIcon    = appIcons.NewSvgIcon(appIcons.ArrowLeft)
	problemIcon = appIcons.NewSvgIcon(appIcons.TriangleAlert)
)

// Sizes of the visual editor.
const (
	bibListWidth = unit.Dp(300)
	bibFormWidth = unit.Dp(720)
	bibMinWidth  = unit.Dp(620)
)

// BibEditor edits a bibliography as source code, or with a form for each reference. Both
// change the same text.
type BibEditor struct {
	*view.BaseView
	document
	srv        *service.ServiceFacade
	header     *editorHeader
	targetFile string

	visualMode bool
	focus      bool
	// laidOut and pendingGoTo are used like in TypstEditor.
	laidOut     bool
	pendingGoTo func(text string) (line, col int)

	file     *bibtex.File
	revision int
	refs     *service.References
	// selected is the index of the entry in the form, and selectedKey its key.
	selected    int
	selectedKey string
	// showForm is set if the form is displayed instead of the list in a narrow window.
	showForm bool

	list    references.List
	form    references.Form
	preview *references.Preview
	styles  *references.StyleMenu

	addBtn, undoBtn, redoBtn     widgets.IconButton
	backBtn, removeBtn, showBtn  widgets.IconButton
	brokenBtn, firstBtn, openBtn widget.Clickable
}

func NewBibEditor(srv *service.ServiceFacade) view.View {
	be := &BibEditor{BaseView: &view.BaseView{}, srv: srv, styles: references.NewStyleMenu(srv), preview: references.NewPreview(srv.RefreshWindow)}
	be.styles.Menu.AlignEnd = true
	be.form.Apply = func(edit bibtex.Edit) bool { return be.ApplyChange(markup.Change(edit)) }
	be.form.IsUsed = func(key string) bool { return be.file.Find(key) >= 0 || be.srv.References().Get().IsUsed(key) }
	be.form.Rename = be.rename
	return be
}

func (be *BibEditor) ID() view.ViewID { return BibEditorViewID }

func (be *BibEditor) Title() string { return filepath.Base(be.targetFile) }

func (be *BibEditor) OnNavTo(intent view.Intent) error {
	be.BaseView.OnNavTo(intent)
	path, ok := intent.Params["path"].(string)
	if !ok {
		return errors.New("missing parameters")
	}
	be.targetFile = path
	showDiff := be.srv.Workspace().GitRepo().Branch != ""
	srcEditor, err := editor.NewTextEditor(path, showDiff, be.srv.Settings().Editor())
	if err != nil {
		return err
	}
	if err := srcEditor.BindWorkspaceWatcher(be.srv); err != nil {
		srcEditor.Close()
		return err
	}
	be.srcEditor = srcEditor
	be.laidOut, be.file, be.selected = false, nil, 0
	be.srcEditor.SetupGrammar(be.srv.Grammar(), be.srv.RefreshWindow)
	be.header = newEditorHeader(be.srv.CurrentProjectDir(), path, be.headerActions())
	be.visualMode = be.srv.Settings().Layout().BibliographyMode == settings.VisualMode
	return nil
}

func (be *BibEditor) headerActions() []editorHeaderAction {
	return []editorHeaderAction{
		{
			Name:      i18n.Translate("Visual Editor"),
			Shortcut:  func() string { return be.srv.Keymap().Label(keymap.ToggleVisual) },
			Icon:      visualIcon,
			Active:    func() bool { return be.visualMode },
			OnClicked: func(gtx C) { be.ToggleVisual() },
		},
		historyAction(be.srv, be.File),
		{
			Name:     i18n.Translate("Find & Replace"),
			Shortcut: func() string { return be.srv.Keymap().Label(keymap.Find) },
			Icon:     searchIcon,
			OnClicked: func(gtx C) {
				if be.visualMode {
					be.list.Focus()
					be.showForm = false
					return
				}
				be.srcEditor.ToggleSearchBar(gtx)
			},
		},
	}
}

// ToggleVisual switches between the source code and the form. The same entry is shown.
func (be *BibEditor) ToggleVisual() {
	be.setVisual(!be.visualMode)
	layout := be.srv.Settings().Layout()
	layout.BibliographyMode = settings.SourceMode
	if be.visualMode {
		layout.BibliographyMode = settings.VisualMode
	}
	if err := layout.Save(); err != nil {
		log.Println("save editor mode failed: ", err)
	}
}

func (be *BibEditor) setVisual(visual bool) {
	be.parse()
	if visual && !be.visualMode {
		caret, _ := be.srcEditor.Selection()
		be.selectAt(caret)
	} else if !visual && be.visualMode && be.selected < len(be.file.Entries) {
		be.revealSource(be.file.Entries[be.selected].Start)
	}
	be.visualMode, be.focus = visual, true
	be.srv.RefreshWindow()
}

// revealSource moves the caret of the source code.
func (be *BibEditor) revealSource(offset int) {
	be.GoTo(func(text string) (line, col int) { return utils.LineAt([]rune(text), offset) })
}

// showSource switches to the source code at an offset. The mode for other files is kept.
func (be *BibEditor) showSource(offset int) {
	be.visualMode, be.focus = false, true
	be.revealSource(offset)
}

// File returns the path of the edited file.
func (be *BibEditor) File() string { return be.targetFile }

// GoTo moves the caret to the position returned by resolve, and shows the entry there.
func (be *BibEditor) GoTo(resolve func(text string) (line, col int)) {
	be.pendingGoTo = resolve
	be.srv.RefreshWindow()
}

// Focus moves the keyboard focus to the list or the text.
func (be *BibEditor) Focus(gtx C) {
	if be.visualMode {
		be.list.Focus()
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	be.srcEditor.Focus(gtx)
}

// LayoutStatus lets the status bar display the state of the file.
func (be *BibEditor) LayoutStatus(gtx C, th *theme.Theme) D {
	return be.srcEditor.LayoutStatus(gtx, th, be.srv)
}

func (be *BibEditor) OnFinish() {
	be.BaseView.OnFinish()
	be.preview.Close()
	if be.srcEditor != nil {
		be.srcEditor.Close()
	}
}

// parse updates the entries after a change of the text, or of the citations in the project.
func (be *BibEditor) parse() {
	refs := be.srv.References().Get()
	changed := be.file == nil || be.revision != be.srcEditor.Revision()
	if !changed && refs == be.refs {
		return
	}
	be.refs = refs
	if changed {
		first := be.file == nil
		be.revision = be.srcEditor.Revision()
		be.file = bibtex.Parse([]rune(be.srcEditor.Text()))
		entries := be.file.Entries
		// The entries may have moved, for example after an undo.
		if at := be.selected; !first && (at >= len(entries) || entries[at].Key != be.selectedKey) {
			if found := be.file.Find(be.selectedKey); found >= 0 {
				be.selected = found
			}
		}
		be.choose(max(min(be.selected, len(entries)-1), 0))
	}

	keys := map[string]int{}
	for _, e := range be.file.Entries {
		keys[e.Key]++
	}
	items := make([]references.Item, len(be.file.Entries))
	for i, r := range be.file.References() {
		items[i] = references.NewItem(strconv.Itoa(i), r)
		items[i].Uses = len(refs.Uses[r.Key])
		items[i].Problem = references.Problem(r, keys[r.Key] > 1)
	}
	be.list.SetItems(items)
}

func (be *BibEditor) choose(entry int) {
	be.selected, be.selectedKey = entry, ""
	if entry < len(be.file.Entries) {
		be.selectedKey = be.file.Entries[entry].Key
	}
	be.list.Selected = strconv.Itoa(entry)
}

// selectAt shows the entry at an offset of the source code.
func (be *BibEditor) selectAt(offset int) {
	for i, e := range be.file.Entries {
		if i == 0 || e.Start <= offset {
			be.choose(i)
		}
	}
	be.list.Reveal()
}

// readOnly reports whether the form can't change the file, and why.
func (be *BibEditor) readOnly() (bool, string) {
	if be.srv.References().IsSynced(be.targetFile) {
		return true, i18n.Translate("This file is synchronized with TPIX, which replaces all changes. Change the references there.")
	}
	return !be.CanEdit(), ""
}

func (be *BibEditor) rename(name string) error {
	be.parse()
	entry := be.file.Entries[be.selected]
	count := 0
	for _, e := range be.file.Entries {
		if e.Key == entry.Key {
			count++
		}
	}
	if count > 1 {
		// The citations belong to the other entry.
		edit, ok := be.file.SetKey(be.selected, name)
		if !ok || !be.ApplyChange(markup.Change(edit)) {
			return errors.New(i18n.Translate("The document is read-only."))
		}
	} else if err := be.srv.References().Rename(be.targetFile, entry.Key, name); err != nil {
		return err
	}
	be.selectedKey = name
	return nil
}

// add opens the dialog for a new reference in this file.
func (be *BibEditor) add() {
	be.srv.RequestSwitch(references.AddIntent(references.AddOptions{
		Add: func(source string) error {
			edit := bibtex.Parse([]rune(be.srcEditor.Text())).Add(source)
			if !be.ApplyChange(markup.Change(edit)) {
				return errors.New(i18n.Translate("The document is read-only."))
			}
			be.parse()
			be.choose(len(be.file.Entries) - 1)
			be.list.Reveal()
			be.showForm = true
			be.srv.References().Refresh()
			return nil
		},
		IsUsed: be.form.IsUsed,
	}))
}

func (be *BibEditor) update(gtx C) {
	if be.pendingGoTo != nil && be.laidOut {
		line, col := be.pendingGoTo(be.srcEditor.Text())
		be.pendingGoTo = nil
		be.srcEditor.RevealLine(line, col)
		if be.visualMode {
			be.parse()
			be.selectAt(utils.OffsetAt([]rune(be.srcEditor.Text()), line, col))
			be.showForm = true
		}
		be.focus = true
	}
	if be.focus {
		be.focus = false
		be.Focus(gtx)
	}
}

func (be *BibEditor) updateVisual(gtx C) {
	if be.form.Focused(gtx) || be.list.Focused(gtx) {
		for _, id := range be.srv.Keymap().Pressed(gtx, keymap.Editor, nil) {
			switch id {
			case keymap.Find:
				be.list.Focus()
				be.showForm = false
			case keymap.Save, keymap.ToggleLock:
				be.srcEditor.Run(gtx, id)
			}
		}
		for {
			// All fields have the history of the file.
			evt, ok := gtx.Event(
				key.Filter{Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
				key.Filter{Name: "Y", Required: key.ModShortcut},
			)
			if !ok {
				break
			}
			if e, ok := evt.(key.Event); ok && e.State == key.Press {
				if e.Name == "Y" || e.Modifiers.Contain(key.ModShift) {
					be.srcEditor.Redo()
				} else {
					be.srcEditor.Undo()
				}
			}
		}
	}
	if be.undoBtn.Clicked(gtx) {
		be.srcEditor.Undo()
	}
	if be.redoBtn.Clicked(gtx) {
		be.srcEditor.Redo()
	}
	be.parse()
	for _, evt := range be.list.Update(gtx) {
		entry, _ := strconv.Atoi(evt.ID)
		be.choose(entry)
		be.showForm = be.showForm || evt.Kind != references.Selected
		if evt.Kind == references.Opened || evt.Kind == references.Confirmed {
			be.form.FocusFirst()
		}
	}
	if be.addBtn.Clicked(gtx) || be.firstBtn.Clicked(gtx) {
		be.add()
	}
	if be.backBtn.Clicked(gtx) {
		be.showForm = false
		be.list.Focus()
	}
	if be.brokenBtn.Clicked(gtx) && len(be.file.Broken) > 0 {
		be.showSource(be.file.Broken[0])
	}
	if be.selected < len(be.file.Entries) {
		if be.showBtn.Clicked(gtx) || be.openBtn.Clicked(gtx) {
			be.showSource(be.file.Entries[be.selected].Start)
		}
		if readOnly, _ := be.readOnly(); be.removeBtn.Clicked(gtx) && !readOnly {
			be.ApplyChange(markup.Change(be.file.Delete(be.selected)))
			be.showForm = false
			be.parse()
		}
	}
}

func (be *BibEditor) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	be.update(gtx)
	defer func() {
		be.laidOut = true
		if be.pendingGoTo != nil {
			gtx.Execute(op.InvalidateCmd{})
		}
	}()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return be.header.Layout(gtx, th) }),
		layout.Flexed(1, func(gtx C) D {
			if !be.visualMode {
				return be.srcEditor.Layout(gtx, th, be.srv.Settings().Editor())
			}
			be.srcEditor.Prepare(gtx, th, be.srv.Settings().Editor())
			be.updateVisual(gtx)
			return be.layoutVisual(gtx, th)
		}),
	)
}

func (be *BibEditor) layoutVisual(gtx C, th *theme.Theme) D {
	size := gtx.Constraints.Max
	gtx.Constraints = layout.Exact(size)
	if len(be.file.Entries) == 0 {
		return be.layoutEmpty(gtx, th)
	}
	if size.X < gtx.Dp(bibMinWidth) {
		if be.showForm {
			return be.layoutForm(gtx, th, true)
		}
		return be.layoutList(gtx, th)
	}
	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			width := min(gtx.Dp(bibListWidth), size.X*2/5)
			gtx.Constraints = layout.Exact(image.Pt(width, size.Y))
			be.layoutList(gtx, th)
			line := max(1, gtx.Dp(unit.Dp(1)))
			paint.FillShape(gtx.Ops, widgets.LineColor(th), clip.Rect{Min: image.Pt(width-line, 0), Max: image.Pt(width, size.Y)}.Op())
			return D{Size: image.Pt(width, size.Y)}
		}),
		layout.Flexed(1, func(gtx C) D { return be.layoutForm(gtx, th, false) }),
	)
}

func (be *BibEditor) layoutEmpty(gtx C, th *theme.Theme) D {
	return layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Point{}
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(380)))
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(14))}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return bibIcon.Layout(gtx, widgets.FaintColor(th), th.TextSize*2.4) }),
			layout.Rigid(func(gtx C) D {
				if len(be.file.Broken) == 0 {
					lb := material.Label(th.Theme, th.TextSize, i18n.Translate("This bibliography is empty."))
					lb.Color = widgets.MutedColor(th)
					return lb.Layout(gtx)
				}
				return be.layoutBroken(gtx, th)
			}),
			layout.Rigid(func(gtx C) D {
				return widgets.ButtonStyle{Text: i18n.Translate("Add Reference"), Icon: addIcon, Primary: true}.Layout(gtx, th, &be.firstBtn)
			}),
		)
	})
}

// layoutBroken explains that Typst can't read some of the entries.
func (be *BibEditor) layoutBroken(gtx C, th *theme.Theme) D {
	return layoutNotice(gtx, th, i18n.Translate("Typst can't read this file, as it has mistakes: %d", len(be.file.Broken)), i18n.Translate("Show in Source"), &be.brokenBtn)
}

// layoutNotice lays out a warning with an optional button.
func layoutNotice(gtx C, th *theme.Theme, text, button string, btn *widget.Clickable) D {
	card := widgets.CardStyle{Fill: misc.WithAlpha(widgets.DangerColor, 0x14), Border: misc.WithAlpha(widgets.DangerColor, 0x50), Radius: widgets.Radius, Inset: layout.UniformInset(unit.Dp(10))}
	return card.Layout(gtx, func(gtx C) D {
		children := []layout.FlexChild{layout.Rigid(func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return problemIcon.Layout(gtx, widgets.DangerColor, th.TextSize*1.2) }),
				layout.Flexed(1, func(gtx C) D { return material.Label(th.Theme, th.TextSize*0.95, text).Layout(gtx) }),
			)
		})}
		if button != "" {
			children = append(children, layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return widgets.ButtonStyle{Text: button}.Layout(gtx, th, btn)
			}))
		}
		return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx, children...)
	})
}

func (be *BibEditor) layoutList(gtx C, th *theme.Theme) D {
	button := func(btn *widgets.IconButton, icon *appIcons.SvgIcon, tip string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			if readOnly, _ := be.readOnly(); readOnly {
				gtx = gtx.Disabled()
			}
			return btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, TipSide: layout.S})
		})
	}
	side := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Bottom: unit.Dp(8)}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			inset := side
			inset.Top = unit.Dp(4)
			return inset.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						return be.list.LayoutSearch(gtx, th, i18n.Translate("Search %d references", len(be.file.Entries)))
					}),
					button(&be.undoBtn, undoIcon, i18n.Translate("Undo")),
					button(&be.redoBtn, redoIcon, i18n.Translate("Redo")),
					button(&be.addBtn, addIcon, i18n.Translate("Add Reference")),
				)
			})
		}),
		layout.Rigid(func(gtx C) D {
			if len(be.file.Broken) == 0 {
				return D{}
			}
			return side.Layout(gtx, func(gtx C) D { return be.layoutBroken(gtx, th) })
		}),
		layout.Flexed(1, func(gtx C) D {
			if be.list.Len() == 0 {
				return side.Layout(gtx, func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize, i18n.Translate("No results"))
					lb.Color = widgets.MutedColor(th)
					return lb.Layout(gtx)
				})
			}
			return be.list.Layout(gtx, th, nil)
		}),
	)
}

func (be *BibEditor) layoutForm(gtx C, th *theme.Theme, narrow bool) D {
	size := gtx.Constraints.Max
	readOnly, reason := be.readOnly()
	be.form.ReadOnly = readOnly
	entry := be.file.Entries[be.selected]
	be.form.Uses = len(be.srv.References().Get().Uses[entry.Key])

	inset := layout.Inset{Top: unit.Dp(4), Left: unit.Dp(18), Right: unit.Dp(6)}
	inset.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(bibFormWidth))
		gtx.Constraints.Min = gtx.Constraints.Max
		return be.form.Layout(gtx, th, be.file, be.selected, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return be.layoutFormHead(gtx, th, narrow, readOnly) }),
				layout.Rigid(func(gtx C) D {
					if reason == "" {
						return D{}
					}
					return layoutNotice(gtx, th, reason, "", nil)
				}),
				layout.Rigid(func(gtx C) D { return references.LayoutPreviewCard(gtx, th, be.srv, be.preview, &entry) }),
			)
		})
	})
	return D{Size: size}
}

func (be *BibEditor) layoutFormHead(gtx C, th *theme.Theme, narrow, readOnly bool) D {
	uses := i18n.Translate("Not cited")
	if be.form.Uses > 0 {
		uses = i18n.Translate("Citations: %d", be.form.Uses)
	}
	button := func(btn *widgets.IconButton, icon *appIcons.SvgIcon, tip string, disabled bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			if disabled {
				gtx = gtx.Disabled()
			}
			return btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, TipSide: layout.W})
		})
	}
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			if !narrow {
				return D{}
			}
			return be.backBtn.Layout(gtx, th, widgets.IconButtonStyle{Icon: backIcon, Tip: i18n.Translate("Back to the List"), TipSide: layout.E})
		}),
		layout.Flexed(1, func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.9, uses)
			lb.Color = widgets.MutedColor(th)
			return lb.Layout(gtx)
		}),
		layout.Rigid(func(gtx C) D { return be.styles.Layout(gtx, th) }),
		button(&be.showBtn, sourceIcon, i18n.Translate("Show in Source"), false),
		button(&be.removeBtn, removeIcon, i18n.Translate("Delete Reference"), readOnly),
	)
}

// keys returns the keys of all entries. It is used by the tests.
func (be *BibEditor) keys() []string {
	be.parse()
	var keys []string
	for _, e := range be.file.Entries {
		keys = append(keys, e.Key)
	}
	return slices.Clip(keys)
}
