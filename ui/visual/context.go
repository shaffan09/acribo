package visual

import (
	"image"
	"io"
	"math"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/typst/markup"
	"acribo/typst/richdoc"
	"acribo/widgets"
)

// contextMenu is displayed at the pointer.
type contextMenu struct {
	menu widgets.DropMenu
	at   image.Point
	// citation is the one below the pointer.
	citation *markup.Citation
	// wasOpen is used to return the focus.
	wasOpen bool
}

// openMenu opens the context menu. The caret is moved, unless the selection is clicked.
func (v *View) openMenu(gtx C, th *theme.Theme, at f32.Point, p richdoc.Pos) {
	from, to := v.doc.PosAt(min(v.caret, v.anchor)), v.doc.PosAt(max(v.caret, v.anchor))
	start, end := v.doc.Span(from, to, p.Block)
	if selected := v.doc.IsPartSelected(from, to, p.Block) || start < end && start <= p.Index && p.Index <= end; !selected {
		v.moveTo(p, false)
	}
	v.suggest.close()
	v.context.at, v.context.citation = at.Round(), nil
	if v.doc.Blocks[p.Block].Kind.IsText() {
		block, point := v.hit(gtx, th, at)
		if piece, ok := v.layoutBlock(gtx, th, block).pieceAt(point); ok && piece.chip {
			if c, ok := v.citationIn(v.doc.Items(block)[piece.from]); ok {
				v.context.citation = &c
			}
		}
	}
	if !v.context.menu.IsOpen() {
		v.context.menu.Toggle(gtx)
	}
}

func (v *View) layoutContextMenu(gtx C, th *theme.Theme) {
	c := &v.context
	if !c.menu.IsOpen() {
		if c.wasOpen {
			c.wasOpen, v.focus = false, true
			gtx.Execute(op.InvalidateCmd{})
		}
		return
	}
	c.wasOpen = true
	c.menu.Width = unit.Dp(260)
	c.menu.Above = c.at.Y > v.size.Y/2
	c.menu.Shift = min(v.size.X-c.at.X-gtx.Dp(c.menu.Width)-gtx.Dp(unit.Dp(8)), 0)
	defer op.Offset(c.at).Push(gtx.Ops).Pop()
	c.menu.Layout(gtx, th, func(gtx C) D { return D{} }, v.contextItems())
}

func (v *View) contextItems() []widgets.MenuItem {
	at := v.doc.PosAt(v.caret).Block
	b := &v.doc.Blocks[at]
	canEdit := v.editor.CanEdit()
	var items []widgets.MenuItem
	later := func(run func(gtx C)) func() { return func() { v.actions = append(v.actions, run) } }
	if v.caret != v.anchor {
		if canEdit {
			items = append(items, widgets.MenuItem{Label: i18n.Translate("Cut"), OnClick: later(func(gtx C) { v.copy(gtx, true) })})
		}
		items = append(items, widgets.MenuItem{Label: i18n.Translate("Copy"), OnClick: later(func(gtx C) { v.copy(gtx, false) })})
	}
	if !canEdit {
		return append(items, widgets.MenuItem{Label: i18n.Translate("Select All"), OnClick: func() { v.selectAll(v.doc.PosAt(v.caret)) }})
	}
	items = append(items, widgets.MenuItem{Label: i18n.Translate("Paste"), OnClick: later(func(gtx C) { gtx.Execute(clipboard.ReadCmd{Tag: v}) })}, widgets.MenuItem{})

	key := func(id keymap.ID) string { return v.host.Keymap.Label(id) }
	if c := v.context.citation; c != nil && v.host.Cite != nil {
		items = append(items, widgets.MenuItem{Label: i18n.Translate("Edit Citation"), Icon: citationIcon, OnClick: func() { v.host.Cite(c.Start, c.End, c) }}, widgets.MenuItem{})
	}
	if e := b.Element; e != nil && b.Part.RowSpan > 0 {
		if v.doc.CanMerge(v.anchor, v.caret) {
			items = append(items, widgets.MenuItem{Label: i18n.Translate("Merge Cells"), Icon: mergeIcon, OnClick: v.mergeCells})
		}
		if b.Part.RowSpan*b.Part.ColSpan > 1 {
			items = append(items, widgets.MenuItem{Label: i18n.Translate("Split Cell"), Icon: splitIcon, OnClick: v.splitCell})
		}
		row, col := b.Part.Row, b.Part.Col
		items = append(items,
			widgets.MenuItem{Label: i18n.Translate("Insert Row Below"), OnClick: func() { v.apply(v.doc.InsertRow(at, row, true)) }},
			widgets.MenuItem{Label: i18n.Translate("Insert Column After"), OnClick: func() { v.apply(v.doc.InsertColumn(at, col, true)) }},
			widgets.MenuItem{Label: i18n.Translate("Delete Row"), OnClick: func() { v.apply(v.doc.DeleteRow(at, row)) }},
			widgets.MenuItem{Label: i18n.Translate("Delete Column"), OnClick: func() { v.apply(v.doc.DeleteColumn(at, col)) }},
			widgets.MenuItem{})
	} else {
		items = append(items,
			widgets.MenuItem{Label: i18n.Translate("Move Up"), Detail: key(keymap.MoveUp), OnClick: func() { v.Run(keymap.MoveUp) }},
			widgets.MenuItem{Label: i18n.Translate("Move Down"), Detail: key(keymap.MoveDown), OnClick: func() { v.Run(keymap.MoveDown) }},
			widgets.MenuItem{Label: i18n.Translate("Duplicate"), Detail: key(keymap.Duplicate), OnClick: func() { v.Run(keymap.Duplicate) }},
		)
	}
	if b.Kind.IsText() && v.host.Cite != nil {
		items = append(items, widgets.MenuItem{Label: i18n.Translate("Insert Citation"), Icon: citationIcon, Detail: key(keymap.InsertCitation), OnClick: v.insertCitation})
	}
	if b.Kind.IsText() && v.host.AddNote != nil {
		items = append(items, widgets.MenuItem{Label: i18n.Translate("Add Comment"), Icon: noteIcon, Detail: key(keymap.AddComment), OnClick: v.host.AddNote})
	}
	if labeled := v.labelBlock(); labeled >= 0 {
		items = append(items, widgets.MenuItem{Label: i18n.Translate("Label"), Detail: v.doc.Label(labeled), OnClick: v.editLabel})
	}
	if b.Element != nil {
		items = append(items,
			widgets.MenuItem{Label: i18n.Translate("Edit Typst Code"), Icon: sourceIcon, OnClick: func() { v.apply(v.doc.ShowSource(at)) }},
			widgets.MenuItem{Label: i18n.Translate("Delete"), Icon: removeIcon, OnClick: func() { v.apply(v.doc.RemoveElement(at)) }})
	}
	return items
}

// copy writes the selection to the clipboard, and removes it if cut is set.
func (v *View) copy(gtx C, cut bool) {
	if v.caret == v.anchor {
		return
	}
	source := v.doc.Selection(v.doc.PosAt(v.anchor), v.doc.PosAt(v.caret))
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(source))})
	if cut {
		v.apply(v.doc.Delete(v.anchor, v.caret))
	}
}

func (v *View) mergeCells() { v.applyAndFocus(v.doc.MergeCells(v.anchor, v.caret)) }
func (v *View) splitCell()  { v.applyAndFocus(v.doc.SplitCell(v.doc.PosAt(v.caret).Block)) }

// move moves the selected blocks, or the row of a table.
func (v *View) move(down bool) {
	delta := -1
	if down {
		delta = 1
	}
	at := v.doc.PosAt(v.caret).Block
	if b := &v.doc.Blocks[at]; b.Element != nil && b.Part.RowSpan > 0 {
		v.apply(v.doc.MoveRow(at, b.Part.Row, delta))
		return
	}
	v.apply(v.doc.MoveBlocks(v.anchor, v.caret, down))
}

func (v *View) moveColumn(delta int) {
	at := v.doc.PosAt(v.caret).Block
	if b := &v.doc.Blocks[at]; b.Element != nil && b.Part.RowSpan > 0 {
		v.apply(v.doc.MoveColumn(at, b.Part.Col, delta))
	}
}

// labelBlock returns the block with the caret or its figure if it can have a label, or -1.
func (v *View) labelBlock() int {
	at := v.doc.PosAt(v.caret).Block
	if !v.doc.CanLabel(at) {
		return -1
	}
	return at
}

// editLabel asks for the name which is used by references.
func (v *View) editLabel() {
	block := v.labelBlock()
	if block < 0 || v.host.EditText == nil || !v.editor.CanEdit() {
		return
	}
	doc := v.doc
	v.host.EditText(i18n.Translate("Label"), i18n.Translate("A unique name for references, for example fig:results"), v.doc.Label(block), func(name string) {
		v.sync()
		if v.focus = true; v.doc == doc {
			name = strings.Join(strings.Fields(strings.Trim(name, "<>@ ")), "-")
			v.apply(v.doc.SetLabel(block, name))
		}
	})
}

// followLabel moves to the place to which the text at a position refers.
func (v *View) followLabel(p richdoc.Pos) bool {
	block, ok := v.doc.FindLabel(v.doc.LabelAt(p))
	if ok {
		v.moveTo(richdoc.Pos{Block: block}, false)
	}
	return ok
}

// resize is a change of the width of a column with the pointer.
type resize struct {
	group, col int
	doc        *richdoc.Doc
	// left and border are the sides of the column, and x is the new right side. They are
	// relative to the group.
	left, border, x float32
}

// borderAt returns the column whose right border is at a point.
func (v *View) borderAt(gtx C, p f32.Point) (r resize, ok bool) {
	for i, top := range v.tops {
		l := v.painted[i]
		if l == nil || len(l.columns) == 0 {
			continue
		}
		x, y := p.X-float32(v.left), p.Y-float32(top)
		if y < l.rows[0] || y > l.rows[len(l.rows)-1] {
			continue
		}
		for col, border := range l.columns[1:] {
			if math.Abs(float64(x-border)) <= float64(gtx.Dp(unit.Dp(3))) {
				return resize{group: i, col: col, doc: v.doc, left: l.columns[col], border: border, x: border}, true
			}
		}
	}
	return resize{}, false
}

// setColumnWidth finishes the change of a width. It is relative to the width of the text, as
// the size of the page is not known.
func (v *View) setColumnWidth(gtx C, r resize) {
	if v.doc != r.doc || !v.editor.CanEdit() {
		return
	}
	width := min(max(r.x-r.left, float32(gtx.Dp(unit.Dp(20)))), float32(v.width))
	percent := int(math.Round(float64(width / float32(v.width) * 100)))
	v.changeColumn(r, strconv.Itoa(max(percent, 1))+"%")
}

func (v *View) changeColumn(r resize, width string) {
	first := v.groups[r.group].first
	if block, ok := v.doc.Blocks[first].Element.CellAt(0, r.col); ok {
		v.apply(v.doc.SetColumnWidth(block, r.col, width))
	}
}
