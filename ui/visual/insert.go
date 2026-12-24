package visual

import (
	"image"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/typst/markup"
	"acribo/typst/richdoc"
	"acribo/widgets"
)

// insertBlock inserts the source code of an element.
func (v *View) insertBlock(source string) {
	v.sync()
	if v.editor.CanEdit() {
		v.apply(v.doc.InsertBlock(v.anchor, v.caret, source))
	}
	v.focus = true
}

func (v *View) insertImage() {
	if v.host.ChooseImage == nil || !v.editor.CanEdit() {
		return
	}
	v.host.ChooseImage(func(path string) {
		v.queue.Post(func() {
			v.insertBlock(`#figure(image("` + strings.NewReplacer(`\`, `/`, `"`, `\"`).Replace(path) + `", width: 80%), caption: [])`)
		})
	})
}

const footnoteStart = "#footnote["

// footnoteText returns the text of a footnote.
func footnoteText(source string) (string, bool) {
	text, ok := strings.CutPrefix(source, footnoteStart)
	if !ok || !strings.HasSuffix(text, "]") {
		return "", false
	}
	return strings.TrimSuffix(text, "]"), true
}

// editFootnote edits the text of a footnote between two offsets, or adds a new one. Without a
// text it is removed.
func (v *View) editFootnote(start, end int, text string) {
	if !v.editor.CanEdit() || v.host.EditText == nil {
		return
	}
	old := v.doc.Text(start, end)
	v.host.EditText(i18n.Translate("Footnote"), i18n.Translate("The text of the footnote, or empty to remove it"), text, func(text string) {
		v.sync()
		v.focus = true
		if end > len(v.doc.Src) || v.doc.Text(start, end) != old {
			return // The file was changed in the meantime.
		}
		source := ""
		if text = strings.TrimSpace(text); text != "" {
			source = footnoteStart + text + "]"
		}
		v.apply(v.doc.ReplaceInline(start, end, source))
	})
}

func (v *View) insertFootnote() {
	at := max(v.caret, v.anchor)
	if v.doc.Blocks[v.doc.PosAt(at).Block].Kind.IsText() {
		v.editFootnote(at, at, "")
	}
}

// editObject shows the source code of an image or a divider.
func (v *View) editObject(block int) bool {
	if e := v.doc.Blocks[block].Element; e != nil && e.Bibliography != nil {
		v.openBibliography(e.Bibliography)
		return true
	}
	return v.doc.Blocks[block].Kind == richdoc.Object && v.editor.CanEdit() && v.apply(v.doc.ShowSource(block))
}

func (v *View) editLanguage(block int) {
	if v.host.EditText == nil || !v.editor.CanEdit() {
		return
	}
	v.host.EditText(i18n.Translate("Language"), i18n.Translate("The language of the code, for example python"), v.doc.Blocks[block].Element.Name, func(name string) {
		v.sync()
		if v.focus = true; block < len(v.doc.Blocks) {
			v.apply(v.doc.SetLanguage(block, strings.TrimSpace(name)))
		}
	})
}

func (v *View) insertItems() []widgets.MenuItem {
	source := func(source string) func() { return func() { v.insertBlock(source) } }
	return []widgets.MenuItem{
		{Label: i18n.Translate("Image"), Icon: imageIcon, OnClick: v.insertImage},
		{Label: i18n.Translate("Formula"), Icon: formulaIcon, OnClick: func() { v.host.EditFormula(v.caret) }},
		{Label: i18n.Translate("Code Block"), Icon: codeIcon, OnClick: source("```\n\n```")},
		{Label: i18n.Translate("Quote"), Icon: quoteIcon, OnClick: source("#quote(block: true)[]")},
		{Label: i18n.Translate("Footnote"), OnClick: v.insertFootnote},
		{Label: i18n.Translate("Citation"), Icon: citationIcon, Detail: v.host.Keymap.Label(keymap.InsertCitation), OnClick: v.insertCitation},
		{Label: i18n.Translate("Reference"), Icon: linkIcon, Detail: "@", OnClick: v.insertReference},
		{Label: i18n.Translate("Label"), OnClick: v.editLabel},
		{},
		{Label: i18n.Translate("Horizontal Line"), OnClick: source("#line(length: 100%)")},
		{Label: i18n.Translate("Page Break"), OnClick: source("#pagebreak()")},
		{Label: i18n.Translate("Table of Contents"), OnClick: source("#outline()")},
		{Label: i18n.Translate("List of References"), OnClick: v.host.AddBibliography},
	}
}

// tablePicker selects the size of a new table.
type tablePicker struct {
	open  bool
	hover image.Point // the selected size
}

const (
	pickerColumns = 8
	pickerRows    = 6
)

func (t *tablePicker) toggle(gtx C) {
	t.open = !t.open
	t.hover = image.Pt(3, 3)
	if t.open {
		gtx.Execute(key.FocusCmd{Tag: t})
	}
}

// layout displays the picker below the button if it is open.
func (t *tablePicker) layout(gtx C, th *theme.Theme, button layout.Widget, insert func(rows, columns int)) D {
	cell := gtx.Dp(unit.Dp(20))
	pad := gtx.Dp(unit.Dp(8))
	if t.open {
		t.update(gtx, cell, pad, insert)
	}
	dims := button(gtx)
	if !t.open {
		return dims
	}

	macro := op.Record(gtx.Ops)
	scrim := clip.Rect{Min: image.Pt(-1e6, -1e6), Max: image.Pt(1e6, 1e6)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &t.open)
	scrim.Pop()

	label := gtx.Sp(th.TextSize * 1.5)
	size := image.Pt(pickerColumns*cell+2*pad, pickerRows*cell+2*pad+label)
	offset := op.Offset(image.Pt(0, dims.Size.Y+gtx.Dp(unit.Dp(4)))).Push(gtx.Ops)
	widgets.Shadow(gtx, size, unit.Dp(8))
	area := clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(unit.Dp(8))).Push(gtx.Ops)
	paint.Fill(gtx.Ops, misc.WithAlpha(th.Bg, 0xff))
	event.Op(gtx.Ops, t)
	pointer.CursorPointer.Add(gtx.Ops)
	for row := range pickerRows {
		for col := range pickerColumns {
			x, y := float32(pad+col*cell), float32(pad+row*cell)
			fill := misc.WithAlpha(th.Fg, 0x14)
			if col < t.hover.X && row < t.hover.Y {
				fill = misc.WithAlpha(th.ContrastBg, 0x90)
			}
			fillRect(gtx.Ops, x+1, y+1, x+float32(cell)-1, y+float32(cell)-1, 2, fill)
		}
	}
	text := op.Offset(image.Pt(pad, pickerRows*cell+pad+gtx.Dp(unit.Dp(4)))).Push(gtx.Ops)
	gtx.Constraints = layout.Constraints{Max: image.Pt(size.X, label)}
	lb := material.Label(th.Theme, th.TextSize*0.85, i18n.Translate("%d rows, %d columns", t.hover.Y, t.hover.X))
	lb.Color = widgets.MutedColor(th)
	lb.MaxLines = 1
	lb.Layout(gtx)
	text.Pop()
	area.Pop()
	offset.Pop()
	op.Defer(gtx.Ops, macro.Stop())
	return dims
}

func (t *tablePicker) update(gtx C, cell, pad int, insert func(rows, columns int)) {
	sizeAt := func(p f32.Point) image.Point {
		return image.Pt(min(max((int(p.X)-pad)/cell+1, 1), pickerColumns), min(max((int(p.Y)-pad)/cell+1, 1), pickerRows))
	}
	for {
		evt, ok := gtx.Event(pointer.Filter{Target: t, Kinds: pointer.Move | pointer.Press})
		if !ok {
			break
		}
		if evt, ok := evt.(pointer.Event); ok {
			t.hover = sizeAt(evt.Position)
			if evt.Kind == pointer.Press {
				t.open = false
				insert(t.hover.Y, t.hover.X)
				return
			}
		}
	}
	filters := []event.Filter{pointer.Filter{Target: &t.open, Kinds: pointer.Press}, key.FocusFilter{Target: t}}
	for _, name := range []key.Name{key.NameEscape, key.NameReturn, key.NameEnter, key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow} {
		filters = append(filters, key.Filter{Focus: t, Name: name})
	}
	for {
		evt, ok := gtx.Event(filters...)
		if !ok {
			return
		}
		switch evt := evt.(type) {
		case pointer.Event:
			t.open = false
		case key.Event:
			if evt.State != key.Press {
				continue
			}
			switch evt.Name {
			case key.NameEscape:
				t.open = false
			case key.NameReturn, key.NameEnter:
				t.open = false
				insert(t.hover.Y, t.hover.X)
			case key.NameLeftArrow:
				t.hover.X = max(t.hover.X-1, 1)
			case key.NameRightArrow:
				t.hover.X = min(t.hover.X+1, pickerColumns)
			case key.NameUpArrow:
				t.hover.Y = max(t.hover.Y-1, 1)
			case key.NameDownArrow:
				t.hover.Y = min(t.hover.Y+1, pickerRows)
			}
		}
	}
}

// elementMenus are the menus for the element with the caret.
type elementMenus struct {
	rowBtn, columnBtn, widthBtn textButton
	rows, columns, widths       widgets.DropMenu
	filesBtn                    textButton
	files                       widgets.DropMenu

	merge, split, start, center, end, header, caption, language, source, remove widgets.IconButton
}

func (v *View) rowItems(block, row int) []widgets.MenuItem {
	return []widgets.MenuItem{
		{Label: i18n.Translate("Insert Row Above"), OnClick: func() { v.applyAndFocus(v.doc.InsertRow(block, row, false)) }},
		{Label: i18n.Translate("Insert Row Below"), OnClick: func() { v.applyAndFocus(v.doc.InsertRow(block, row, true)) }},
		{},
		{Label: i18n.Translate("Move Up"), Detail: v.host.Keymap.Label(keymap.MoveUp), OnClick: func() { v.applyAndFocus(v.doc.MoveRow(block, row, -1)) }},
		{Label: i18n.Translate("Move Down"), Detail: v.host.Keymap.Label(keymap.MoveDown), OnClick: func() { v.applyAndFocus(v.doc.MoveRow(block, row, 1)) }},
		{Label: i18n.Translate("Duplicate"), Detail: v.host.Keymap.Label(keymap.Duplicate), OnClick: func() { v.applyAndFocus(v.doc.Duplicate(v.caret, v.caret)) }},
		{},
		{Label: i18n.Translate("Delete Row"), OnClick: func() { v.applyAndFocus(v.doc.DeleteRow(block, row)) }},
	}
}

func (v *View) columnItems(block, col int) []widgets.MenuItem {
	return []widgets.MenuItem{
		{Label: i18n.Translate("Insert Column Before"), OnClick: func() { v.applyAndFocus(v.doc.InsertColumn(block, col, false)) }},
		{Label: i18n.Translate("Insert Column After"), OnClick: func() { v.applyAndFocus(v.doc.InsertColumn(block, col, true)) }},
		{},
		{Label: i18n.Translate("Move Left"), Detail: v.host.Keymap.Label(keymap.MoveLeft), OnClick: func() { v.applyAndFocus(v.doc.MoveColumn(block, col, -1)) }},
		{Label: i18n.Translate("Move Right"), Detail: v.host.Keymap.Label(keymap.MoveRight), OnClick: func() { v.applyAndFocus(v.doc.MoveColumn(block, col, 1)) }},
		{},
		{Label: i18n.Translate("Fit Width to Content"), OnClick: func() { v.applyAndFocus(v.doc.SetColumnWidth(block, col, "auto")) }},
		{Label: i18n.Translate("Same Width for All Columns"), OnClick: func() { v.applyAndFocus(v.doc.EqualColumns(block)) }},
		{},
		{Label: i18n.Translate("Delete Column"), OnClick: func() { v.applyAndFocus(v.doc.DeleteColumn(block, col)) }},
	}
}

func (v *View) widthItems(block int) []widgets.MenuItem {
	current := v.doc.Blocks[block].Part.Width
	items := []widgets.MenuItem{{Label: i18n.Translate("Original Size"), Checked: current == "", OnClick: func() { v.applyAndFocus(v.doc.SetWidth(block, "")) }}}
	for _, width := range []string{"25%", "50%", "75%", "100%"} {
		items = append(items, widgets.MenuItem{Label: width, Checked: current == width, OnClick: func() { v.applyAndFocus(v.doc.SetWidth(block, width)) }})
	}
	return items
}

func (v *View) applyAndFocus(edit richdoc.Edit, ok bool) {
	v.apply(edit, ok)
	v.focus = true
}

// objectOf returns the block with the image of an element, or -1.
func (v *View) objectOf(e *richdoc.Element) int {
	for i, p := range e.Parts {
		if e.Kind == markup.ImageElement && p.Kind == markup.ObjectPart {
			return e.First + i
		}
	}
	return -1
}
