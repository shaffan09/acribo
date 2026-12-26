package richdoc

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"acribo/typst/markup"
)

var (
	labelPattern = regexp.MustCompile(`^<[\p{L}\p{N}_][\p{L}\p{N}_:.-]*>$`)
	endLabel     = regexp.MustCompile(`\s*<[\p{L}\p{N}_][\p{L}\p{N}_:.-]*>$`)
	anyLabel     = regexp.MustCompile(`<([\p{L}\p{N}_][\p{L}\p{N}_:.-]*)>`)

	headingNumbers = regexp.MustCompile(`\bset heading\([^)]*numbering:\s*(\w+|")`)
	formulaNumbers = regexp.MustCompile(`\bset math\.equation\([^)]*numbering:\s*(\w+|")`)
)

// Target is a block which can be referenced.
type Target struct {
	Block int
	// Kind is Heading, Math, or the one of the first part of a figure.
	Kind  Kind
	Title string
	// Label is empty if it has none yet.
	Label string
	// IsLink is set if there is no number for a reference, so that a link is used.
	IsLink bool
}

// Targets returns the blocks which can be referenced: headings, figures, and formulas with a
// number or a label.
func (d *Doc) Targets() []Target {
	src := string(d.Src)
	isNumbered := func(pattern *regexp.Regexp) bool {
		match := pattern.FindStringSubmatch(src)
		return match != nil && match[1] != "none"
	}
	headings, formulas := isNumbered(headingNumbers), isNumbered(formulaNumbers)
	var targets []Target
	for i := range d.Blocks {
		b := &d.Blocks[i]
		t := Target{Block: i, Kind: b.Kind, Label: d.Label(i)}
		switch {
		case b.Kind == Heading:
			t.Title = d.plainText(i)
			t.IsLink = !headings && (t.Label == "" || !d.isReferenced(t.Label))
			if t.Title == "" {
				continue
			}
		case b.Kind == Math:
			if !formulas && t.Label == "" {
				continue
			}
			t.Title = strings.Join(strings.Fields(strings.Trim(b.Equation.Source(d.Src), "$ \n")), " ")
		case b.Element != nil && b.Element.First == i && b.Element.Figure:
			if caption := b.Element.captionBlock(); caption >= 0 {
				t.Title = d.plainText(caption)
			}
		default:
			continue
		}
		targets = append(targets, t)
	}
	return targets
}

func (e *Element) captionBlock() int {
	for i, p := range e.Parts {
		if p.Kind == markup.CaptionPart {
			return e.First + i
		}
	}
	return -1
}

func (d *Doc) isReferenced(label string) bool {
	for i := range d.Blocks {
		for _, s := range d.Blocks[i].spans {
			if s.Kind == markup.Reference && referenceLabel(s.Text) == label {
				return true
			}
		}
	}
	return false
}

// referenceLabel returns the label of a reference like @name[supplement].
func referenceLabel(source string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(source, "@"), "[")
	return name
}

// plainText returns the text of a block without its label.
func (d *Doc) plainText(block int) string {
	var out strings.Builder
	for _, it := range d.Items(block) {
		if it.Kind != markup.Label && it.Kind != markup.Comment {
			out.WriteString(it.Text)
		}
	}
	return strings.TrimSpace(strings.ReplaceAll(out.String(), "\n", " "))
}

// labelRange returns the offsets of the label of a block. They are equal if it has none.
func (d *Doc) labelRange(block int) (start, end int, ok bool) {
	b := &d.Blocks[block]
	at := b.End
	switch {
	case b.Kind == Heading:
		if items := d.Items(block); len(items) > 0 && items[len(items)-1].Kind == markup.Label {
			return items[len(items)-1].Start, items[len(items)-1].End, true
		}
	case b.Kind == Math:
		at = b.Equation.End
	case b.Element != nil && b.Element.Figure:
		at = b.Element.End - len([]rune(b.Element.Label))
		return at, b.Element.End, true
	default:
		return 0, 0, false
	}
	if rest := strings.TrimLeft(d.Text(at, b.End), " \t\n"); rest != "" {
		return b.End - len([]rune(rest)), b.End, true
	}
	return b.End, b.End, true
}

// CanLabel reports whether a block can have a label.
func (d *Doc) CanLabel(block int) bool {
	_, _, ok := d.labelRange(block)
	return ok && (d.Blocks[block].Kind != Heading || d.Len(block) > 0)
}

// Label returns the name of the label of a block.
func (d *Doc) Label(block int) string {
	start, end, ok := d.labelRange(block)
	if !ok || start == end {
		return ""
	}
	return strings.Trim(d.Text(start, end), "<>")
}

// SetLabel changes the label of a heading, a formula or a figure. It is removed if the name
// is empty. References to the old name are changed too.
func (d *Doc) SetLabel(block int, name string) (Edit, bool) {
	start, end, ok := d.labelRange(block)
	old := d.Label(block)
	if !ok || name == old || name != "" && (!labelPattern.MatchString("<"+name+">") || d.hasLabel(name)) {
		return Edit{}, false
	}
	var list []replacement
	switch {
	case name == "":
		for start > 0 && isSpaceRune(d.Src[start-1]) {
			start--
		}
		list = append(list, replacement{start, end, ""})
	case start == end:
		list = append(list, replacement{end, end, " <" + name + ">"})
	default:
		list = append(list, replacement{start, end, "<" + name + ">"})
	}
	if name != "" && old != "" {
		for i := range d.Blocks {
			for _, s := range d.Blocks[i].spans {
				switch {
				case s.Kind == markup.Reference && referenceLabel(s.Text) == old:
					list = append(list, replacement{s.Start + 1, s.Start + 1 + len([]rune(old)), name})
				case s.Kind == markup.Marker && s.Open && s.Inner&markup.Link != 0 && s.Style&markup.Link == 0 && d.Text(s.Start, s.End) == "#link(<"+old+">)[":
					list = append(list, replacement{s.Start + len("#link(<"), s.Start + len("#link(<") + len([]rune(old)), name})
				}
			}
		}
	}
	index := d.blockIndexOf(block)
	edit := d.replaceAll(list)
	next := edit.Doc
	if len(next.Blocks) != len(d.Blocks) || next.Label(block) != name {
		return Edit{}, false
	}
	for i := range d.Blocks {
		if d.Blocks[i].Kind != next.Blocks[i].Kind {
			return Edit{}, false
		}
	}
	edit.Caret = next.Offset(Pos{block, min(index, next.Len(block))})
	edit.Anchor = edit.Caret
	return edit, true
}

// blockIndexOf returns the position for the caret after a change of the label.
func (d *Doc) blockIndexOf(block int) int {
	if d.Blocks[block].Kind != Heading {
		return 0
	}
	size := d.Len(block)
	for items := d.Items(block); size > 0 && (items[size-1].Kind == markup.Label || items[size-1].Text == " "); {
		size--
	}
	return size
}

// hasLabel reports whether a label is defined, and not only used like in #link(<name>).
func (d *Doc) hasLabel(name string) bool {
	src := string(d.Src)
	for _, m := range anyLabel.FindAllStringSubmatchIndex(src, -1) {
		if src[m[2]:m[3]] == name && (m[0] == 0 || src[m[0]-1] != '(') {
			return true
		}
	}
	return false
}

// newLabel returns a name for a label which is not used yet.
func (d *Doc) newLabel(t Target) string {
	prefix := "fig"
	switch {
	case t.Kind == Heading:
		prefix = "sec"
	case t.Kind == Math:
		prefix = "eq"
	case d.Blocks[t.Block].Element.Table != nil:
		prefix = "tab"
	}
	var name strings.Builder
	if t.Kind != Math {
		for _, word := range strings.FieldsFunc(strings.ToLower(t.Title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if name.Len()+len(word) > 30 && name.Len() > 0 {
				break
			}
			if name.Len() > 0 {
				name.WriteByte('-')
			}
			name.WriteString(string([]rune(word)[:min(len([]rune(word)), 30)]))
		}
	}
	base := prefix + ":" + name.String()
	if name.Len() == 0 {
		base = prefix + ":1"
	}
	label := strings.TrimSuffix(base, ":")
	for i := 2; d.hasLabel(label); i++ {
		label = strings.TrimSuffix(base, ":1") + "-" + strconv.Itoa(i)
		if name.Len() == 0 {
			label = prefix + ":" + strconv.Itoa(i)
		}
	}
	return label
}

// InsertReference replaces the text between two offsets with a reference to a block, which
// gets a label if it has none.
func (d *Doc) InsertReference(start, end int, t Target) (Edit, bool) {
	label := t.Label
	if label == "" {
		label = d.newLabel(t)
	}
	var edit Edit
	var ok bool
	if t.IsLink {
		style, _ := d.StyleAt(min(start, end))
		edit, ok = d.insertItems(start, end, newItems(t.Title, style&^markup.Code|markup.Link, "<"+label+">"))
	} else {
		edit, ok = d.insertLabel(start, end, label)
	}
	if !ok || t.Label != "" {
		return edit, ok
	}
	if len(edit.Doc.Blocks) != len(d.Blocks) {
		return Edit{}, false
	}
	caret := edit.Doc.PosAt(edit.Caret)
	labeled, ok := edit.Doc.SetLabel(t.Block, label)
	if !ok {
		return Edit{}, false
	}
	labeled.Caret = labeled.Doc.Offset(caret)
	labeled.Anchor = labeled.Caret
	return d.combined(labeled), true
}

// insertLabel replaces the text between two offsets with a reference to a label.
func (d *Doc) insertLabel(start, end int, label string) (Edit, bool) {
	return d.insertCalls(start, end, []string{"@" + label, "#ref(<" + label + ">)"}) // the last one before a letter
}

// InsertCitations replaces the text between two offsets with citations. Typst joins the ones
// which are next to each other.
func (d *Doc) InsertCitations(start, end int, citations []markup.Citation) (Edit, bool) {
	var sources []string
	before := ""
	for i, c := range citations {
		if i == len(citations)-1 {
			sources = c.Sources()
		} else {
			before += c.Sources()[0] + " "
		}
	}
	for _, source := range sources {
		source = before + source
		style, url := d.StyleAt(min(start, end))
		parsed := New([]rune(source))
		if len(parsed.Blocks) != 1 || !parsed.Blocks[0].Kind.IsText() {
			parsed = New([]rune("x" + source)) // Alone in its line it would be a block.
		}
		var items []Item
		for _, it := range parsed.Items(0) {
			if it.IsText() && it.Text == "x" && it.Start == 0 {
				continue
			}
			it.Style, it.URL = style&^markup.Code, url
			items = append(items, it)
		}
		if edit, ok := d.insertItems(start, end, items); ok {
			return edit, true
		}
	}
	return Edit{}, false
}

// insertCalls inserts the first source code which stays separate from the text around it.
func (d *Doc) insertCalls(start, end int, sources []string) (Edit, bool) {
	style, url := d.StyleAt(min(start, end))
	for _, source := range sources {
		it := Item{Kind: markup.Call, Text: source, source: source, Style: style &^ markup.Code, URL: url}
		if source[0] == '@' {
			it.Kind = markup.Reference
		}
		if edit, ok := d.insertItems(start, end, []Item{it}); ok {
			return edit, true
		}
	}
	return Edit{}, false
}

// insertItems replaces the selection with items.
func (d *Doc) insertItems(start, end int, items []Item) (Edit, bool) {
	from, to := d.PosAt(min(start, end)), d.PosAt(max(start, end))
	if !d.Blocks[from.Block].Kind.IsText() || !d.Blocks[to.Block].Kind.IsText() || d.SelectedCells(from, to) {
		return Edit{}, false
	}
	return d.apply(d.splice(from, to, []part{{kind: Paragraph, old: -1, items: items}}))
}

// FindLabel returns the block with a label.
func (d *Doc) FindLabel(name string) (int, bool) {
	for i := range d.Blocks {
		if d.Label(i) == name && name != "" {
			return i, true
		}
	}
	return 0, false
}

// LabelAt returns the label to which the item after a position refers.
func (d *Doc) LabelAt(p Pos) string {
	if !d.Blocks[p.Block].Kind.IsText() || p.Index >= d.Len(p.Block) {
		return ""
	}
	it := d.Items(p.Block)[p.Index]
	switch {
	case it.Kind == markup.Reference:
		return referenceLabel(it.source)
	case labelPattern.MatchString(it.URL):
		return strings.Trim(it.URL, "<>")
	case strings.HasPrefix(it.source, "#ref(<"):
		name, _, _ := strings.Cut(strings.TrimPrefix(it.source, "#ref(<"), ">")
		return name
	}
	return ""
}

// Match is a part of a block with a searched text.
type Match struct{ Block, From, To int }

// Find returns all places with a text, which may be formatted.
func (d *Doc) Find(text string, matchCase bool) []Match {
	fold := func(r rune) rune {
		if matchCase {
			return r
		}
		return unicode.ToLower(r)
	}
	query := []rune(text)
	for i := range query {
		query[i] = fold(query[i])
	}
	if len(query) == 0 {
		return nil
	}
	var matches []Match
	for i := range d.Blocks {
		b := &d.Blocks[i]
		var chars []rune
		var index []int // the item of every character
		switch {
		case b.Kind.IsCode():
			chars = slices.Clone(d.Src[b.Start:b.End])
		case b.Kind.IsText():
			for n, it := range d.Items(i) {
				s := it.Text
				if !it.IsText() && it.Kind != markup.SoftBreak {
					s = "\uFFFC"
				}
				for _, r := range s {
					chars, index = append(chars, r), append(index, n)
				}
			}
		}
		for n := range chars {
			chars[n] = fold(chars[n])
		}
		for at := 0; at+len(query) <= len(chars); at++ {
			if !slices.Equal(chars[at:at+len(query)], query) {
				continue
			}
			m := Match{i, at, at + len(query)}
			if index != nil {
				m.From, m.To = index[at], index[at+len(query)-1]+1
			}
			matches = append(matches, m)
			at += len(query) - 1
		}
	}
	return matches
}

// ReplaceMatches replaces the matches, which have to be sorted. The style of the text is kept.
func (d *Doc) ReplaceMatches(matches []Match, text string) (Edit, bool) {
	if len(matches) == 0 {
		return Edit{}, false
	}
	first, last := matches[0].Block, matches[len(matches)-1].Block
	c := change{first: first, last: last}
	for i := first; i <= last; i++ {
		c.parts = append(c.parts, d.part(i))
	}
	for n := len(matches) - 1; n >= 0; n-- {
		m := matches[n]
		p := &c.parts[m.Block-first]
		caret := m.From
		if p.kind.IsCode() {
			source := []rune(p.source)
			p.source, p.keep = string(source[:m.From])+text+string(source[m.To:]), false
			caret += len([]rune(text))
		} else {
			items := newItems(text, p.items[m.From].Style, p.items[m.From].URL)
			caret += len(items)
			*p = p.with(slices.Concat(p.items[:m.From], items, p.items[m.To:]))
		}
		if n == len(matches)-1 {
			c.caret = Pos{m.Block - first, caret}
		}
	}
	if len(matches) > 1 {
		c.caret = Pos{}
	}
	c.anchor = c.caret
	return d.apply(c)
}

// Words returns the number of words in the displayed text.
func (d *Doc) Words() int { return d.WordsIn(0, len(d.Src)) }

// WordsIn returns the number of words between two offsets of the source code. A part of a word
// is counted as a word.
func (d *Doc) WordsIn(start, end int) int {
	count := 0
	for i := range d.Blocks {
		if d.Blocks[i].End < start || d.Blocks[i].Start > end {
			continue
		}
		inWord := false
		for _, s := range d.Blocks[i].spans {
			from, to := max(s.Start, start), min(s.End, end)
			if from >= to {
				continue
			}
			switch s.Kind {
			case markup.Marker, markup.Comment:
				continue
			case markup.Text:
			default:
				inWord = false
				continue
			}
			for _, r := range d.Src[from:to] {
				switch {
				case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana):
					count++ // They are counted one by one.
					inWord = false
				case unicode.IsLetter(r) || unicode.IsNumber(r):
					if !inWord {
						count++
					}
					inWord = true
				case r != '\'' && r != '’' && r != '-':
					inWord = false
				}
			}
		}
	}
	return count
}

// Section returns the title and the range of the section which contains the offset, with all
// sections inside of it. It fails before the first heading.
func (d *Doc) Section(offset int) (title string, start, end int, ok bool) {
	block := -1
	for i := range d.Blocks {
		if d.Blocks[i].Start > offset {
			break
		}
		if d.Blocks[i].Kind == Heading {
			block = i
		}
	}
	if block < 0 {
		return "", 0, 0, false
	}
	end = len(d.Src)
	for i := block + 1; i < len(d.Blocks); i++ {
		if d.Blocks[i].Kind == Heading && d.Blocks[i].Level <= d.Blocks[block].Level {
			end = d.Blocks[i].Start
			break
		}
	}
	return d.plainText(block), d.Blocks[block].Start, end, true
}
