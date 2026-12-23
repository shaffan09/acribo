package visual

import (
	"gioui.org/f32"

	"looz.ws/typstify/typst/richdoc"
)

// DocForTest returns the displayed document.
func (v *View) DocForTest() *richdoc.Doc { return v.doc }

// PointForTest returns the point of a position relative to the document, and false if it is
// not visible.
func (v *View) PointForTest(p richdoc.Pos) (f32.Point, bool) {
	top, ok := v.tops[p.Block]
	if !ok {
		return f32.Point{}, false
	}
	for key, l := range v.layouts {
		if key.source == v.doc.Source(p.Block) && key.kind == v.doc.Blocks[p.Block].Kind && key.width == v.width {
			line, x := l.caret(p.Index)
			at := f32.Pt(x+float32(v.left), line.y-line.ascent/2+float32(top))
			return at, at.Y >= 0 && at.Y < float32(v.size.Y)
		}
	}
	return f32.Point{}, false
}

// SizeForTest returns the size of the area with the document.
func (v *View) SizeForTest() (width, height int) { return v.size.X, v.size.Y }

// ToolbarForTest clicks a button of the toolbar.
func (v *View) ToolbarForTest(name string) {
	t := &v.toolbar
	map[string]interface{ Click() }{
		"bold": &t.bold, "code": &t.code, "link": &t.link, "bullet": &t.bullet, "numbered": &t.numbered, "formula": &t.formula, "undo": &t.undo,
	}[name].Click()
}
