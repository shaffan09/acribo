// Package markup splits Typst documents into blocks and spans which can be displayed and
// edited visually. All offsets are in runes.
//
// The source code is never changed by parsing it: the blocks cover it without gaps, and
// everything that is not understood is a block or a span with its source.
package markup

import (
	"slices"
	"strings"
	"unicode"
)

// BlockKind is the type of a block.
type BlockKind uint8

const (
	// Paragraph is ordinary text.
	Paragraph BlockKind = iota
	Heading
	// Bullet and Numbered are items of lists.
	Bullet
	Numbered
	// Math is a formula in an own line.
	Math
	// Source is code which is displayed as it is.
	Source
	// Blank is the space between two blocks.
	Blank
	// Container is an element with parts which can be edited, like a table.
	Container
)

// IsText reports whether the block consists of spans.
func (k BlockKind) IsText() bool { return k <= Numbered }

// Block is a part of the document. It contains full lines.
type Block struct {
	Kind       BlockKind
	Start, End int
	// The content is between the marker and the line break at the end.
	ContentStart, ContentEnd int
	// Level is the level of a heading or a nested list, starting with 1.
	Level int
	// Indent is the number of spaces before the marker.
	Indent int
	// Marker is the marker of a list item without the space after it.
	Marker string
	Spans  []Span
	// Equation is the formula of a Math block.
	Equation Equation
	// Label is the label after a formula with its angle brackets.
	Label string
	// Element is the element of a Container block.
	Element *Element
}

// SpanKind is the type of a span.
type SpanKind uint8

const (
	// Text is displayed as it is written.
	Text SpanKind = iota
	// Escape is a character with another source code.
	Escape
	// Marker is the start or end of a style. It is not displayed.
	Marker
	// SoftBreak is a line break in the source, which is displayed as a space.
	SoftBreak
	// LineBreak is an explicit line break.
	LineBreak
	// InlineMath is a formula in the text.
	InlineMath
	// InlineCode is a raw text which can't be edited as text with the style Code.
	InlineCode
	// Reference is a reference to a label.
	Reference
	// Label is the name of the element before it.
	Label
	// Call is an expression with an unknown result.
	Call
	// Comment is a comment like /* text */ in one line. It has no result.
	Comment
)

// Style is a set of styles.
type Style uint16

const (
	Bold Style = 1 << iota
	Italic
	Underline
	Strike
	Link
	// Code is raw text in backticks.
	Code
	Highlight
	Super
	Sub
)

// Span is a part of the content of a block.
type Span struct {
	Kind       SpanKind
	Start, End int
	Style      Style
	// Text is the displayed text, unless it is the source code.
	Text string
	// URL is the destination of a link. It is a label like <name> for a place in the document.
	URL string
	// Open is set for the marker at the start of a style. Inner is the style after it.
	Open  bool
	Inner Style
}

// Document is a parsed file.
type Document struct {
	Src    []rune
	Blocks []Block
}

type parser struct {
	scanner
	blocks []Block
	// indents are the indentations of the current list items.
	indents []int
	// nested is set while the parts of an element are parsed.
	nested bool
	// keep is the start of a block which is not parsed as an element.
	keep int
}

// Parse splits a document into blocks.
func Parse(src []rune) *Document { return ParseKeep(src, -1) }

// ParseKeep is like Parse, but an element which starts in the line at keep is a block with
// source code. This is used while its code is edited.
func ParseKeep(src []rune, keep int) *Document {
	p := &parser{scanner: scanner{src: src}, keep: keep}
	for pos := 0; pos < len(src); {
		b := p.block(pos)
		p.blocks = append(p.blocks, b)
		pos = b.End
	}
	if len(src) == 0 || src[len(src)-1] == '\n' {
		if last := len(p.blocks) - 1; last < 0 || p.blocks[last].Kind != Blank {
			// The place for new text.
			p.blocks = append(p.blocks, Block{Kind: Blank, Start: len(src), End: len(src), ContentStart: len(src), ContentEnd: len(src)})
		}
	}
	return &Document{Src: src, Blocks: p.blocks}
}

func (p *parser) skipSpaces(pos int) int {
	for c := p.char(pos); c == ' ' || c == '\t' || c == '\r'; c = p.char(pos) {
		pos++
	}
	return pos
}

func (p *parser) isBlank(pos int) bool {
	pos = p.skipSpaces(pos)
	return pos >= len(p.src) || p.src[pos] == '\n'
}

// lineStop returns the start of the next line.
func (p *parser) lineStop(pos int) int { return min(p.lineEnd(pos)+1, len(p.src)) }

func isSpaceOrEnd(r rune) bool { return r == 0 || unicode.IsSpace(r) }

// marker returns the kind of the block which starts at pos, after the indentation, and the
// start of its content.
func (p *parser) marker(pos int) (kind BlockKind, content int) {
	switch c := p.char(pos); {
	case c == '=':
		end := pos
		for p.char(end) == '=' {
			end++
		}
		if p.endsMarker(end) {
			return Heading, end
		}
	case c == '-' && p.endsMarker(pos+1):
		return Bullet, pos + 1
	case c == '+' && p.endsMarker(pos+1):
		return Numbered, pos + 1
	case c >= '0' && c <= '9':
		end := pos
		for p.char(end) >= '0' && p.char(end) <= '9' {
			end++
		}
		if p.char(end) == '.' && p.endsMarker(end+1) {
			return Numbered, end + 1
		}
	}
	return Paragraph, pos
}

// endsMarker reports whether a marker can end here. A comment is like a space for Typst.
func (p *parser) endsMarker(pos int) bool {
	return isSpaceOrEnd(p.char(pos)) || p.at(pos, "//") || p.at(pos, "/*")
}

func (p *parser) block(start int) Block {
	if p.isBlank(start) {
		end := start
		for end < len(p.src) && p.isBlank(end) {
			end = p.lineStop(end)
		}
		return Block{Kind: Blank, Start: start, End: end, ContentStart: start, ContentEnd: end}
	}

	pos := p.skipSpaces(start)
	indent := pos - start
	if b, ok := p.special(start, pos); ok {
		return b
	}

	kind, content := p.marker(pos)
	b := Block{Kind: kind, Start: start, Indent: indent}
	switch kind {
	case Heading:
		b.Level = content - pos
	case Bullet, Numbered:
		b.Marker = string(p.src[pos:content])
		for len(p.indents) > 0 && p.indents[len(p.indents)-1] >= indent {
			p.indents = p.indents[:len(p.indents)-1]
		}
		p.indents = append(p.indents, indent)
		b.Level = len(p.indents)
	default:
		if indent == 0 {
			p.indents = nil
		}
	}
	if kind != Paragraph {
		content = p.skipSpaces(content)
	}
	if nested, _ := p.marker(content); b.Marker != "" && (nested != Paragraph || p.char(content) == '/' && isSpaceOrEnd(p.char(content+1))) {
		return p.source(start) // a list in the same line
	}
	b.ContentStart = content

	in := inline{parser: p, block: &b}
	end, ok := in.parse(content, 0, "", 0)
	if !ok {
		return p.source(start)
	}
	b.ContentEnd = end
	b.End = p.lineStop(end)
	return b
}

// special returns blocks which are not text.
func (p *parser) special(start, pos int) (Block, bool) {
	c := p.char(pos)
	isStart := c == '#' || c == '$' || c == '`' || c == '/' || c == '<'
	if !isStart {
		return Block{}, false
	}
	end := 0
	switch {
	case c == '/' && isSpaceOrEnd(p.char(pos+1)):
		return p.term(start), true
	case c == '/':
		if end = p.comment(pos); end == 0 || p.startsText(pos) {
			return Block{}, false
		}
	case p.at(pos, "```"):
		if end = p.raw(pos); end > 0 && p.isBlank(end) {
			if b, ok := p.element(start, pos, end, 0); ok {
				return b, true
			}
		}
	case c == '$':
		return p.equation(start, pos)
	case c == '#':
		name := string(p.src[pos+1 : p.word(pos+1)])
		if next := pos + 1 + len([]rune(name)); functionStyles[name] != 0 && p.char(next) == '[' || name == "link" && (p.at(next, `("`) || p.at(next, "(<")) || name == "cite" && p.char(next) == '(' {
			return Block{}, false // It is styled text, or a citation.
		}
		var statement bool
		if end, statement = p.code(pos, nil); statement {
			if end < 0 || p.isBlank(end) {
				return p.sourceUntil(start, end), true
			}
			return p.source(start), true
		}
		if end > 0 {
			labelEnd := p.label(p.skipSpaces(end))
			if labelEnd > 0 && !p.isBlank(labelEnd) {
				labelEnd = 0
			}
			if labelEnd > 0 || p.isBlank(end) {
				if b, ok := p.element(start, pos, end, labelEnd); ok {
					return b, true
				}
			}
			if labelEnd > 0 {
				end = labelEnd // a figure
			}
		}
	default:
		return Block{}, false
	}
	if end < 0 {
		// It is not closed, so everything belongs to it.
		return p.sourceUntil(start, len(p.src)), true
	}
	if !p.isBlank(end) {
		if c == '#' || p.at(pos, "```") {
			return Block{}, false // It is a part of a paragraph.
		}
		return p.source(start), true
	}
	return p.sourceUntil(start, end), true
}

// inlineComment returns the end of a comment which is closed in the same line, or 0.
func (p *parser) inlineComment(pos int) int {
	if end := p.comment(pos); end > 0 && p.at(pos, "/*") && end <= p.lineEnd(pos) {
		return end
	}
	return 0
}

// startsText reports whether there is ordinary text after the comments at the start of a line.
func (p *parser) startsText(pos int) bool {
	for end := p.inlineComment(pos); end > 0; end = p.inlineComment(pos) {
		pos = p.skipSpaces(end)
	}
	if p.isBlank(pos) || strings.ContainsRune("#$`/<", p.char(pos)) {
		return false
	}
	kind, _ := p.marker(pos)
	return kind == Paragraph
}

func (p *parser) sourceUntil(start, end int) Block {
	if end < 0 {
		end = len(p.src)
	}
	contentEnd := p.lineEnd(end)
	return Block{Kind: Source, Start: start, End: p.lineStop(contentEnd), ContentStart: start, ContentEnd: contentEnd}
}

// source returns a block with the source code until the next empty line, which is not inside
// of an element.
func (p *parser) source(start int) Block {
	for pos := start; ; {
		for pos < len(p.src) && p.src[pos] != '\n' {
			next := pos + 1
			switch p.src[pos] {
			case '\\':
				next = pos + 2
			case '`':
				next = p.raw(pos)
			case '$':
				next = p.math(pos, nil)
			case '#':
				next, _ = p.code(pos, nil)
			case '/':
				if end := p.comment(pos); end != 0 {
					next = end
				}
			}
			if next < 0 {
				next = pos + 1
			}
			pos = next
		}
		pos = min(pos, len(p.src))
		if next := p.lineStop(pos); next >= len(p.src) || p.isBlank(next) {
			return p.sourceUntil(start, pos)
		}
		pos = p.lineStop(pos)
	}
}

// term returns an item of a term list with its indented lines.
func (p *parser) term(start int) Block {
	b := p.source(start)
	for end := p.lineEnd(start); end < b.ContentEnd; end = p.lineEnd(end + 1) {
		if next := p.char(end + 1); next != ' ' && next != '\t' {
			// A line break in brackets does not end it.
			if !(scanner{src: p.src[start:end]}).open() {
				return p.sourceUntil(start, end)
			}
		}
	}
	return b
}

// equation returns a block for a formula which is alone in its lines.
func (p *parser) equation(start, pos int) (Block, bool) {
	end := p.math(pos, nil)
	if end < 0 {
		return p.source(start), true
	}
	eq := newEquation(p.src, pos, end)
	if !eq.Display {
		return Block{}, false
	}
	b := Block{Kind: Math, Start: start, ContentStart: pos, ContentEnd: end, Equation: eq, Indent: pos - start}
	rest := p.skipSpaces(end)
	if labelEnd := p.label(rest); labelEnd > 0 {
		b.Label = string(p.src[rest:labelEnd])
		rest = labelEnd
	}
	if !p.isBlank(rest) {
		return Block{}, false
	}
	b.End = p.lineStop(rest)
	return b, true
}

// label returns the end of a label like <name>, or 0.
func (p *parser) label(pos int) int {
	if p.char(pos) != '<' || !isWord(p.char(pos+1)) {
		return 0
	}
	end := pos + 1
	for isWord(p.char(end)) || p.char(end) == ':' || p.char(end) == '.' {
		end++
	}
	if p.char(end) != '>' {
		return 0
	}
	return end + 1
}

// inline parses the content of a text block.
type inline struct {
	*parser
	block *Block
	depth int
}

var functionStyles = map[string]Style{
	"strong": Bold, "emph": Italic, "underline": Underline, "strike": Strike, "highlight": Highlight, "super": Super, "sub": Sub,
}

func (in *inline) add(s Span) {
	spans := in.block.Spans
	if last := len(spans) - 1; s.Kind == Text && last >= 0 && spans[last].Kind == Text && spans[last].End == s.Start &&
		spans[last].Style == s.Style && spans[last].URL == s.URL {
		spans[last].End = s.End
		return
	}
	in.block.Spans = append(spans, s)
}

const maxNesting = 50

// parse adds spans until the end of the block, or until the closing marker. It returns the
// position of this end, and false if the content is not supported.
func (in *inline) parse(pos int, style Style, url string, closing rune) (int, bool) {
	in.depth++
	defer func() { in.depth-- }()
	if in.depth > maxNesting {
		return 0, false
	}
	span := func(kind SpanKind, start, end int, text string) {
		in.add(Span{Kind: kind, Start: start, End: end, Style: style, Text: text, URL: url})
	}

	brackets := 0
	for {
		c := in.char(pos)
		switch {
		case c == '*' && in.char(pos+1) == '/':
			return 0, false // Typst expects a comment before it.
		case c == '[':
			brackets++
			span(Text, pos, pos+1, "")
			pos++
		case c == ']' && brackets > 0:
			brackets--
			span(Text, pos, pos+1, "")
			pos++
		case pos >= len(in.src):
			return pos, closing == 0
		case c == '\n':
			next, ok := in.continues(pos)
			if !ok {
				if closing == 0 {
					return pos, true
				}
				return 0, false
			}
			span(SoftBreak, pos, next, " ")
			pos = next
		case c == closing && (c == ']' || !in.inWord(pos)):
			return pos, true
		case c == '\\':
			next := in.char(pos + 1)
			switch {
			case isSpaceOrEnd(next):
				end := in.skipSpaces(pos + 1)
				if in.char(end) == '\n' {
					// The line break in the source belongs to it.
					if next, ok := in.continues(end); ok {
						end = next
					}
				}
				span(LineBreak, pos, end, "\n")
				pos = end
			case next == 'u' && in.char(pos+2) == '{':
				end := pos + 3
				code := rune(0)
				for ; end < pos+10 && unicode.Is(unicode.ASCII_Hex_Digit, in.char(end)); end++ {
					code = code<<4 | hexValue(in.char(end))
				}
				if in.char(end) != '}' || code == 0 || code > unicode.MaxRune || code >= 0xD800 && code < 0xE000 {
					return 0, false
				}
				span(Escape, pos, end+1, string(code))
				pos = end + 1
			default:
				span(Escape, pos, pos+2, string(next))
				pos += 2
			}
		case (c == '*' || c == '_') && !in.inWord(pos):
			added := Bold
			if c == '_' {
				added = Italic
			}
			if style&added != 0 {
				return 0, false
			}
			in.add(Span{Kind: Marker, Start: pos, End: pos + 1, Style: style, URL: url, Open: true, Inner: style | added})
			end, ok := in.parse(pos+1, style|added, url, c)
			if !ok {
				return 0, false
			}
			span(Marker, end, end+1, "")
			pos = end + 1
		case c == '`':
			end := in.raw(pos)
			if end < 0 {
				return 0, false
			}
			if content := string(in.src[pos+1 : end-1]); content != "" && !strings.ContainsAny(content, "`\n") {
				in.add(Span{Kind: Marker, Start: pos, End: pos + 1, Style: style, URL: url, Open: true, Inner: style | Code})
				in.add(Span{Kind: Text, Start: pos + 1, End: end - 1, Style: style | Code, URL: url})
				span(Marker, end-1, end, "")
			} else {
				span(InlineCode, pos, end, strings.TrimSpace(strings.Trim(content, "`")))
			}
			pos = end
		case c == '~':
			span(Escape, pos, pos+1, "\u00a0")
			pos++
		case c == '$':
			end := in.math(pos, nil)
			if end < 0 {
				return 0, false
			}
			span(InlineMath, pos, end, "")
			pos = end
		case c == '/' && in.comment(pos) != 0:
			end := in.inlineComment(pos)
			if end == 0 || !in.canHide(pos, end) {
				return 0, false // Text which is typed after it would be a part of it.
			}
			span(Comment, pos, end, "")
			pos = end
		case c == '<' && isWord(in.char(pos+1)):
			end := in.label(pos)
			if end == 0 {
				return 0, false // It is not closed.
			}
			span(Label, pos, end, string(in.src[pos+1:end-1]))
			pos = end
		case c == '@' && isWord(in.char(pos+1)):
			end := in.reference(pos)
			if end < 0 {
				return 0, false
			}
			span(Reference, pos, end, string(in.src[pos:end]))
			pos = end
		case c == '#':
			end, ok := in.call(pos, style, url)
			if !ok {
				return 0, false
			}
			pos = end
		case c == ']':
			return 0, false // It is an error without an opening bracket.
		case c == 'h' && in.isAddress(pos):
			end := in.address(pos)
			in.add(Span{Kind: Text, Start: pos, End: end, Style: style | Link, URL: string(in.src[pos:end])})
			pos = end
		default:
			span(Text, pos, pos+1, "")
			pos++
		}
	}
}

// canHide reports whether the text around a comment has the same meaning without it.
func (in *inline) canHide(pos, end int) bool {
	spans := in.block.Spans
	for len(spans) > 0 {
		last := spans[len(spans)-1]
		if last.Kind == Call && slices.Contains(in.src[last.Start:last.End], '\n') {
			return false // It is a block with a comment after it.
		}
		if last.Kind != Comment && (last.Kind != Text || strings.TrimSpace(string(in.src[last.Start:last.End])) != "") {
			return true
		}
		spans = spans[:len(spans)-1]
	}
	// A heading or a list can start after it.
	next := in.skipSpaces(end)
	kind, _ := in.marker(next)
	return kind == Paragraph && !(in.char(next) == '/' && isSpaceOrEnd(in.char(next+1)))
}

func hexValue(r rune) rune {
	switch {
	case r <= '9':
		return r - '0'
	case r <= 'F':
		return r - 'A' + 10
	default:
		return r - 'a' + 10
	}
}

// inWord reports whether the character at pos is inside of a word, where * and _ are
// ordinary characters. This does not apply to scripts without spaces.
func (in *inline) inWord(pos int) bool { return isInner(in.char(pos-1)) && isInner(in.char(pos+1)) }

func isInner(r rune) bool {
	return (unicode.IsLetter(r) || unicode.IsNumber(r)) && !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// continues returns the start of the text in the next line if it belongs to the block.
func (in *inline) continues(pos int) (int, bool) {
	line := pos + 1
	if in.block.Kind == Heading || in.isBlank(line) {
		return 0, false
	}
	next := in.skipSpaces(line)
	if kind, _ := in.marker(next); kind != Paragraph {
		return 0, false
	}
	if in.block.Kind != Paragraph && next-line <= in.block.Indent {
		return 0, false // It is not indented, so it does not belong to the list item.
	}
	if in.block.Kind == Paragraph && in.block.Indent > 0 && next-line < in.block.Indent {
		return 0, false
	}
	indents := in.indents
	_, special := in.special(line, next)
	in.indents = indents
	return next, !special
}

func (in *inline) reference(pos int) int {
	end := in.referenceName(pos)
	if in.char(end) == '[' {
		return in.group(end, nil)
	}
	return end
}

// isContinued reports whether an expression goes on after its brackets.
func (in *inline) isContinued(pos int) bool {
	c := in.char(pos)
	return c == '(' || c == '[' || c == ';' || c == '.' && (unicode.IsLetter(in.char(pos+1)) || in.char(pos+1) == '_')
}

// call parses an expression. Common functions are displayed as styles.
func (in *inline) call(pos int, style Style, url string) (int, bool) {
	if next := in.char(pos + 1); !unicode.IsLetter(next) && !unicode.IsDigit(next) && !strings.ContainsRune("([{\"$_", next) {
		return 0, false
	}
	nameEnd := in.word(pos + 1)
	name := string(in.src[pos+1 : nameEnd])
	open := nameEnd
	added, outer := functionStyles[name], url
	if name == "link" && in.at(nameEnd, `("`) {
		if end := in.str(nameEnd + 1); end > 0 && in.char(end) == ')' && in.char(end+1) == '[' {
			added, open = Link, end+1
			if url = string(in.src[nameEnd+2 : end-1]); strings.HasPrefix(url, "<") {
				added = 0 // It looks like a label.
			}
		}
	} else if name == "link" && in.char(nameEnd) == '(' {
		if end := in.label(nameEnd + 1); end > 0 && in.char(end) == ')' && in.char(end+1) == '[' {
			added, open = Link, end+1
			url = string(in.src[nameEnd+1 : end])
		}
	}
	if added != 0 && in.char(open) == '[' && style&added == 0 {
		spans := len(in.block.Spans)
		in.add(Span{Kind: Marker, Start: pos, End: open + 1, Style: style, URL: outer, Open: true, Inner: style | added})
		if end, ok := in.parse(open+1, style|added, url, ']'); ok && !in.isContinued(end+1) {
			in.add(Span{Kind: Marker, Start: end, End: end + 1, Style: style, URL: outer})
			return end + 1, true
		}
		in.block.Spans = in.block.Spans[:spans]
	}
	url = outer

	end, statement := in.code(pos, nil)
	if end < 0 || statement {
		return 0, false
	}
	in.add(Span{Kind: Call, Start: pos, End: end, Style: style, URL: url, Text: string(in.src[pos:end])})
	return end, true
}
