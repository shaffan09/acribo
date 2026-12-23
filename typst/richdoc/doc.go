// Package richdoc edits Typst documents as they are displayed, without their markup.
//
// A document is a list of blocks with visible items, mostly characters. Every change of them
// is translated to a small change of the source code. The new source code is parsed again,
// and only used if it has exactly the intended blocks and items. All offsets are in runes.
package richdoc

import (
	"slices"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/segmenter"

	"looz.ws/typstify/typst/markup"
)

// Kind is the type of a block.
type Kind uint8

const (
	Paragraph Kind = iota
	Heading
	Bullet
	Numbered
	Math
	Source
	// Empty is a paragraph without content. It is only a place in the space between blocks.
	Empty
)

// IsText reports whether the block has items. The other blocks have source code.
func (k Kind) IsText() bool { return k <= Numbered || k == Empty }

// IsList reports whether the block is an item of a list.
func (k Kind) IsList() bool { return k == Bullet || k == Numbered }

// Block is a part of the document which is displayed.
type Block struct {
	Kind Kind
	// Start is the offset of the first line, and End the offset after the content.
	Start, End   int
	ContentStart int
	// Level is the level of a heading, or of a nested list, starting with 1.
	Level int
	// Indent is the number of spaces before the marker of a list.
	Indent int
	Marker string
	// Equation is the formula of a Math block.
	Equation markup.Equation

	spans []markup.Span
	items []Item
}

// Item is a visible element of a text block.
type Item struct {
	Kind markup.SpanKind
	// Start and End are the offsets of its source code.
	Start, End int
	// Text is the displayed text, or the source code of elements which are not text.
	Text  string
	Style markup.Style
	URL   string
	// source is the source code, unless it has to be created.
	source string
	// auto is set for web addresses which are links without markup.
	auto bool
}

// IsText reports whether the item is a character.
func (it Item) IsText() bool { return it.Kind == markup.Text || it.Kind == markup.Escape }

// Pos is a position between two items of a text block. In a block with source code, Index is
// the offset in the code. A formula has the positions 0 and 1.
type Pos struct{ Block, Index int }

func (p Pos) before(q Pos) bool { return p.Block < q.Block || p.Block == q.Block && p.Index < q.Index }

// Doc is a parsed document.
type Doc struct {
	Src    []rune
	Blocks []Block
}

// New parses the source code.
func New(src []rune) *Doc {
	d := &Doc{Src: src}
	doc := markup.Parse(src)
	for i, b := range doc.Blocks {
		if b.Kind == markup.Blank {
			d.addEmpty(b, i == 0, i == len(doc.Blocks)-1)
			continue
		}
		block := Block{
			Start: b.Start, End: b.ContentEnd, ContentStart: b.ContentStart,
			Level: b.Level, Indent: b.Indent, Marker: b.Marker, spans: b.Spans,
		}
		switch b.Kind {
		case markup.Paragraph:
			block.Kind = Paragraph
		case markup.Heading:
			block.Kind = Heading
		case markup.Bullet:
			block.Kind = Bullet
		case markup.Numbered:
			block.Kind = Numbered
		case markup.Math:
			block.Kind = Math
			block.Equation = b.Equation
			block.End = b.ContentEnd + labelLength(src, b)
		default:
			block.Kind = Source
		}
		d.Blocks = append(d.Blocks, block)
	}
	last := len(d.Blocks) - 1
	if last < 0 || !d.Blocks[last].Kind.IsText() && d.Blocks[last].End < len(src) {
		// This is a place to write after the last block.
		d.Blocks = append(d.Blocks, Block{Kind: Empty, Start: len(src), End: len(src), ContentStart: len(src)})
	}
	return d
}

func labelLength(src []rune, b markup.Block) int {
	if b.Label == "" {
		return 0
	}
	end := b.ContentEnd
	for unicode.IsSpace(src[end]) {
		end++
	}
	return end - b.ContentEnd + len([]rune(b.Label))
}

// addEmpty adds the empty paragraphs between two blocks. There is one empty line between
// blocks, so another paragraph needs three of them.
func (d *Doc) addEmpty(b markup.Block, first, last bool) {
	var lines []int
	start := b.Start
	for i := b.Start; i < b.End; i++ {
		if d.Src[i] == '\n' {
			lines = append(lines, start)
			start = i + 1
		}
	}
	if last {
		lines = append(lines, start)
	}
	index := 1
	if first {
		index = 0
	}
	for ; index < len(lines); index += 2 {
		if last || index+1 < len(lines) {
			at := lines[index]
			d.Blocks = append(d.Blocks, Block{Kind: Empty, Start: at, End: at, ContentStart: at})
		}
	}
}

// Text returns the source code between two offsets.
func (d *Doc) Text(start, end int) string { return string(d.Src[start:end]) }

// Source returns the source code of a block.
func (d *Doc) Source(block int) string {
	b := &d.Blocks[block]
	return d.Text(b.Start, b.End)
}

// Items returns the visible elements of a text block.
func (d *Doc) Items(block int) []Item {
	b := &d.Blocks[block]
	if b.items != nil || len(b.spans) == 0 {
		return b.items
	}
	items := make([]Item, 0, b.End-b.ContentStart)
	for _, s := range b.spans {
		it := Item{Kind: s.Kind, Start: s.Start, End: s.End, Style: s.Style, URL: s.URL, Text: s.Text}
		switch s.Kind {
		case markup.Marker:
			continue
		case markup.Text:
			if text := d.Text(s.Start, s.End); s.Style&markup.Link != 0 && s.URL == text {
				it.auto = true
				it.Style &^= markup.Link
			}
			for start := s.Start; start < s.End; {
				it.Start, it.End = start, start+cluster(d.Src[start:s.End])
				it.Text = d.Text(it.Start, it.End)
				it.source = it.Text
				items = append(items, it)
				start = it.End
			}
			continue
		}
		it.source = d.Text(s.Start, s.End)
		if !it.IsText() && s.Kind != markup.SoftBreak && s.Kind != markup.LineBreak {
			it.Text = it.source
		}
		items = append(items, it)
	}
	b.items = items
	return items
}

// cluster returns the length of the first character with all its accents.
func cluster(src []rune) int {
	if len(src) < 2 || src[1] < 0x300 {
		return 1
	}
	var seg segmenter.Segmenter
	seg.Init(src[:min(len(src), 32)])
	if iter := seg.GraphemeIterator(); iter.Next() {
		return len(iter.Grapheme().Text)
	}
	return 1
}

// Len returns the last index of a block.
func (d *Doc) Len(block int) int {
	switch b := &d.Blocks[block]; {
	case b.Kind == Math:
		return 1
	case b.Kind == Source:
		return b.End - b.Start
	default:
		return len(d.Items(block))
	}
}

// End returns the last position.
func (d *Doc) End() Pos { return Pos{len(d.Blocks) - 1, d.Len(len(d.Blocks) - 1)} }

// PosAt returns the position for an offset in the source code.
func (d *Doc) PosAt(offset int) Pos {
	i, _ := slices.BinarySearchFunc(d.Blocks, offset, func(b Block, offset int) int {
		if b.End < offset {
			return -1
		}
		return 1
	})
	if i == len(d.Blocks) {
		return d.End()
	}
	b := &d.Blocks[i]
	switch {
	case offset < b.Start:
		// It is in the space between two blocks.
		if i > 0 && offset-d.Blocks[i-1].End <= 1 {
			return Pos{i - 1, d.Len(i - 1)}
		}
		return Pos{i, 0}
	case b.Kind == Source:
		return Pos{i, offset - b.Start}
	case b.Kind == Math:
		if offset >= b.Equation.End {
			return Pos{i, 1}
		}
		return Pos{i, 0}
	}
	index := 0
	for _, it := range d.Items(i) {
		if it.End > offset {
			break
		}
		index++
	}
	return Pos{i, index}
}

// gap returns the offsets of the hidden source code at a position.
func (d *Doc) gap(p Pos) (start, end int) {
	b, items := &d.Blocks[p.Block], d.Items(p.Block)
	start, end = b.ContentStart, b.End
	if p.Index > 0 {
		start = items[p.Index-1].End
	}
	if p.Index < len(items) {
		end = items[p.Index].Start
	}
	return start, end
}

// StyleAt returns the style of text which is inserted at an offset, and the URL of a link.
func (d *Doc) StyleAt(offset int) (markup.Style, string) {
	b := &d.Blocks[d.PosAt(offset).Block]
	style, url := markup.Style(0), ""
	for i, s := range b.spans {
		if s.Start >= offset {
			break
		}
		style, url = s.Style, s.URL
		if s.Open {
			style = s.Inner
			if i+1 < len(b.spans) {
				url = b.spans[i+1].URL
			}
		}
		if s.Kind == markup.Text && s.URL == d.Text(s.Start, s.End) {
			style, url = style&^markup.Link, ""
		}
	}
	if style&markup.Link == 0 {
		url = ""
	}
	return style, url
}

// Offset returns the offset for a position. Text which is inserted there has the style of the
// character before it, but does not become a part of a link or of code.
func (d *Doc) Offset(p Pos) int {
	b := &d.Blocks[p.Block]
	switch b.Kind {
	case Source:
		return b.Start + p.Index
	case Math:
		if p.Index > 0 {
			return b.Equation.End
		}
		return b.Equation.Start
	}
	items := d.Items(p.Block)
	if len(items) == 0 {
		return b.ContentStart
	}
	const exits = markup.Link | markup.Code
	var before, after markup.Style
	if p.Index > 0 {
		before = items[p.Index-1].Style
	}
	if p.Index < len(items) {
		after = items[p.Index].Style
	}
	style := before
	if p.Index == 0 {
		style = after
	}
	style &^= exits &^ (before & after)
	return d.styledOffset(p, style)
}

// styledOffset returns the offset at a position where inserted text has the style, or the
// closest one.
func (d *Doc) styledOffset(p Pos, style markup.Style) int {
	start, end := d.gap(p)
	best, missing := start, 100
	b := &d.Blocks[p.Block]
	check := func(offset int) {
		s, _ := d.StyleAt(offset)
		diff := 0
		for bits := s ^ style; bits != 0; bits &= bits - 1 {
			diff++
		}
		if diff < missing {
			best, missing = offset, diff
		}
	}
	check(start)
	for _, s := range b.spans {
		if s.Kind == markup.Marker && s.Start >= start && s.End <= end {
			check(s.End)
		}
	}
	return best
}

// Next returns the position after p.
func (d *Doc) Next(p Pos) Pos {
	if p.Index < d.Len(p.Block) {
		return Pos{p.Block, p.Index + 1}
	}
	if p.Block+1 < len(d.Blocks) {
		return Pos{p.Block + 1, 0}
	}
	return p
}

// Prev returns the position before p.
func (d *Doc) Prev(p Pos) Pos {
	if p.Index > 0 {
		return Pos{p.Block, p.Index - 1}
	}
	if p.Block > 0 {
		return Pos{p.Block - 1, d.Len(p.Block - 1)}
	}
	return p
}

// charAt returns the class of the character after a position: 0 for space, 1 for a word, and
// 2 for others.
func (d *Doc) charAt(p Pos) int {
	var text string
	switch b := &d.Blocks[p.Block]; {
	case b.Kind == Math:
		return 2
	case b.Kind == Source:
		text = string(d.Src[b.Start+p.Index])
	default:
		it := d.Items(p.Block)[p.Index]
		if !it.IsText() && it.Kind != markup.SoftBreak && it.Kind != markup.LineBreak {
			return 2
		}
		text = it.Text
	}
	r := []rune(text)[0]
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_':
		return 1
	}
	return 2
}

// NextWord returns the end of the word after p.
func (d *Doc) NextWord(p Pos) Pos {
	size := d.Len(p.Block)
	if p.Index == size {
		return d.Next(p)
	}
	for p.Index < size && d.charAt(p) == 0 {
		p.Index++
	}
	if p.Index < size {
		for class := d.charAt(p); p.Index < size && d.charAt(p) == class; p.Index++ {
		}
	}
	return p
}

// PrevWord returns the start of the word before p.
func (d *Doc) PrevWord(p Pos) Pos {
	if p.Index == 0 {
		return d.Prev(p)
	}
	before := func() int { return d.charAt(Pos{p.Block, p.Index - 1}) }
	for p.Index > 0 && before() == 0 {
		p.Index--
	}
	if p.Index > 0 {
		for class := before(); p.Index > 0 && before() == class; p.Index-- {
		}
	}
	return p
}

// WordAt returns the word which contains p.
func (d *Doc) WordAt(p Pos) (start, end Pos) {
	size := d.Len(p.Block)
	if size == 0 {
		return p, p
	}
	at := Pos{p.Block, min(p.Index, size-1)}
	class := d.charAt(at)
	start, end = at, at
	for start.Index > 0 && d.charAt(Pos{p.Block, start.Index - 1}) == class {
		start.Index--
	}
	for end.Index < size && d.charAt(end) == class {
		end.Index++
	}
	return start, end
}

// Selection returns the source code of a selection. The styles of the selected text are kept.
func (d *Doc) Selection(from, to Pos) string {
	if to.before(from) {
		from, to = to, from
	}
	var out strings.Builder
	for i := from.Block; i <= to.Block; i++ {
		start, end := 0, d.Len(i)
		if i == from.Block {
			start = from.Index
		}
		if i == to.Block {
			end = to.Index
		}
		if i > from.Block {
			out.WriteString(d.Text(d.Blocks[i-1].End, d.Blocks[i].Start))
		}
		b := &d.Blocks[i]
		switch {
		case start == 0 && end == d.Len(i) && from.Block != to.Block:
			out.WriteString(d.Source(i))
		case b.Kind == Source:
			out.WriteString(d.Text(b.Start+start, b.Start+end))
		case b.Kind == Math:
			if start < end {
				out.WriteString(d.Text(b.Equation.Start, b.Equation.End))
			}
		case b.Kind != Empty:
			w := writer{}
			w.items(d.Items(i)[start:end])
			out.WriteString(w.String())
		}
	}
	return out.String()
}
