package richdoc

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"looz.ws/typstify/typst/markup"
)

// place is the row and the column of a cell.
type place [2]int

func placeOf(p *markup.Part) place { return place{p.Row, p.Col} }

func (p place) before(q place) bool { return p[0] < q[0] || p[0] == q[0] && p[1] < q[1] }

// contents returns the source code of all cells with their size, by their place.
func (d *Doc) contents(e *Element) map[place]string {
	cells := map[place]string{}
	for i := range e.Parts {
		if p := &e.Parts[i]; p.RowSpan > 0 {
			cells[placeOf(p)] = cellKey(p.RowSpan, p.ColSpan, d.Text(p.BodyStart, p.BodyEnd))
		}
	}
	return cells
}

func cellKey(rows, columns int, body string) string {
	return strconv.Itoa(rows) + "x" + strconv.Itoa(columns) + body
}

// arrange changes a table which must have the cells of want afterwards. The caret is placed
// in the cell at a row and a column.
func (d *Doc) arrange(e *Element, want map[place]string, row, col int, list []replacement) (Edit, bool) {
	count := len(want)
	if e.Caption.End > 0 {
		count++
	}
	return d.changeElement(e, count, func(next *Doc, n *Element) (Pos, bool) {
		if n.Table == nil || n.Table.Columns != e.Table.Columns || n.Table.Rows != e.Table.Rows || len(n.Table.Sections) != len(e.Table.Sections) {
			return Pos{}, false
		}
		got := next.contents(n)
		if len(got) != len(want) {
			return Pos{}, false
		}
		for at, cell := range want {
			if got[at] != cell {
				return Pos{}, false
			}
		}
		return toCell(row, col)(next, n)
	}, list...)
}

// MoveRow exchanges a row with the next or with the previous one.
func (d *Doc) MoveRow(block, row, delta int) (Edit, bool) {
	e, _, col, ok := d.TableAt(block)
	if !ok || row+delta < 0 || row+delta >= e.Table.Rows {
		return Edit{}, false
	}
	first, second := min(row, row+delta), max(row, row+delta)
	a, _, ok1 := e.rowParts(first)
	b, missing, ok2 := e.rowParts(second)
	if !ok1 || !ok2 {
		return Edit{}, false
	}
	textOf := func(parts []*markup.Part) string { return d.Text(parts[0].Arg.Start, parts[len(parts)-1].Arg.End) }
	textB := textOf(b)
	want := d.contents(e)
	if missing > 0 {
		// Only the last row can be incomplete.
		textB += ", " + emptyCells(missing)
		for i := range missing {
			want[place{second, e.Table.Columns - missing + i}] = cellKey(1, 1, "[]")
		}
	}
	for c := range e.Table.Columns {
		above, below := place{first, c}, place{second, c}
		cellA, okA := want[above]
		cellB, okB := want[below]
		delete(want, above)
		delete(want, below)
		if okA {
			want[below] = cellA
		}
		if okB {
			want[above] = cellB
		}
	}
	return d.arrange(e, want, row+delta, col, []replacement{
		{a[0].Arg.Start, a[len(a)-1].Arg.End, textB}, {b[0].Arg.Start, b[len(b)-1].Arg.End, textOf(a)},
	})
}

// MoveColumn exchanges a column with the next or with the previous one.
func (d *Doc) MoveColumn(block, col, delta int) (Edit, bool) {
	e, row, _, ok := d.TableAt(block)
	if !ok || col+delta < 0 || col+delta >= e.Table.Columns {
		return Edit{}, false
	}
	left, right := min(col, col+delta), max(col, col+delta)
	list := d.columnChanges(e, func(values []string, _ bool) []string {
		values[left], values[right] = values[right], values[left]
		return values
	})
	want := d.contents(e)
	for r := range e.Table.Rows {
		blockA, ok := e.CellAt(r, left)
		if !ok {
			continue // The row ends before the columns.
		}
		a := d.Blocks[blockA].Part
		blockB, ok := e.CellAt(r, right)
		if blockA == blockB {
			continue
		}
		if a.ColSpan > 1 || ok && d.Blocks[blockB].Part.ColSpan > 1 {
			return Edit{}, false
		}
		at, to := place{r, left}, place{r, right}
		if !ok {
			want[to], want[at] = want[at], cellKey(1, 1, "[]")
			list = append(list, replacement{a.Arg.Start, a.Arg.Start, "[], "})
			continue
		}
		b := d.Blocks[blockB].Part
		cellA, cellB := want[at], want[to]
		if a.Row == r {
			want[to] = cellA
		}
		if b.Row == r {
			want[at] = cellB
		}
		switch {
		case a.Row == r && b.Row == r:
			list = append(list, replacement{a.Arg.Start, a.Arg.End, d.Text(b.Arg.Start, b.Arg.End)}, replacement{b.Arg.Start, b.Arg.End, d.Text(a.Arg.Start, a.Arg.End)})
		case a.Row == r:
			delete(want, at)
		case b.Row == r:
			delete(want, to)
		}
	}
	return d.arrange(e, want, row, col+delta, list)
}

// bounds is a rectangle in a table. The last row and column are not a part of it.
type bounds struct{ top, left, bottom, right int }

// bounds returns the smallest rectangle around two cells which divides no other cell.
func (e *Element) bounds(a, b *markup.Part) bounds {
	r := bounds{min(a.Row, b.Row), min(a.Col, b.Col), max(a.Row+a.RowSpan, b.Row+b.RowSpan), max(a.Col+a.ColSpan, b.Col+b.ColSpan)}
	for changed := true; changed; {
		changed = false
		for _, p := range e.Parts {
			if p.RowSpan == 0 || p.Row >= r.bottom || p.Row+p.RowSpan <= r.top || p.Col >= r.right || p.Col+p.ColSpan <= r.left {
				continue
			}
			next := bounds{min(r.top, p.Row), min(r.left, p.Col), max(r.bottom, p.Row+p.RowSpan), max(r.right, p.Col+p.ColSpan)}
			changed = changed || next != r
			r = next
		}
	}
	return r
}

// cellWith returns the source code of a cell with another size and content. Its other
// arguments are kept.
func (d *Doc) cellWith(e *Element, p *markup.Part, rows, columns int, body string) string {
	var args []string
	for _, a := range p.Args {
		if a.Name != "" && a.Name != "colspan" && a.Name != "rowspan" {
			args = append(args, d.Text(a.Start, a.End))
		}
	}
	if columns > 1 {
		args = append(args, "colspan: "+strconv.Itoa(columns))
	}
	if rows > 1 {
		args = append(args, "rowspan: "+strconv.Itoa(rows))
	}
	switch {
	case len(args) == 0:
		return body
	case strings.HasPrefix(body, "["):
		return e.Table.Name + ".cell(" + strings.Join(args, ", ") + ")" + body
	}
	return e.Table.Name + ".cell(" + strings.Join(append(args, body), ", ") + ")"
}

// asMarkup returns the content of a cell for a place between other text.
func (d *Doc) asMarkup(p *markup.Part) string {
	body := d.Text(p.BodyStart, p.BodyEnd)
	switch {
	case strings.HasPrefix(body, "["):
		return strings.TrimSpace(body[1 : len(body)-1])
	case strings.HasPrefix(body, "$"):
		return body
	case unicode.IsLetter([]rune(body)[0]) && strings.HasSuffix(body, ")"):
		return "#" + body
	}
	return "#(" + body + ")"
}

// CanMerge reports whether several cells are selected between two offsets.
func (d *Doc) CanMerge(start, end int) bool {
	a, b := d.PosAt(start), d.PosAt(end)
	return d.SelectedCells(a, b) && d.Blocks[a.Block].Part.RowSpan > 0 && d.Blocks[b.Block].Part.RowSpan > 0
}

// MergeCells joins the selected cells, with the content of all of them.
func (d *Doc) MergeCells(start, end int) (Edit, bool) {
	if !d.CanMerge(start, end) {
		return Edit{}, false
	}
	a, b := &d.Blocks[d.PosAt(start).Block], &d.Blocks[d.PosAt(end).Block]
	e := a.Element
	r := e.bounds(a.Part, b.Part)
	if e.section(r.top) != e.section(r.bottom-1) {
		return Edit{}, false // A header can't be joined with other rows.
	}
	first, ok := e.CellAt(r.top, r.left)
	if !ok {
		return Edit{}, false
	}

	want := d.contents(e)
	var list []replacement
	var filled []*markup.Part
	last := -1 // the last removed cell
	for i := range e.Parts {
		p := &e.Parts[i]
		if p.RowSpan == 0 || p.Row < r.top || p.Row >= r.bottom || p.Col < r.left || p.Col >= r.right {
			continue
		}
		if d.asMarkup(p) != "" {
			filled = append(filled, p)
		}
		if e.First+i == first {
			continue
		}
		delete(want, placeOf(p))
		if last >= 0 && last == i-1 {
			// Neighbors are removed together.
			list[len(list)-1].start = min(list[len(list)-1].start, p.Arg.Start)
			list[len(list)-1].end = p.Arg.End
		} else {
			list = append(list, replacement{p.Arg.Start, p.Arg.End, ""})
		}
		last = i
	}
	for i := range list {
		list[i].start, list[i].end = d.argWithComma(list[i].start, list[i].end)
	}

	body := "[]"
	switch len(filled) {
	case 0:
	case 1:
		body = d.Text(filled[0].BodyStart, filled[0].BodyEnd)
	default:
		texts := make([]string, len(filled))
		for i, p := range filled {
			texts[i] = d.asMarkup(p)
		}
		body = "[" + strings.Join(texts, ` \ `) + "]"
	}
	p := d.Blocks[first].Part
	rows, columns := r.bottom-r.top, r.right-r.left
	list = append(list, replacement{p.Arg.Start, p.Arg.End, d.cellWith(e, p, rows, columns, body)})
	want[place{r.top, r.left}] = cellKey(rows, columns, body)
	return d.arrange(e, want, r.top, r.left, list)
}

// SplitCell divides a cell which covers several rows or columns.
func (d *Doc) SplitCell(block int) (Edit, bool) {
	e, _, _, ok := d.TableAt(block)
	if !ok {
		return Edit{}, false
	}
	p := d.Blocks[block].Part
	if p.RowSpan*p.ColSpan < 2 {
		return Edit{}, false
	}
	body := d.Text(p.BodyStart, p.BodyEnd)
	want := d.contents(e)
	for r := range p.RowSpan {
		for c := range p.ColSpan {
			want[place{p.Row + r, p.Col + c}] = cellKey(1, 1, "[]")
		}
	}
	want[placeOf(p)] = cellKey(1, 1, body)

	text := d.cellWith(e, p, 1, 1, body)
	if p.ColSpan > 1 {
		text += ", " + emptyCells(p.ColSpan-1)
	}
	list := []replacement{{p.Arg.Start, p.Arg.End, text}}
	for row := p.Row + 1; row < p.Row+p.RowSpan; row++ {
		// The new cells are placed between the ones before and after them.
		at := place{row, p.Col}
		var prev, next *markup.Part
		for i := range e.Parts {
			q := &e.Parts[i]
			if q.RowSpan == 0 {
				continue
			}
			if placeOf(q).before(at) {
				prev = q
			} else if next == nil {
				next = q
			}
		}
		cells := emptyCells(p.ColSpan)
		switch {
		case next != nil && next.Row == row:
			list = append(list, replacement{next.Arg.Start, next.Arg.Start, cells + ", "})
		case prev.Row == row:
			list = append(list, replacement{prev.Arg.End, prev.Arg.End, ", " + cells})
		default:
			list = append(list, replacement{prev.Arg.End, prev.Arg.End, "," + d.separator(e) + cells})
		}
	}
	return d.arrange(e, want, p.Row, p.Col, list)
}

// SetColumnWidth changes the width of a column, for example to auto or 20%.
func (d *Doc) SetColumnWidth(block, col int, width string) (Edit, bool) {
	return d.setTracks(block, func(tracks []string) { tracks[col] = width })
}

// EqualColumns gives all columns of a table the same width.
func (d *Doc) EqualColumns(block int) (Edit, bool) {
	return d.setTracks(block, func(tracks []string) {
		for i := range tracks {
			tracks[i] = "1fr"
		}
	})
}

func (d *Doc) setTracks(block int, change func(tracks []string)) (Edit, bool) {
	e, row, col, ok := d.TableAt(block)
	if !ok {
		return Edit{}, false
	}
	list := d.columnChanges(e, func(values []string, isAlign bool) []string {
		if !isAlign {
			change(values)
		}
		return values
	})
	return d.arrange(e, d.contents(e), row, col, list)
}

// unit returns the blocks which are moved together with a block: an element, or an item of a
// list with all nested ones.
func (d *Doc) unit(block int) (first, last int) {
	b := &d.Blocks[block]
	if b.Element != nil {
		return b.Element.First, b.Element.Last()
	}
	last = block
	for b.Kind.IsList() && last+1 < len(d.Blocks) && d.Blocks[last+1].Kind.IsList() && d.Blocks[last+1].Indent > b.Indent {
		last++
	}
	return block, last
}

// selectedUnits returns the complete blocks of a selection.
func (d *Doc) selectedUnits(start, end int) (first, last int) {
	a, b := d.PosAt(min(start, end)).Block, d.PosAt(max(start, end)).Block
	first, last = d.unit(a)
	for last < b {
		_, last = d.unit(last + 1)
	}
	return first, last
}

// MoveBlocks moves the selected blocks before the previous one, or after the next one.
func (d *Doc) MoveBlocks(start, end int, down bool) (Edit, bool) {
	first, last := d.selectedUnits(start, end)
	if d.Blocks[first].Kind == Empty || d.Blocks[last].Kind == Empty {
		return Edit{}, false
	}
	// The space between the blocks is kept, with the empty paragraphs in it.
	from, to := first, last
	if down {
		for from = last + 1; from < len(d.Blocks) && d.Blocks[from].Kind == Empty; from++ {
		}
		if from == len(d.Blocks) {
			return Edit{}, false
		}
		from, to = d.unit(from)
	} else {
		for to = first - 1; to >= 0 && d.Blocks[to].Kind == Empty; to-- {
		}
		if to < 0 {
			return Edit{}, false
		}
		from = to
		if e := d.Blocks[to].Element; e != nil {
			from = e.First
		}
		for d.Blocks[first].Kind.IsList() && d.Blocks[from].Kind.IsList() && d.Blocks[from].Indent > d.Blocks[first].Indent && from > 0 {
			from--
		}
	}
	if a, b := &d.Blocks[from], &d.Blocks[first]; a.Kind.IsList() && b.Kind.IsList() && a.Indent != b.Indent {
		return Edit{}, false // It would become a part of another item.
	}

	upper, lower := [2]int{from, to}, [2]int{first, last}
	if down {
		upper, lower = lower, upper
	}
	c := change{first: upper[0], last: lower[1], whole: true}
	add := func(first, last int) int {
		index := len(c.parts)
		for i := first; i <= last; i++ {
			p := d.part(i)
			c.parts = append(c.parts, p)
		}
		return index
	}
	lowerAt := add(lower[0], lower[1])
	add(upper[1]+1, lower[0]-1)
	upperAt := add(upper[0], upper[1])

	text := func(blocks [2]int) string { return d.Text(d.outerStart(blocks[0]), d.outerEnd(blocks[1])) }
	between := d.Text(d.outerEnd(upper[1]), d.outerStart(lower[0]))
	a, b := &c.parts[upperAt], &c.parts[lowerAt]
	numbers := a.kind == Numbered && b.kind == Numbered && a.marker != b.marker && upper[1]+1 == lower[0]
	if numbers {
		// The numbers stay in their order.
		if len(a.marker) != len(b.marker) && (upper[0] != upper[1] || lower[0] != lower[1]) {
			return Edit{}, false
		}
		a.marker, b.marker = b.marker, a.marker
		a.keep, b.keep = false, false
		upperText, lowerText := []rune(text(upper)), []rune(text(lower))
		skip := func(p *part) int { return p.indent + len(p.marker) }
		c.raw = []string{b.prefix()[:skip(b)] + string(lowerText[skip(a):]) + between + a.prefix()[:skip(a)] + string(upperText[skip(b):])}
	} else {
		before, after := d.padding(c)
		c.raw = []string{before + text(lower) + between + text(upper) + after}
	}

	moved := lowerAt
	if down {
		moved = upperAt
	}
	position := func(offset int) Pos {
		p := d.PosAt(offset)
		return Pos{moved + max(p.Block-first, 0), p.Index}
	}
	c.anchor, c.caret = position(start), position(end)
	return d.apply(c)
}

// Duplicate inserts a copy of the selected blocks after them, or of the row of a table.
func (d *Doc) Duplicate(start, end int) (Edit, bool) {
	at := d.PosAt(end)
	if e, row, col, ok := d.TableAt(at.Block); ok && d.Blocks[at.Block].Part.RowSpan > 0 && d.Blocks[d.PosAt(start).Block].Element == e {
		parts, missing, ok := e.rowParts(row)
		if !ok {
			return Edit{}, false
		}
		var cells []string
		for _, p := range parts {
			cells = append(cells, d.Text(p.Arg.Start, p.Arg.End))
		}
		cells = append(cells, slices.Repeat([]string{"[]"}, missing)...)
		return d.insertRows(e, row, true, [][]string{cells}, col)
	}

	first, last := d.selectedUnits(start, end)
	if d.Blocks[first].Kind == Empty || d.Blocks[last].Kind == Empty {
		return Edit{}, false
	}
	source := d.Text(d.outerStart(first), d.outerEnd(last))
	// A label must be unique.
	duplicate := New([]rune(endLabel.ReplaceAllString(source, "")))
	if duplicate.Blocks[0].Kind != d.Blocks[first].Kind {
		return Edit{}, false
	}
	c := change{first: first, last: last, whole: true}
	for i := first; i <= last; i++ {
		c.parts = append(c.parts, d.part(i))
	}
	size := len(c.parts)
	for i := range duplicate.Blocks {
		p := duplicate.part(i)
		p.old, p.keep = -1, false
		c.parts = append(c.parts, p)
	}
	c.raw = []string{source + strings.Repeat("\n", needed(d.Blocks[last].Kind, d.Blocks[first].Kind)) + string(duplicate.Src)}
	c.caret = Pos{size + at.Block - first, at.Index}
	if at.Block > last {
		c.caret = Pos{size, 0}
	}
	if b := &c.parts[c.caret.Block]; b.kind.IsText() {
		c.caret.Index = min(c.caret.Index, len(b.items))
	}
	c.anchor = c.caret
	return d.apply(c)
}
