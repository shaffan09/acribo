package richdoc

import (
	"slices"
	"strconv"
	"strings"

	"looz.ws/typstify/typst/markup"
)

// TableAt returns the table with a block, and the cell of the block. If it is the caption, the
// cell is the first one.
func (d *Doc) TableAt(block int) (e *Element, row, col int, ok bool) {
	e = d.Blocks[block].Element
	if e == nil || e.Table == nil {
		return nil, 0, 0, false
	}
	p := d.Blocks[block].Part
	return e, p.Row, p.Col, true
}

// CellAt returns the block of the cell which covers a place of a table.
func (e *Element) CellAt(row, col int) (int, bool) {
	for i, p := range e.Parts {
		if p.RowSpan > 0 && p.Row <= row && row < p.Row+p.RowSpan && p.Col <= col && col < p.Col+p.ColSpan {
			return e.First + i, true
		}
	}
	return 0, false
}

// TableSource returns the source code of an empty table.
func TableSource(rows, columns int, header bool) string {
	row := strings.TrimSuffix(strings.Repeat("[], ", columns), " ")
	var out strings.Builder
	out.WriteString("#table(\n  columns: " + strconv.Itoa(columns) + ",\n")
	for i := range rows {
		if i == 0 && header {
			out.WriteString("  table.header(" + strings.TrimSuffix(row, ",") + "),\n")
			continue
		}
		out.WriteString("  " + row + "\n")
	}
	out.WriteString(")")
	return out.String()
}

func toCell(row, col int) func(*Doc, *Element) (Pos, bool) {
	return func(_ *Doc, e *Element) (Pos, bool) {
		block, ok := e.CellAt(max(row, 0), max(col, 0))
		return Pos{block, 0}, ok
	}
}

// rowParts returns the cells which start in a row, and the number of missing cells at its
// end. It fails if a cell of the row is also in another one.
func (e *Element) rowParts(row int) (parts []*markup.Part, missing int, ok bool) {
	covered := 0
	for i := range e.Parts {
		p := &e.Parts[i]
		if p.RowSpan == 0 || p.Row > row || p.Row+p.RowSpan <= row {
			continue
		}
		if p.RowSpan > 1 {
			return nil, 0, false
		}
		parts = append(parts, p)
		covered += p.ColSpan
	}
	return parts, e.Table.Columns - covered, len(parts) > 0
}

func (e *Element) section(row int) *markup.Section {
	for i := range e.Table.Sections {
		if s := &e.Table.Sections[i]; s.First <= row && row < s.Last {
			return s
		}
	}
	return nil
}

// separator returns the text between two rows.
func (d *Doc) separator(e *Element) string {
	if strings.Contains(d.Text(e.Table.Open, e.Table.End), "\n") {
		line := e.Table.Start
		for line > 0 && d.Src[line-1] != '\n' {
			line--
		}
		indent := 0
		for isSpaceRune(d.Src[line+indent]) {
			indent++
		}
		return "\n" + strings.Repeat(" ", indent+2)
	}
	return " "
}

func emptyCells(count int) string { return strings.TrimSuffix(strings.Repeat("[], ", count), ", ") }

// InsertRow adds a row above or below another one.
func (d *Doc) InsertRow(block, row int, below bool) (Edit, bool) {
	e, _, col, ok := d.TableAt(block)
	if !ok {
		return Edit{}, false
	}
	return d.insertRows(e, row, below, [][]string{slices.Repeat([]string{"[]"}, e.Table.Columns)}, col)
}

// insertRows adds rows with the source code of their cells.
func (d *Doc) insertRows(e *Element, row int, below bool, rows [][]string, col int) (Edit, bool) {
	// A cell in several rows can't be divided.
	border := row
	if below {
		border++
	}
	for _, p := range e.Parts {
		if p.RowSpan > 1 && p.Row < border && border < p.Row+p.RowSpan {
			return Edit{}, false
		}
	}
	var list []replacement
	added := 0
	separator := d.separator(e)
	lines := make([]string, len(rows))
	for i, cells := range rows {
		lines[i] = strings.Join(cells, ", ")
		added += len(cells)
	}
	text := strings.Join(lines, ","+separator)
	section := e.section(row)
	if below {
		// The end of the last cell before the border.
		last, covered := 0, 0
		for _, p := range e.Parts {
			if p.RowSpan > 0 && p.Row+p.RowSpan <= border {
				last = max(last, p.Arg.End)
			}
			if p.RowSpan > 0 && p.Row <= row && row < p.Row+p.RowSpan {
				covered += p.ColSpan
			}
		}
		if missing := e.Table.Columns - covered; missing > 0 {
			list = append(list, replacement{last, last, ", " + emptyCells(missing)})
			added += missing
		}
		if section != nil && border == section.Last {
			last = section.End // It is not a part of the header.
		}
		list = append(list, replacement{last, last, "," + separator + text})
	} else {
		first := -1
		for _, p := range e.Parts {
			if p.RowSpan > 0 && p.Row >= row && (first < 0 || p.Arg.Start < first) {
				first = p.Arg.Start
			}
		}
		if first < 0 {
			return Edit{}, false
		}
		if section != nil && !section.Header && row == section.First {
			first = section.Start
		}
		list = append(list, replacement{first, first, text + "," + separator})
	}
	return d.changeElement(e, len(e.Parts)+added, func(next *Doc, n *Element) (Pos, bool) {
		if n.Table == nil || n.Table.Rows != e.Table.Rows+len(rows) || n.Table.Columns != e.Table.Columns {
			return Pos{}, false
		}
		return toCell(border, col)(next, n)
	}, list...)
}

// DeleteRow removes a row. The table is removed with its last row.
func (d *Doc) DeleteRow(block, row int) (Edit, bool) {
	e, _, col, ok := d.TableAt(block)
	if !ok {
		return Edit{}, false
	}
	if e.Table.Rows == 1 {
		return d.RemoveElement(block)
	}
	parts, _, ok := e.rowParts(row)
	if !ok {
		return Edit{}, false
	}
	var list []replacement
	if s := e.section(row); s != nil && s.Last-s.First == 1 {
		start, end := d.argWithComma(s.Start, s.End)
		list = append(list, replacement{start, end, ""})
	} else {
		start, end := d.argWithComma(parts[0].Arg.Start, parts[len(parts)-1].Arg.End)
		list = append(list, replacement{start, end, ""})
	}
	return d.changeElement(e, len(e.Parts)-len(parts), func(next *Doc, n *Element) (Pos, bool) {
		if n.Table == nil || n.Table.Rows != e.Table.Rows-1 {
			return Pos{}, false
		}
		return toCell(min(row, n.Table.Rows-1), col)(next, n)
	}, list...)
}

// columnChanges returns the changes of the arguments with a value for every column.
func (d *Doc) columnChanges(e *Element, change func(values []string, isAlign bool) []string) []replacement {
	t := e.Table
	text := func(values []string) string {
		if len(values) == 1 {
			return "(" + values[0] + ",)"
		}
		return "(" + strings.Join(values, ", ") + ")"
	}
	tracks := change(slices.Clone(t.Tracks), false)
	columns := text(tracks)
	if !slices.ContainsFunc(tracks, func(v string) bool { return v != "auto" }) {
		columns = strconv.Itoa(len(tracks))
	}
	var list []replacement
	if slices.Equal(tracks, t.Tracks) {
		// Nothing has to be changed.
	} else if t.ColumnsArg.End > 0 {
		list = append(list, replacement{t.ColumnsArg.ValueStart, t.ColumnsArg.End, columns})
	} else {
		list = append(list, replacement{t.Open, t.Open, "columns: " + columns + ", "})
	}
	if t.AlignArg.End > 0 && len(t.Aligns) > 0 && d.Src[t.AlignArg.ValueStart] == '(' {
		if aligns := change(slices.Clone(t.Aligns), true); !slices.Equal(aligns, t.Aligns) {
			list = append(list, replacement{t.AlignArg.ValueStart, t.AlignArg.End, text(aligns)})
		}
	}
	return list
}

// InsertColumn adds a column before or after another one.
func (d *Doc) InsertColumn(block, col int, after bool) (Edit, bool) {
	e, row, _, ok := d.TableAt(block)
	if !ok {
		return Edit{}, false
	}
	border := col
	if after {
		border++
	}
	list := d.columnChanges(e, func(values []string, isAlign bool) []string {
		value := values[col]
		if !isAlign && value != "auto" && !strings.HasSuffix(value, "fr") {
			value = "auto"
		}
		return slices.Insert(values, border, value)
	})
	added := 0
	for r := range e.Table.Rows {
		at := -1
		covered := 0
		last := -1
		for _, p := range e.Parts {
			if p.RowSpan == 0 || p.Row > r || p.Row+p.RowSpan <= r {
				continue
			}
			if p.Col < border && border < p.Col+p.ColSpan {
				return Edit{}, false // A cell in several columns can't be divided.
			}
			covered += p.ColSpan
			if p.Row != r {
				continue
			}
			last = max(last, p.Arg.End)
			if p.Col >= border && at < 0 {
				at = p.Arg.Start
			}
		}
		missing := e.Table.Columns - covered
		switch {
		case last < 0:
			return Edit{}, false // All cells of the row start above it.
		case at >= 0:
			list = append(list, replacement{at, at, "[], "})
			added++
			if missing > 0 && r < e.Table.Rows-1 {
				return Edit{}, false
			}
		default:
			list = append(list, replacement{last, last, ", " + emptyCells(missing+1)})
			added += missing + 1
		}
	}
	return d.changeElement(e, len(e.Parts)+added, func(next *Doc, n *Element) (Pos, bool) {
		if n.Table == nil || n.Table.Rows != e.Table.Rows || n.Table.Columns != e.Table.Columns+1 {
			return Pos{}, false
		}
		return toCell(row, border)(next, n)
	}, list...)
}

// DeleteColumn removes a column. The table is removed with its last column.
func (d *Doc) DeleteColumn(block, col int) (Edit, bool) {
	e, row, _, ok := d.TableAt(block)
	if !ok {
		return Edit{}, false
	}
	if e.Table.Columns == 1 {
		return d.RemoveElement(block)
	}
	list := d.columnChanges(e, func(values []string, _ bool) []string { return slices.Delete(values, col, col+1) })
	removed := 0
	first := len(list)
	last := -1 // the last removed cell
	for i := 0; i < len(e.Parts); i++ {
		p := &e.Parts[i]
		if p.RowSpan == 0 || p.Col > col || p.Col+p.ColSpan <= col {
			continue
		}
		if p.ColSpan > 1 {
			return Edit{}, false
		}
		if last >= 0 && last == i-1 {
			list[len(list)-1].end = p.Arg.End // Neighbors are removed together.
		} else {
			list = append(list, replacement{p.Arg.Start, p.Arg.End, ""})
		}
		last = i
		removed++
	}
	for i := first; i < len(list); i++ {
		list[i].start, list[i].end = d.argWithComma(list[i].start, list[i].end)
	}
	return d.changeElement(e, len(e.Parts)-removed, func(next *Doc, n *Element) (Pos, bool) {
		if n.Table == nil || n.Table.Columns != e.Table.Columns-1 || n.Table.Rows > e.Table.Rows {
			return Pos{}, false
		}
		return toCell(min(row, n.Table.Rows-1), min(col, n.Table.Columns-1))(next, n)
	}, list...)
}

// HasHeader reports whether the first row of a table is a header.
func (e *Element) HasHeader() bool {
	return e.Table != nil && len(e.Table.Sections) > 0 && e.Table.Sections[0].Header && e.Table.Sections[0].First == 0
}

// ToggleHeader makes the first row a header, or an ordinary row.
func (d *Doc) ToggleHeader(block int) (Edit, bool) {
	e, row, col, ok := d.TableAt(block)
	if !ok {
		return Edit{}, false
	}
	var list []replacement
	added := 0
	if e.HasHeader() {
		s := e.Table.Sections[0]
		var cells []markup.Arg
		for _, p := range e.Parts {
			if p.RowSpan > 0 && p.Row < s.Last {
				cells = append(cells, p.Arg)
			}
		}
		list = append(list, replacement{s.Start, cells[0].Start, ""}, replacement{cells[len(cells)-1].End, s.End, ""})
	} else {
		parts, missing, ok := e.rowParts(0)
		if !ok {
			return Edit{}, false
		}
		start, end := parts[0].Arg.Start, parts[len(parts)-1].Arg.End
		tail := ")"
		if missing > 0 {
			tail = ", " + emptyCells(missing) + ")"
			added = missing
		}
		list = append(list, replacement{start, start, e.Table.Name + ".header("}, replacement{end, end, tail})
	}
	return d.changeElement(e, len(e.Parts)+added, func(next *Doc, n *Element) (Pos, bool) {
		if n.Table == nil || n.Table.Rows != e.Table.Rows || n.HasHeader() == e.HasHeader() {
			return Pos{}, false
		}
		return toCell(row, col)(next, n)
	}, list...)
}

// Align returns the alignment of a column, or an empty string if it is not set.
func (e *Element) Align(col int) string {
	if e.Table == nil || col >= len(e.Table.Aligns) || e.Table.Aligns[col] == "auto" {
		return ""
	}
	return e.Table.Aligns[col]
}

// SetAlign changes the horizontal alignment of a column: left, center, right or auto.
func (d *Doc) SetAlign(block, col int, align string) (Edit, bool) {
	e, _, _, ok := d.TableAt(block)
	if !ok {
		return Edit{}, false
	}
	t := e.Table
	values := slices.Repeat([]string{"auto"}, t.Columns)
	if t.AlignArg.End > 0 {
		if len(t.Aligns) == 0 {
			return Edit{}, false // It is a function.
		}
		values = slices.Clone(t.Aligns)
	}
	// The vertical alignment is kept.
	for _, vertical := range []string{"top", "horizon", "bottom"} {
		if strings.Contains(values[col], vertical) && align != "auto" {
			align += " + " + vertical
		}
	}
	values[col] = align
	text := "(" + strings.Join(values, ", ") + ")"
	if len(values) == 1 {
		text = align
	}
	change := replacement{t.AlignArg.ValueStart, t.AlignArg.End, text}
	if t.AlignArg.End == 0 {
		at := t.ColumnsArg.End
		if at == 0 {
			change = replacement{t.Open, t.Open, "align: " + text + ", "}
		} else {
			change = replacement{at, at, "," + d.separator(e) + "align: " + text}
		}
	}
	return d.changeElement(e, len(e.Parts), func(_ *Doc, n *Element) (Pos, bool) { return Pos{block, 0}, n.Table != nil }, change)
}

// NextCell moves to the next or to the previous cell, and adds a row after the last one.
func (d *Doc) NextCell(block int, delta int) (Edit, bool) {
	e := d.Blocks[block].Element
	if e == nil || e.Table == nil || d.Blocks[block].Part.RowSpan == 0 {
		return Edit{}, false
	}
	for i := block + delta; i >= e.First && i <= e.Last(); i += delta {
		if d.Blocks[i].Part.RowSpan > 0 {
			return d.moveTo(Pos{i, d.Len(i)}, Pos{i, 0}), true
		}
	}
	if delta < 0 {
		return Edit{}, false
	}
	last := e.Table.Rows - 1
	if s := e.section(last); s != nil && !s.Header {
		return Edit{}, false // The footer is always the end.
	}
	edit, ok := d.insertRows(e, last, true, [][]string{slices.Repeat([]string{"[]"}, e.Table.Columns)}, 0)
	return edit, ok
}

// parseCells splits text which was copied from a spreadsheet.
func parseCells(text string) [][]string {
	lines := strings.Split(strings.Trim(text, "\n"), "\n")
	if len(lines) == 0 || !strings.Contains(text, "\t") {
		return nil
	}
	var rows [][]string
	columns := 0
	for _, line := range lines {
		cells := strings.Split(line, "\t")
		columns = max(columns, len(cells))
		rows = append(rows, cells)
	}
	for i := range rows {
		if len(rows[i]) == 1 && columns > 1 && strings.TrimSpace(rows[i][0]) != "" {
			return nil // It is ordinary text with some tabs.
		}
		rows[i] = append(rows[i], make([]string, columns-len(rows[i]))...)
	}
	if columns > 64 {
		return nil
	}
	return rows
}

func cellSource(text string) string { return "[" + escapeText(strings.TrimSpace(text)) + "]" }

// pasteTable inserts cells of a spreadsheet, into the table at the caret or as a new one.
func (d *Doc) pasteTable(from, to Pos, text string) (Edit, bool) {
	rows := parseCells(text)
	b := &d.Blocks[from.Block]
	if rows == nil || strings.HasPrefix(strings.TrimSpace(text), "#") {
		return Edit{}, false
	}
	if b.Element == nil || b.Part.RowSpan == 0 {
		if b.Element != nil {
			return Edit{}, false
		}
		var out strings.Builder
		out.WriteString("#table(\n  columns: " + strconv.Itoa(len(rows[0])) + ",\n")
		for _, row := range rows {
			out.WriteString(" ")
			for _, cell := range row {
				out.WriteString(" " + cellSource(cell) + ",")
			}
			out.WriteString("\n")
		}
		out.WriteString(")")
		return d.InsertBlock(d.Offset(from), d.Offset(to), out.String())
	}

	if d.Blocks[to.Block].Element != b.Element {
		return Edit{}, false
	}
	e, top, left := b.Element, b.Part.Row, b.Part.Col
	if e.Table.Columns < left+len(rows[0]) {
		return Edit{}, false
	}
	doc, first := d, e.First
	last := Pos{from.Block, 0}
	for i, row := range rows {
		current := doc.Blocks[first].Element
		if top+i >= current.Table.Rows {
			edit, ok := doc.insertRows(current, current.Table.Rows-1, true, [][]string{slices.Repeat([]string{"[]"}, e.Table.Columns)}, 0)
			if !ok {
				return Edit{}, false
			}
			doc = edit.Doc
		}
		for j, cell := range row {
			block, ok := doc.Blocks[first].Element.CellAt(top+i, left+j)
			if !ok {
				return Edit{}, false
			}
			edit, ok := doc.clear(Pos{block, 0}, Pos{block, doc.Len(block)}, newItems(strings.TrimSpace(cell), 0, ""))
			if !ok {
				return Edit{}, false
			}
			doc = edit.Doc
			last = Pos{block, doc.Len(block)}
		}
	}
	caret := doc.Offset(last)
	return d.combined(Edit{Caret: caret, Anchor: caret, Doc: doc}), true
}
