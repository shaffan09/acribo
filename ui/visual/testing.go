package visual

import (
	"image"

	"gioui.org/f32"

	"acribo/typst/richdoc"
)

// DocForTest returns the displayed document.
func (v *View) DocForTest() *richdoc.Doc { return v.doc }

// PointForTest returns the point of a position relative to the document, and false if it is
// not visible.
func (v *View) PointForTest(p richdoc.Pos) (f32.Point, bool) {
	group := v.groupOf[p.Block]
	top, ok := v.tops[group]
	if !ok || v.painted[group] == nil {
		return f32.Point{}, false
	}
	b := v.painted[group].blocks[p.Block-v.groups[group].first]
	line, x := b.caret(p.Index)
	at := f32.Pt(x+b.x+float32(v.left), line.y-line.ascent/2+b.y+float32(top))
	return at, at.Y >= 0 && at.Y < float32(v.size.Y)
}

// SizeForTest returns the size of the area with the document.
func (v *View) SizeForTest() (width, height int) { return v.size.X, v.size.Y }

// ToolbarForTest clicks a button of the toolbar.
func (v *View) ToolbarForTest(name string) {
	t := &v.toolbar
	map[string]interface{ Click() }{
		"bold": &t.bold, "code": &t.code, "link": &t.link, "bullet": &t.bullet, "numbered": &t.numbered, "formula": &t.formula, "undo": &t.undo, "table": &t.table, "source": &t.element.source,
		"merge": &t.element.merge, "split": &t.element.split, "next": &v.find.nextBtn, "case": &v.find.caseBtn, "replace": &v.find.replaceBtn, "replaceAll": &v.find.allBtn,
	}[name].Click()
}

// InsertForTest inserts the source code of an element at the caret.
func (v *View) InsertForTest(source string) { v.insertBlock(source) }

// ImageSizeForTest returns the displayed size of an image, or zero if it is not loaded.
func (v *View) ImageSizeForTest(block int) image.Point {
	group := v.groupOf[block]
	if l := v.painted[group]; l != nil {
		if b := l.blocks[block-v.groups[group].first]; b.image != nil {
			return b.size.Round()
		}
	}
	return image.Point{}
}

// SuggestionsForTest returns the titles in the list which is displayed while typing.
func (v *View) SuggestionsForTest() []string {
	var titles []string
	for _, s := range v.suggest.shown {
		titles = append(titles, s.title)
	}
	return titles
}

// BorderForTest returns a point at the right border of the column with a cell.
func (v *View) BorderForTest(block int) f32.Point {
	group := v.groupOf[block]
	l := v.painted[group]
	col := v.doc.Blocks[block].Part.Col
	return f32.Pt(l.columns[col+1]+float32(v.left), float32(v.tops[group])+(l.rows[0]+l.rows[1])/2)
}

// ContextMenuForTest returns the labels of the context menu if it is open.
func (v *View) ContextMenuForTest() []string {
	if !v.context.menu.IsOpen() {
		return nil
	}
	var labels []string
	for _, it := range v.contextItems() {
		if it.Label != "" {
			labels = append(labels, it.Label)
		}
	}
	return labels
}

// FindForTest sets the texts of the search bar, and returns the number of matches.
func (v *View) FindForTest(replace string) int {
	v.find.replace.SetText(replace)
	return len(v.find.matches)
}

// CitationsForTest returns the displayed texts of the citations.
func (v *View) CitationsForTest() []string {
	var labels []string
	for i := range v.doc.Blocks {
		if !v.doc.Blocks[i].Kind.IsText() {
			continue
		}
		for _, it := range v.doc.Items(i) {
			if label, _, ok := v.citationLabel(it.Text); ok && !it.IsText() {
				labels = append(labels, label)
			}
		}
	}
	return labels
}
