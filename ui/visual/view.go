package visual

import (
	"image"
	"math"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"

	"acribo/editor"
	"acribo/keymap"
	"acribo/service"
	"acribo/typst/markup"
	"acribo/typst/mathtree"
	"acribo/typst/richdoc"
	"acribo/ui/formula"
	"acribo/utils"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

// Host connects the view with the rest of the application.
type Host struct {
	Keymap *keymap.Keymap
	// Run executes a command of the text editor.
	Run func(gtx C, id keymap.ID)
	// EditFormula edits the formula at an offset, or inserts a new one.
	EditFormula func(offset int)
	// EditLink asks for the address of a link.
	EditLink func(url string, apply func(url string))
	OpenLink func(url string)
	// EditText asks for a short text. The hint is displayed while it is empty.
	EditText func(title, hint, text string, apply func(text string))
	// ChooseImage lets the user select an image. The path is relative to the document.
	ChooseImage func(insert func(path string))
	// ResolvePath returns the location of a file which is used in the document.
	ResolvePath func(path string) string
	// ShowSource shows the source code between two offsets.
	ShowSource func(start, end int)
	// References returns the references which can be cited.
	References func() *service.References
	// Cite opens the dialog for citations, which replace the text between two offsets. An
	// existing citation can be changed.
	Cite func(start, end int, c *markup.Citation)
	// AddNote asks for a comment to the selected text, and EditNote changes the one at an offset.
	AddNote  func()
	EditNote func(start int)
	// Cited is called after a citation was inserted, and AddBibliography to insert the list of
	// references.
	Cited, AddBibliography func()
	// LayoutStyles lays out the menu with the styles for citations.
	LayoutStyles func(gtx C, th *theme.Theme) D
	Invalidate   func()
}

// View displays and edits the content of a text editor.
type View struct {
	editor *editor.TextEditor
	host   Host
	queue  utils.UIQueue

	doc *richdoc.Doc
	// revision of the editor for doc.
	revision int
	// numbers are the numbers of the items of numbered lists.
	numbers []int
	// groups are the items of the list, and groupOf is the one of every block. figures are
	// the numbers of the figures by their first block.
	groups  []group
	groupOf []int
	figures map[int]int
	// caret and anchor are the last known offsets of the selection.
	caret, anchor int
	// reveal is set if the caret has to be made visible.
	reveal bool
	// pending is the style for the next typed text, if it was changed at the caret.
	pending *typing
	// goalX is the horizontal position while moving vertically, or negative.
	goalX float32

	shaper  shaper
	layouts map[layoutKey]*groupLayout
	old     map[layoutKey]*groupLayout
	render  renderer
	list    widget.List
	tops    map[int]int // the positions of the visible groups
	painted map[int]*groupLayout
	// cells are the layouts of table cells, which are kept while other cells change.
	cells, oldCells map[cellKey]*blockLayout
	left            int // the position of the column
	width           int
	size            image.Point

	click      gesture.Click
	drag       gesture.Drag
	dragging   bool
	pressed    f32.Point
	hover      f32.Point
	focus      bool
	blinkStart time.Time
	ime        ime
	reported   report
	toolbar    toolbar
	suggest    suggest
	// refs are the references, and refsVersion changes with them.
	refs        *service.References
	refsVersion int
	find        finder
	context     contextMenu
	// resizing is the column whose width is changed with the pointer.
	resizing *resize
	// actions are executed in the next update.
	actions []func(gtx C)
}

type typing struct {
	style markup.Style
	url   string
}

type layoutKey struct {
	kind         richdoc.Kind
	source       string
	level        int
	width        int
	size         float32
	face         string
	hasImage     bool
	afterHeading bool
	// element is set for the layout of an element. number is the number of the figure, and
	// stamp changes with its images.
	element bool
	number  int
	stamp   int64
	// citations changes with the labels of the citations.
	citations int
}

// New returns a view for the text of an editor.
func New(ed *editor.TextEditor, host Host) *View {
	v := &View{editor: ed, host: host, revision: -1, goalX: -1, ime: ime{next: -1}}
	v.list.Axis = layout.Vertical
	v.queue.Invalidate = host.Invalidate
	v.render.queue = &v.queue
	return v
}

// Close stops all tasks in the background.
func (v *View) Close() { v.render.close() }

// Focus requests the keyboard focus.
func (v *View) Focus() { v.focus = true }

// Focused reports whether the view has the keyboard focus.
func (v *View) Focused(gtx C) bool { return gtx.Focused(v) }

// Doc returns the displayed document, or nil before the first layout. It must not be changed.
func (v *View) Doc() *richdoc.Doc { return v.doc }

// Reveal scrolls to the caret.
func (v *View) Reveal() { v.reveal = true }

// sync updates the document after the text or the selection was changed elsewhere.
func (v *View) sync() {
	if revision := v.editor.Revision(); revision != v.revision {
		v.setDoc(richdoc.New([]rune(v.editor.Text())))
	}
	if caret, anchor := v.editor.Selection(); caret != v.caret || anchor != v.anchor {
		v.caret, v.anchor = caret, anchor
		v.reveal = true
		v.pending = nil
		v.goalX = -1
	}
	v.leaveSource()
}

// leaveSource displays an element again whose source code was edited, after the caret has
// left it.
func (v *View) leaveSource() {
	kept := v.doc.KeptSource()
	if kept < 0 {
		return
	}
	if b := &v.doc.Blocks[kept]; v.caret < b.Start || v.caret > b.End {
		v.setDoc(richdoc.New(v.doc.Src))
	}
}

func (v *View) setDoc(doc *richdoc.Doc) {
	v.doc, v.revision = doc, v.editor.Revision()
	v.setGroups()
	v.numbers = make([]int, len(doc.Blocks))
	var counts []struct{ indent, number int }
	for i, b := range doc.Blocks {
		if !b.Kind.IsList() {
			counts = nil
			continue
		}
		for len(counts) > 0 && counts[len(counts)-1].indent > b.Indent {
			counts = counts[:len(counts)-1]
		}
		if len(counts) == 0 || counts[len(counts)-1].indent < b.Indent {
			counts = append(counts, struct{ indent, number int }{b.Indent, 0})
		}
		last := &counts[len(counts)-1]
		if b.Kind == richdoc.Bullet {
			last.number = 0
			continue
		}
		last.number++
		if number := parseNumber(b.Marker); number >= 0 {
			last.number = number
		}
		v.numbers[i] = last.number
	}
}

func parseNumber(marker string) int {
	number := 0
	for _, r := range strings.TrimSuffix(marker, ".") {
		if r < '0' || r > '9' {
			return -1
		}
		number = number*10 + int(r-'0')
	}
	return number
}

// apply executes an edit. The text is not changed if it is read-only.
func (v *View) apply(edit richdoc.Edit, ok bool) bool {
	if !ok {
		return false
	}
	if edit.Changes() {
		if !v.editor.ApplyEdit(edit.Start, edit.End, edit.Text, edit.Caret) {
			return false
		}
	}
	if edit.Doc != v.doc {
		v.setDoc(edit.Doc)
	}
	v.pending = nil
	v.goalX = -1
	v.selectRange(edit.Caret, edit.Anchor)
	v.leaveSource()
	return true
}

// selectRange moves the caret to an offset.
func (v *View) selectRange(caret, anchor int) {
	v.editor.SetSelection(caret, anchor)
	v.caret, v.anchor = caret, anchor
	v.reveal = true
}

func (v *View) moveTo(p richdoc.Pos, extend bool) {
	caret := v.doc.Offset(p)
	anchor := caret
	if extend {
		anchor = v.anchor
	}
	v.pending = nil
	v.selectRange(caret, anchor)
}

// typingStyle returns the style of text which is typed at the caret.
func (v *View) typingStyle() typing {
	if v.pending != nil {
		return *v.pending
	}
	offset := v.caret
	if v.caret != v.anchor {
		// The style of the replaced text is kept.
		offset = min(v.caret, v.anchor)
		if p := v.doc.PosAt(offset); v.doc.Blocks[p.Block].Kind.IsText() && p.Index < v.doc.Len(p.Block) {
			it := v.doc.Items(p.Block)[p.Index]
			return typing{it.Style, it.URL}
		}
	}
	style, url := v.doc.StyleAt(offset)
	return typing{style, url}
}

func (v *View) typeText(start, end int, text string) bool {
	style := v.typingStyle()
	return v.apply(v.doc.Type(start, end, text, style.style, style.url))
}

// hasStyle reports whether the selected text, or the next typed text, has a style.
func (v *View) hasStyle(style markup.Style) bool {
	if v.caret != v.anchor {
		return v.doc.HasStyle(v.anchor, v.caret, style)
	}
	return v.typingStyle().style&style != 0
}

// toggleStyle changes the selected text, or the text which is typed next.
func (v *View) toggleStyle(style markup.Style) {
	if v.caret == v.anchor {
		if v.editor.CanEdit() && v.doc.Blocks[v.doc.PosAt(v.caret).Block].Kind.IsText() {
			next := v.typingStyle()
			next.style ^= style
			v.pending = &next
		}
		return
	}
	v.apply(v.doc.SetStyle(v.anchor, v.caret, style, !v.hasStyle(style), ""))
}

// setKind changes the type of the selected blocks, or back to a paragraph if they have it.
func (v *View) setKind(kind richdoc.Kind, level int) {
	from, to := v.doc.PosAt(min(v.caret, v.anchor)), v.doc.PosAt(max(v.caret, v.anchor))
	same := true
	for i := from.Block; i <= to.Block; i++ {
		b := &v.doc.Blocks[i]
		same = same && (b.Kind == kind && (kind != richdoc.Heading || b.Level == level) || !b.Kind.IsText() || b.Element != nil)
	}
	if same {
		kind = richdoc.Paragraph
	}
	v.apply(v.doc.SetKind(v.anchor, v.caret, kind, level))
}

func (v *View) editLink() {
	if !v.editor.CanEdit() {
		return
	}
	caret, anchor, url := v.caret, v.anchor, ""
	if p := v.doc.PosAt(min(caret, anchor)); v.doc.Blocks[p.Block].Kind.IsText() {
		// Without a selection the whole link at the caret is changed.
		items := v.doc.Items(p.Block)
		at := p.Index
		if at == len(items) || items[at].Style&markup.Link == 0 {
			at--
		}
		if at >= 0 && at < len(items) && items[at].Style&markup.Link != 0 {
			url = items[at].URL
			from, to := at, at+1
			for from > 0 && items[from-1].Style&markup.Link != 0 && items[from-1].URL == url {
				from--
			}
			for to < len(items) && items[to].Style&markup.Link != 0 && items[to].URL == url {
				to++
			}
			if caret == anchor {
				anchor, caret = items[from].Start, items[to-1].End
			}
		}
	} else {
		return
	}
	v.host.EditLink(url, func(url string) {
		v.sync()
		url = strings.NewReplacer(`\`, "%5C", `"`, "%22", "\n", "").Replace(strings.TrimSpace(url))
		switch {
		case max(caret, anchor) > len(v.doc.Src):
			return // The file was changed in the meantime.
		case caret != anchor:
			v.apply(v.doc.SetStyle(anchor, caret, markup.Link, url != "", url))
		case url != "":
			style, _ := v.doc.StyleAt(caret)
			v.apply(v.doc.Type(caret, caret, url, style|markup.Link, url))
		}
		v.focus = true
	})
}

// InsertFormula replaces the selection between two offsets with a formula.
func (v *View) InsertFormula(start, end int, source string, display bool) bool {
	v.sync()
	return v.apply(v.doc.InsertFormula(start, end, source, display))
}

func (v *View) undo() {
	if v.editor.Undo() {
		v.collapse()
	}
}

func (v *View) redo() {
	if v.editor.Redo() {
		v.collapse()
	}
}

// collapse removes the selection of the text editor after moving in the history.
func (v *View) collapse() {
	caret, anchor := v.editor.Selection()
	v.sync()
	v.selectRange(max(caret, anchor), max(caret, anchor))
}

var headingScale = []float32{1.7, 1.4, 1.2, 1.08}

func (v *View) newLayout(gtx C, th *theme.Theme, index int, key layoutKey) *blockLayout {
	b := &v.doc.Blocks[index]
	dp := func(v unit.Dp) float32 { return float32(gtx.Dp(v)) }
	l := &blockLayout{kind: b.Kind}
	style := textStyle{face: th.Face, size: key.size, chip: key.size, width: float32(v.width)}
	top, bottom := dp(5), dp(5)

	switch b.Kind {
	case richdoc.Math:
		v.layoutFormula(gtx, th, l, index, key)
		return l
	case richdoc.Source:
		pad := dp(10)
		style.code, style.left = true, pad
		style.width -= 2 * pad
		l.cardTop = dp(6)
		l.cardBottom = v.shaper.layoutText(l, codeItems(key.source), style, l.cardTop+dp(6)) + dp(6)
		l.height = l.cardBottom + dp(6)
		return l
	case richdoc.Heading:
		style.bold = true
		style.size *= headingScale[min(b.Level, len(headingScale))-1]
		top = dp(16)
		if key.afterHeading {
			top = dp(6)
		}
	case richdoc.Bullet, richdoc.Numbered:
		indent := dp(26)
		style.left = indent * float32(min(b.Level, 8))
		style.width -= style.left
		l.markerX = style.left - dp(8)
		top, bottom = dp(2), dp(2)
	}
	l.height = v.shaper.layoutText(l, v.doc.Items(index), style, top) + bottom
	return l
}

// codeItems returns an item for every rune, so that the positions are offsets in the code.
func codeItems(source string) []richdoc.Item {
	runes := []rune(source)
	items := make([]richdoc.Item, len(runes))
	for i, r := range runes {
		items[i] = richdoc.Item{Kind: markup.Text, Text: string(r)}
		if r == '\n' {
			items[i].Kind = markup.LineBreak
		}
	}
	return items
}

func (v *View) layoutFormula(gtx C, th *theme.Theme, l *blockLayout, index int, key layoutKey) {
	b := &v.doc.Blocks[index]
	pad := float32(gtx.Dp(unit.Dp(12)))
	if key.hasImage {
		l.image = v.formulaImage(th, key.source, b, key.size)
		l.size = layout.FPt(l.image.Size())
	} else {
		row, err := mathtree.Parse(b.Equation.Source(v.doc.Src))
		if err != nil || len(row.Nodes) == 0 {
			style := textStyle{code: true, size: key.size, width: float32(v.width) - 2*pad, left: pad}
			l.height = v.shaper.layoutText(l, []richdoc.Item{{Kind: markup.Call, Text: key.source}}, style, pad) + pad
			return
		}
		l.formula = v.shaper.fonts.Layout(v.shaper.Shaper, row, formula.Style{Size: key.size * 1.15, Display: true})
		l.size = layout.FPt(l.formula.Size())
	}
	l.origin = f32.Pt(max((float32(v.width)-l.size.X)/2, 0), pad)
	l.height = l.size.Y + 2*pad
}

// formulaImage returns the output of Typst for a formula which is not completely supported.
func (v *View) formulaImage(th *theme.Theme, source string, b *richdoc.Block, size float32) *paint.ImageOp {
	row, err := mathtree.Parse(b.Equation.Source(v.doc.Src))
	if err != nil || !hasOpaque(row) {
		return nil
	}
	return v.render.image(renderKey{source: b.Equation.Source(v.doc.Src), size: size * 1.15, color: th.Fg})
}

func hasOpaque(row *mathtree.Row) bool {
	for _, n := range row.Nodes {
		if n.Kind == mathtree.Opaque {
			return true
		}
		for _, slot := range n.Slots {
			if slot != nil && hasOpaque(slot) {
				return true
			}
		}
	}
	return false
}

const maxColumn = unit.Dp(760)

// Layout displays the toolbar and the document. The text editor has to be prepared before.
func (v *View) Layout(gtx C, th *theme.Theme) D {
	v.queue.Run()
	v.shaper.Shaper = th.Shaper
	v.sync()
	v.updateReferences()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return v.layoutToolbar(gtx, th) }),
		layout.Rigid(func(gtx C) D { return v.layoutFind(gtx, th) }),
		layout.Flexed(1, func(gtx C) D { return v.layoutDocument(gtx, th) }),
	)
}

func (v *View) layoutDocument(gtx C, th *theme.Theme) D {
	size := gtx.Constraints.Max
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	margin := gtx.Dp(unit.Dp(28))
	width := max(min(size.X-2*margin, gtx.Dp(maxColumn)), 40)
	v.reveal = v.reveal || width != v.width
	v.width, v.size, v.left = width, size, (size.X-width)/2

	v.update(gtx, th)
	v.sync()
	v.updateSuggest()
	v.refreshFind()
	if v.reveal {
		v.reveal = false
		v.scrollToCaret(gtx, th)
	}

	semantic.Editor.Add(gtx.Ops)
	event.Op(gtx.Ops, v)
	key.InputHintOp{Tag: v, Hint: key.HintText}.Add(gtx.Ops)
	v.click.Add(gtx.Ops)
	v.drag.Add(gtx.Ops)
	v.setCursor(gtx, th)

	focused := gtx.Focused(v)
	v.tops, v.painted = make(map[int]int), make(map[int]*groupLayout)
	caret, anchor := v.doc.PosAt(v.caret), v.doc.PosAt(v.anchor)
	list := op.Record(gtx.Ops)
	material.List(th.Theme, &v.list).Layout(gtx, len(v.groups)+1, func(gtx C, i int) D {
		if i == len(v.groups) {
			return D{Size: image.Pt(size.X, size.Y/3)} // Space to scroll the end up.
		}
		l := v.layoutGroup(gtx, th, i)
		top := 0
		if i == 0 {
			top = gtx.Dp(topMargin)
		}
		v.tops[i], v.painted[i] = top, l
		return D{Size: image.Pt(size.X, l.size()+top)}
	})
	scrollbar := list.Stop()
	v.placeGroups(gtx, th)
	for i, top := range v.tops {
		if l := v.painted[i]; l != nil {
			stack := op.Offset(image.Pt(v.left, top)).Push(gtx.Ops)
			v.paintGroup(gtx, th, l, i, caret, anchor, focused, float32(-top), float32(size.Y-top))
			if r := v.resizing; r != nil && r.group == i && len(l.rows) > 0 {
				line := float32(gtx.Dp(unit.Dp(2)))
				fillRect(gtx.Ops, r.x-line/2, l.rows[0], r.x+line/2, l.rows[len(l.rows)-1], 0, th.ContrastBg)
			}
			stack.Pop()
		}
	}
	scrollbar.Add(gtx.Ops)
	v.layoutSuggest(gtx, th)
	v.layoutContextMenu(gtx, th)
	if focused {
		v.reportInput(gtx, th)
	}
	return D{Size: size}
}

const topMargin = unit.Dp(20)

// size returns the height in full pixels.
func (l *groupLayout) size() int { return int(math.Ceil(float64(l.height))) }

// placeGroups calculates the positions of the visible groups after they were laid out.
func (v *View) placeGroups(gtx C, th *theme.Theme) {
	y := -v.list.Position.Offset
	tops := make(map[int]int)
	for i := v.list.Position.First; i < len(v.groups) && i <= v.list.Position.First+v.list.Position.Count; i++ {
		y += v.tops[i]
		tops[i] = y
		y += v.layoutGroup(gtx, th, i).size()
	}
	v.tops = tops
}

// scrollToCaret makes the line with the caret visible.
func (v *View) scrollToCaret(gtx C, th *theme.Theme) {
	at := v.doc.PosAt(v.caret)
	index := v.groupOf[at.Block]
	b := v.layoutBlock(gtx, th, at.Block)
	l, _ := b.caret(at.Index)
	top, bottom := int(b.y+l.y-l.ascent), int(b.y+l.y+l.descent)
	if height := v.size.Y * 3 / 4; bottom-top > height {
		top = bottom - height // a large image
	}
	margin := gtx.Dp(unit.Dp(8))
	pos := &v.list.Position

	y, near := 0, index >= pos.First && index-pos.First < 100
	if near {
		y = -pos.Offset
		for i := pos.First; i < index; i++ {
			y += v.layoutGroup(gtx, th, i).size()
		}
		if pos.First == 0 {
			y += gtx.Dp(topMargin)
		}
	}
	switch {
	case !near || y+top > 2*v.size.Y || y+bottom < 0:
		// Show the text around it too.
		*pos = layout.Position{BeforeEnd: true, First: index, Offset: top - v.size.Y/3}
	case y+top < margin:
		pos.Offset += y + top - margin
	case y+bottom > v.size.Y-margin:
		pos.Offset += y + bottom - v.size.Y + margin
	}
}

// hit returns the block at a point of the view, and the point in it.
func (v *View) hit(gtx C, th *theme.Theme, p f32.Point) (block int, at f32.Point) {
	index := -1
	for i, top := range v.tops {
		if float32(top) <= p.Y && (index < 0 || i > index) {
			index = i
		}
	}
	if index < 0 {
		index = min(v.list.Position.First, len(v.groups)-1)
	}
	p = p.Sub(f32.Pt(float32(v.left), float32(v.tops[index])))
	l := v.layoutGroup(gtx, th, index)
	closest := 0
	for i := range l.blocks {
		if l.blocks[i].area.distance(p) < l.blocks[closest].area.distance(p) {
			closest = i
		}
	}
	return v.groups[index].first + closest, p.Sub(f32.Pt(l.blocks[closest].x, l.blocks[closest].y))
}

// formulaAt returns the offset of the formula at a point.
func (v *View) formulaAt(gtx C, th *theme.Theme, p f32.Point) (offset int, ok bool) {
	block, at := v.hit(gtx, th, p)
	l := v.layoutBlock(gtx, th, block)
	if l.kind == richdoc.Math {
		inside := len(l.lines) > 0 || at.X >= l.origin.X && at.X <= l.origin.X+l.size.X
		return v.doc.Blocks[block].Equation.Start + 1, inside && at.Y >= 0 && at.Y <= l.height
	}
	if piece, ok := l.pieceAt(at); ok && piece.kind == markup.InlineMath && l.kind.IsText() {
		return v.doc.Items(block)[piece.from].Start + 1, true
	}
	return 0, false
}

func (v *View) setCursor(gtx C, th *theme.Theme) {
	cursor := pointer.CursorText
	if len(v.tops) > 0 {
		if _, ok := v.formulaAt(gtx, th, v.hover); ok {
			cursor = pointer.CursorPointer
		}
		if _, ok := v.borderAt(gtx, v.hover); v.resizing != nil || ok && v.editor.CanEdit() {
			cursor = pointer.CursorColResize
		}
	}
	cursor.Add(gtx.Ops)
}
