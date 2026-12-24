package markup

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ElementKind is the type of an element.
type ElementKind uint8

const (
	// TableElement is a table or a grid, also inside of a figure.
	TableElement ElementKind = iota
	// ImageElement is an image, also inside of a figure.
	ImageElement
	QuoteElement
	// CodeElement is a code block in backticks, also inside of a figure.
	CodeElement
	// DividerElement is a call without content, like a page break.
	DividerElement
	// BibliographyElement is the list of references.
	BibliographyElement
)

// Element is a call with parts which can be edited. Everything between the parts is only
// changed as a whole.
type Element struct {
	Kind ElementKind
	// Start and End are the offsets of the element with its label.
	Start, End int
	// BodyStart and BodyEnd are the offsets of the content of a figure, or of the element
	// itself without the # at its start.
	BodyStart, BodyEnd int
	Figure             bool
	// Caption is the argument of the figure, or zero.
	Caption Arg
	Label   string
	// Parts are sorted by their offsets.
	Parts []Part
	Table *Table
	// Name is the function of a divider, or the language of code.
	Name string
	// NameStart is the offset of the language of code.
	NameStart int
	// Bibliography is set for the list of references.
	Bibliography *Bibliography
}

// PartKind is the type of a part.
type PartKind uint8

const (
	// CellPart is a cell of a table.
	CellPart PartKind = iota
	// CaptionPart is the caption of a figure.
	CaptionPart
	// QuotePart is the text of a quote, and AttributionPart its author.
	QuotePart
	AttributionPart
	// CodePart is the content of a code block.
	CodePart
	// ObjectPart is displayed as a whole, like an image.
	ObjectPart
)

// Part is a part of an element.
type Part struct {
	Kind PartKind
	// Start and End are the offsets of the content.
	Start, End int
	// IsCode is set for a cell with an expression or with content which is not supported.
	IsCode bool
	Spans  []Span
	// Arg is the argument of the table with the cell.
	Arg Arg
	// Args are the arguments of table.cell. BodyStart and BodyEnd are the offsets of the
	// content with its brackets.
	Args               []Arg
	BodyStart, BodyEnd int
	Row, Col           int
	RowSpan            int
	ColSpan            int
	Align              string
	// Path is the file of an image. Width is the argument, which may be empty.
	Path  string
	Width string
}

// Arg is an argument of a call. Start is the offset of its name, if it has one.
type Arg struct {
	Name       string
	Start, End int
	ValueStart int
}

// Section is a header or a footer of a table.
type Section struct {
	Arg
	Header bool
	// First is the first row, and Last the row after the last one.
	First, Last int
}

// Table is the structure of a table.
type Table struct {
	// Name is table or grid.
	Name string
	// Open is the offset after the opening bracket, and End the one after the closing one.
	Start, Open, End int
	Rows, Columns    int
	// Tracks are the widths of the columns.
	Tracks []string
	// Aligns are the alignments of the columns. It is empty if they are not known.
	Aligns   []string
	Sections []Section
	// ColumnsArg and AlignArg are zero if they are missing.
	ColumnsArg, AlignArg Arg
	NoStroke             bool
}

const (
	maxColumns = 64
	maxCells   = 5000
)

func (p *parser) value(a Arg) string { return string(p.src[a.ValueStart:a.End]) }

// skipCode skips space and comments.
func (p *parser) skipCode(pos int) int {
	for pos < len(p.src) {
		if unicode.IsSpace(p.src[pos]) {
			pos++
			continue
		}
		end := 0
		if p.src[pos] == '/' {
			end = p.comment(pos)
		}
		if end <= 0 {
			break
		}
		pos = end
	}
	return pos
}

// args returns the arguments in the brackets at pos, and the end of the brackets. It fails
// if the arguments are not known, like the ones of a spread array.
func (p *parser) args(pos int) (args []Arg, end int, ok bool) {
	if p.char(pos) != '(' {
		return nil, 0, false
	}
	for pos++; ; {
		pos = p.skipCode(pos)
		if p.char(pos) == ')' {
			return args, pos + 1, true
		}
		if pos >= len(p.src) || p.at(pos, "..") {
			return nil, 0, false
		}
		a := Arg{Start: pos, ValueStart: pos}
		if nameEnd := p.word(pos); nameEnd > pos {
			if colon := p.skipCode(nameEnd); p.char(colon) == ':' {
				a.Name = string(p.src[pos:nameEnd])
				pos = p.skipCode(colon + 1)
				a.ValueStart = pos
			}
		}
		for {
			c := p.char(pos)
			if c == ',' || c == ')' {
				break
			}
			if pos >= len(p.src) || c == '/' && p.comment(pos) != 0 || c == ']' || c == '}' || c == ';' {
				return nil, 0, false
			}
			if pos = p.codeToken(pos, nil); pos < 0 {
				return nil, 0, false
			}
		}
		for a.End = pos; a.End > a.ValueStart && unicode.IsSpace(p.src[a.End-1]); {
			a.End--
		}
		if a.End == a.ValueStart {
			return nil, 0, false
		}
		args = append(args, a)
		if p.char(pos) == ',' {
			pos++
		}
	}
}

// content parses the text in square brackets, which have to end at end.
func (p *parser) content(pos, end int) (Part, bool) {
	if p.char(pos) != '[' || end <= pos+1 || p.src[end-1] != ']' {
		return Part{}, false
	}
	start := pos + 1
	for start < end-1 && unicode.IsSpace(p.src[start]) {
		start++
	}
	if start == end-1 {
		return Part{Start: pos + 1, End: pos + 1}, true
	}
	if kind, _ := p.marker(start); kind != Paragraph || p.char(start) == '/' && isSpaceOrEnd(p.char(start+1)) {
		return Part{}, false
	}
	if _, special := p.special(start, start); special {
		return Part{}, false
	}
	b := Block{Kind: Paragraph}
	in := inline{parser: p, block: &b}
	stop, ok := in.parse(start, 0, "", ']')
	if !ok || stop != end-1 {
		return Part{}, false
	}
	if last := len(b.Spans) - 1; last >= 0 && b.Spans[last].Kind == SoftBreak {
		stop = b.Spans[last].Start
		b.Spans = b.Spans[:last]
	}
	return Part{Start: start, End: stop, Spans: b.Spans}, true
}

// element returns the element which starts at pos and ends at end. The label is after it.
func (p *parser) element(start, pos, end, labelEnd int) (Block, bool) {
	if p.nested || start == p.keep {
		return Block{}, false
	}
	p.nested = true
	defer func() { p.nested = false }()

	e := &Element{Start: pos, End: end, BodyStart: pos, BodyEnd: end}
	if labelEnd > 0 {
		e.End = labelEnd
		e.Label = string(p.src[p.skipSpaces(end):labelEnd])
	}
	ok := false
	if p.char(pos) == '`' {
		ok = p.fence(e)
	} else {
		e.BodyStart++
		switch name := string(p.src[pos+1 : p.word(pos+1)]); name {
		case "figure":
			ok = p.figure(e)
		case "quote":
			ok = p.quote(e)
		case "bibliography":
			var b Bibliography
			b, ok = p.bibliography(call{name, pos, pos + 1 + len(name), end})
			ok = ok && b.Paths != nil
			e.Kind, e.Bibliography = BibliographyElement, &b
			e.Parts = []Part{{Kind: ObjectPart, Start: pos, End: end}}
		case "pagebreak", "outline", "line":
			source := string(p.src[pos+1 : end])
			ok = slices.Contains([]string{"pagebreak()", "pagebreak(weak: true)", "outline()", "line(length: 100%)"}, source)
			e.Kind, e.Name = DividerElement, name
			e.Parts = []Part{{Kind: ObjectPart, Start: pos, End: end}}
		default:
			ok = p.body(e)
		}
	}
	if !ok {
		return Block{}, false
	}
	slices.SortFunc(e.Parts, func(a, b Part) int { return a.Start - b.Start })
	contentEnd := p.lineEnd(e.End)
	return Block{Kind: Container, Start: start, End: p.lineStop(contentEnd), ContentStart: start, ContentEnd: contentEnd, Indent: pos - start, Element: e}, true
}

// body parses an image, a table or code.
func (p *parser) body(e *Element) bool {
	if p.char(e.BodyStart) == '`' {
		return p.fence(e)
	}
	switch name := string(p.src[e.BodyStart:p.word(e.BodyStart)]); name {
	case "image":
		part, ok := p.image(e.BodyStart, e.BodyEnd)
		e.Kind = ImageElement
		e.Parts = append(e.Parts, part)
		return ok
	case "table", "grid":
		e.Kind = TableElement
		return p.table(e, name)
	}
	return false
}

func (p *parser) image(start, end int) (Part, bool) {
	const name = "image"
	if !p.at(start, name+"(") {
		return Part{}, false
	}
	args, argsEnd, ok := p.args(start + len(name))
	if !ok || argsEnd != end {
		return Part{}, false
	}
	part := Part{Kind: ObjectPart, Start: start, End: end}
	for _, a := range args {
		switch value := p.value(a); a.Name {
		case "":
			path := strings.Trim(value, `"`)
			if part.Path != "" || path == "" || len(value) != len(path)+2 || strings.ContainsAny(path, "\\\"\n") {
				return Part{}, false
			}
			part.Path = path
		case "width":
			part.Width = value
		}
	}
	return part, part.Path != ""
}

func (p *parser) figure(e *Element) bool {
	args, end, ok := p.args(e.BodyStart + len("figure"))
	if !ok || end != e.BodyEnd {
		return false
	}
	e.Figure = true
	found := false
	for _, a := range args {
		switch a.Name {
		case "":
			if found {
				return false
			}
			found = true
			e.BodyStart, e.BodyEnd = a.Start, a.End
		case "caption":
			part, ok := p.content(a.ValueStart, a.End)
			if !ok {
				return false
			}
			part.Kind = CaptionPart
			e.Caption = a
			e.Parts = append(e.Parts, part)
		}
	}
	return found && p.body(e)
}

// quote parses quotes which are displayed as a block.
func (p *parser) quote(e *Element) bool {
	args, end, ok := p.args(e.BodyStart + len("quote"))
	if !ok {
		return false
	}
	isBlock := false
	for _, a := range args {
		switch a.Name {
		case "block":
			isBlock = p.value(a) == "true"
		case "attribution":
			part, ok := p.content(a.ValueStart, a.End)
			if !ok {
				return false
			}
			part.Kind = AttributionPart
			e.Parts = append(e.Parts, part)
		default:
			return false
		}
	}
	part, ok := p.content(end, e.BodyEnd)
	part.Kind = QuotePart
	e.Kind = QuoteElement
	e.Parts = append(e.Parts, part)
	return ok && isBlock
}

// fence parses code between lines with three or more backticks.
func (p *parser) fence(e *Element) bool {
	start, end := e.BodyStart, e.BodyEnd
	ticks := start
	for p.char(ticks) == '`' {
		ticks++
	}
	count := ticks - start
	first := p.lineEnd(ticks) + 1
	last := end - count - 1
	name := string(p.src[ticks:min(first-1, len(p.src))])
	if count < 3 || last < first || p.src[last] != '\n' || strings.ContainsFunc(name, func(r rune) bool { return !isWord(r) && r != '+' && r != '#' }) {
		return false
	}
	e.Kind, e.Name, e.NameStart = CodeElement, name, ticks
	e.Parts = append(e.Parts, Part{Kind: CodePart, Start: first, End: last, IsCode: true})
	return true
}

// array returns the values of an array like (1fr, auto), or (1fr,) * 3. A single value is an
// array with one value.
func (p *parser) array(a Arg) ([]string, bool) {
	if p.char(a.ValueStart) != '(' {
		return []string{p.value(a)}, true
	}
	args, end, ok := p.args(a.ValueStart)
	if !ok {
		return nil, false
	}
	var values []string
	for _, v := range args {
		if v.Name != "" {
			return nil, false
		}
		values = append(values, p.value(v))
	}
	if rest := strings.TrimSpace(string(p.src[end:a.End])); rest != "" {
		factor, ok := strings.CutPrefix(rest, "*")
		count, err := strconv.Atoi(strings.TrimSpace(factor))
		if !ok || err != nil || count < 1 || count*len(values) > maxColumns {
			return nil, false
		}
		values = slices.Repeat(values, count)
	}
	return values, len(values) > 0
}

// grid assigns the cells to rows and columns.
type grid struct {
	columns  int
	used     map[[2]int]bool
	row, col int
	rows     int
}

// newRow ends the current row if it has cells.
func (g *grid) newRow() {
	for col := range g.columns {
		if g.used[[2]int{g.row, col}] {
			g.row, g.col = g.rows, 0
			return
		}
	}
}

func (g *grid) place(part *Part) bool {
	if part.ColSpan > g.columns || part.RowSpan > maxCells {
		return false
	}
	for ; g.col >= g.columns || g.used[[2]int{g.row, g.col}]; g.col++ {
		if g.col >= g.columns {
			g.row, g.col = g.row+1, -1
		}
	}
	for col := g.col; col < g.col+part.ColSpan; col++ {
		if col >= g.columns || g.used[[2]int{g.row, col}] {
			return false // It is an error in Typst too.
		}
	}
	part.Row, part.Col = g.row, g.col
	for row := range part.RowSpan {
		for col := range part.ColSpan {
			g.used[[2]int{g.row + row, g.col + col}] = true
		}
	}
	g.rows = max(g.rows, g.row+part.RowSpan)
	g.col += part.ColSpan
	return len(g.used) <= maxCells
}

func (p *parser) table(e *Element, name string) bool {
	args, end, ok := p.args(e.BodyStart + len(name))
	if !ok || end != e.BodyEnd {
		return false
	}
	t := &Table{Name: name, Start: e.BodyStart, Open: e.BodyStart + len(name) + 1, End: end, Columns: 1, Tracks: []string{"auto"}}
	e.Table = t
	for _, a := range args {
		switch a.Name {
		case "columns":
			t.ColumnsArg = a
			if count, err := strconv.Atoi(p.value(a)); err == nil {
				if count < 1 || count > maxColumns {
					return false
				}
				t.Tracks = slices.Repeat([]string{"auto"}, count)
			} else if t.Tracks, ok = p.array(a); !ok || len(t.Tracks) > maxColumns || strings.ContainsFunc(t.Tracks[0], unicode.IsSpace) {
				return false
			} else if c := p.char(a.ValueStart); c != '(' && !unicode.IsDigit(c) && t.Tracks[0] != "auto" {
				return false // a variable, which may be an array
			}
			t.Columns = len(t.Tracks)
		case "align":
			t.AlignArg = a
		case "stroke":
			t.NoStroke = p.value(a) == "none"
		}
	}
	if t.AlignArg.End > 0 {
		values, ok := p.array(t.AlignArg)
		for _, v := range values {
			ok = ok && !strings.ContainsFunc(v, func(r rune) bool { return !unicode.IsLetter(r) && r != ' ' && r != '+' })
		}
		if ok {
			for col := range t.Columns {
				t.Aligns = append(t.Aligns, values[col%len(values)])
			}
		}
	}

	g := &grid{columns: t.Columns, used: map[[2]int]bool{}}
	for _, a := range args {
		if a.Name != "" {
			continue
		}
		section := ""
		for _, s := range []string{"header", "footer"} {
			if p.at(a.Start, name+"."+s+"(") {
				section = s
			}
		}
		if section == "" {
			if !p.cell(e, g, a) {
				return false
			}
			continue
		}
		cells, end, ok := p.args(a.Start + len(name) + 1 + len(section))
		if !ok || end != a.End {
			return false
		}
		g.newRow()
		first := g.row
		for _, c := range cells {
			if c.Name == "" && !p.cell(e, g, c) {
				return false
			}
		}
		g.newRow()
		if g.row > first {
			t.Sections = append(t.Sections, Section{Arg: a, Header: section == "header", First: first, Last: g.row})
		}
	}
	t.Rows = g.rows
	return t.Rows > 0
}

// cell parses an argument with a cell.
func (p *parser) cell(e *Element, g *grid, a Arg) bool {
	name := e.Table.Name
	if p.at(a.Start, name+".hline(") || p.at(a.Start, name+".vline(") {
		return true
	}
	part := Part{RowSpan: 1, ColSpan: 1}
	start, end := a.Start, a.End
	if p.at(a.Start, name+".cell") {
		pos := a.Start + len(name+".cell")
		if p.char(pos) == '(' {
			args, argsEnd, ok := p.args(pos)
			if !ok {
				return false
			}
			start = argsEnd
			part.Args = args
			for _, arg := range args {
				value := p.value(arg)
				switch arg.Name {
				case "":
					start, end = arg.Start, arg.End
				case "x", "y":
					return false // It is not placed in the order of the source code.
				case "colspan", "rowspan":
					count, err := strconv.Atoi(value)
					if err != nil || count < 1 {
						return false
					}
					if arg.Name == "colspan" {
						part.ColSpan = count
					} else {
						part.RowSpan = count
					}
				case "align":
					part.Align = value
				}
			}
			if start == argsEnd && argsEnd == a.End {
				return false
			}
		} else {
			start = pos
		}
	} else if p.at(a.Start, "table.") || p.at(a.Start, "grid.") {
		return false
	}
	imageStart, imageEnd := start, end
	if p.char(start) == '[' {
		// An image which is the only content of a cell.
		imageStart, imageEnd = p.skipCode(start+1)+1, end-1
		for unicode.IsSpace(p.char(imageEnd - 1)) {
			imageEnd--
		}
	}
	if image, ok := p.image(imageStart, imageEnd); ok {
		image.RowSpan, image.ColSpan, image.Align, image.Args = part.RowSpan, part.ColSpan, part.Align, part.Args
		part = image
	} else if text, ok := p.content(start, end); ok {
		part.Start, part.End, part.Spans = text.Start, text.End, text.Spans
	} else {
		part.Start, part.End, part.IsCode = start, end, true
	}
	part.Arg, part.BodyStart, part.BodyEnd = a, start, end
	if !g.place(&part) {
		return false
	}
	e.Parts = append(e.Parts, part)
	return true
}
