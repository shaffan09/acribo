package richdoc

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"acribo/typst/markup"
)

// Edit is a change of the source code.
type Edit struct {
	// The text between Start and End is replaced. Nothing is changed if Start and End are
	// equal and Text is empty, so that only the selection is moved.
	Start, End int
	Text       string
	// Caret and Anchor are the offsets of the selection in the new text.
	Caret, Anchor int
	// Doc is the new document.
	Doc *Doc
}

// Changes reports whether the text is changed.
func (e Edit) Changes() bool { return e.Start != e.End || e.Text != "" }

// part is a block of the new document.
type part struct {
	kind   Kind
	level  int
	indent int
	marker string
	items  []Item
	// source is the source code of a formula or of code.
	source string
	// keep is set if the source of the original block old is used.
	keep bool
	old  int
	// reindent is set if the lines need another indentation.
	reindent bool
	// brackets is set for a cell which replaces an expression.
	brackets bool
}

func (d *Doc) part(block int) part {
	b := &d.Blocks[block]
	p := part{kind: b.Kind, level: b.Level, indent: b.Indent, marker: b.Marker, keep: true, old: block}
	if b.Kind.IsText() {
		p.items = d.Items(block)
	} else {
		p.source = d.Source(block)
	}
	return p
}

// with returns the part with other items.
func (p part) with(items []Item) part {
	p.items, p.keep = items, false
	if len(items) == 0 && p.kind == Paragraph {
		p.kind = Empty
	} else if len(items) > 0 && p.kind == Empty {
		p.kind = Paragraph
	}
	return p
}

func (p part) prefix() string {
	switch p.kind {
	case Heading:
		return strings.Repeat("=", p.level) + " "
	case Bullet, Numbered:
		return strings.Repeat(" ", p.indent) + p.marker + " "
	}
	return ""
}

func (p part) write(d *Doc, w writer) string {
	switch {
	case p.keep:
		return d.Source(p.old)
	case p.kind == Cell && p.brackets:
		return "[]"
	case !p.kind.IsText():
		return p.source
	}
	w.oneLine = p.kind == Heading || p.kind == Cell || p.kind == Caption || p.kind == Quote
	w.newLine = p.reindent
	if p.kind.IsList() {
		w.indent = p.indent + len(p.marker) + 1
	}
	w.items(p.items)
	return p.prefix() + w.String()
}

// change is a replacement of blocks.
type change struct {
	first, last int
	// whole is set if elements are replaced, instead of the content of their parts.
	whole bool
	parts []part
	// caret and anchor are positions in the parts.
	caret, anchor Pos
	// raw are possible source codes, which are tried first.
	raw []string
	// style of the text which is typed next.
	style    markup.Style
	hasStyle bool
}

// needed returns the number of line breaks between two blocks.
func needed(a, b Kind) int {
	if a.IsList() && b.IsList() {
		return 1
	}
	return 2
}

// gapBetween returns the space between two parts.
func (d *Doc) gapBetween(a, b part) string {
	if a.old >= 0 && b.old == a.old+1 && (d.Blocks[a.old].Element != nil || d.Blocks[b.old].Element != nil) {
		return d.Text(d.Blocks[a.old].End, d.Blocks[b.old].Start)
	}
	if a.old >= 0 && b.old == a.old+1 && a.kind == d.Blocks[a.old].Kind && b.kind == d.Blocks[b.old].Kind {
		return d.Text(d.Blocks[a.old].End, d.Blocks[b.old].Start)
	}
	return strings.Repeat("\n", needed(a.kind, b.kind))
}

// apply returns the edit for a change, and false if there is no source code for it.
func (d *Doc) apply(c change) (Edit, bool) {
	for i := range c.parts {
		c.normalize(i)
	}
	start, end := d.Blocks[c.first].Start, d.Blocks[c.last].End
	if c.whole {
		start, end = d.outerStart(c.first), d.outerEnd(c.last)
	}
	before, after := d.padding(c)

	try := func(text string) (Edit, bool) {
		src := slices.Concat(d.Src[:start], []rune(text), d.Src[end:])
		next := NewWithSource(src, d.keep)
		if !d.matches(next, c) {
			return Edit{}, false
		}
		edit := Edit{Start: start, End: end, Text: text, Doc: next}
		offset := func(p Pos) int {
			p.Block += c.first
			if c.hasStyle && next.Blocks[p.Block].Kind.IsText() && next.Len(p.Block) > 0 {
				return next.styledOffset(p, c.style)
			}
			return next.Offset(p)
		}
		edit.Caret, edit.Anchor = offset(c.caret), offset(c.anchor)
		d.shorten(&edit)
		return edit, true
	}

	for _, raw := range c.raw {
		if edit, ok := try(raw); ok {
			return edit, true
		}
		if before+after != "" {
			if edit, ok := try(before + raw + after); ok {
				return edit, true
			}
		}
	}
	for _, w := range []writer{{}, {escape: true}, {functions: true}, {escape: true, functions: true}} {
		var text strings.Builder
		for i, p := range c.parts {
			if i > 0 {
				text.WriteString(d.gapBetween(c.parts[i-1], p))
			}
			text.WriteString(p.write(d, w))
		}
		if edit, ok := try(before + text.String() + after); ok {
			return edit, true
		}
		if w.escape && w.functions {
			for _, pad := range [][2]string{{"\n", ""}, {"", "\n"}, {"\n", "\n"}} {
				if edit, ok := try(pad[0] + before + text.String() + after + pad[1]); ok {
					return edit, true
				}
			}
		}
	}
	return Edit{}, false
}

// normalize removes spaces which are ignored by Typst.
func (c *change) normalize(index int) {
	p := &c.parts[index]
	if p.keep || !p.kind.IsText() {
		return
	}
	items := make([]Item, 0, len(p.items))
	remove := func(at int) {
		for _, pos := range []*Pos{&c.caret, &c.anchor} {
			if pos.Block == index && pos.Index > at {
				pos.Index--
			}
		}
	}
	for _, it := range p.items {
		lineStart := len(items) == 0 || items[len(items)-1].Kind == markup.SoftBreak || items[len(items)-1].Kind == markup.LineBreak
		if lineStart && (it.Kind == markup.SoftBreak || it.Kind == markup.Text && it.Style&markup.Code == 0 && strings.TrimSpace(it.Text) == "") {
			remove(len(items))
			continue
		}
		items = append(items, it)
	}
	for len(items) > 0 && items[len(items)-1].Kind == markup.SoftBreak {
		items = items[:len(items)-1]
		remove(len(items))
	}
	*p = p.with(items)
	if p.kind != Paragraph || slices.ContainsFunc(items, func(it Item) bool { return it.Kind != markup.Comment && strings.TrimSpace(it.Text) != "" }) {
		return
	}
	// Only comments are left. They are displayed as code.
	var source strings.Builder
	for _, it := range items {
		source.WriteString(cmp.Or(it.source, it.Text))
	}
	p.kind, p.source, p.items = Source, strings.TrimSpace(source.String()), nil
	for _, pos := range []*Pos{&c.caret, &c.anchor} {
		if pos.Block == index {
			pos.Index = len([]rune(p.source))
		}
	}
}

// padding returns line breaks which are needed around the changed blocks.
func (d *Doc) padding(c change) (before, after string) {
	pad := func(a, b Kind, start, end int) string {
		count := 0
		for _, r := range d.Src[start:end] {
			if r == '\n' {
				count++
			}
		}
		return strings.Repeat("\n", max(needed(a, b)-count, 0))
	}
	if kind := c.parts[0].kind; c.first > 0 && kind != d.Blocks[c.first].Kind && (c.whole || d.Blocks[c.first].Element == nil) {
		before = pad(d.Blocks[c.first-1].Kind, kind, d.outerEnd(c.first-1), d.outerStart(c.first))
	}
	if kind := c.parts[len(c.parts)-1].kind; c.last+1 < len(d.Blocks) && (kind != d.Blocks[c.last].Kind || kind == Empty) && (c.whole || d.Blocks[c.last].Element == nil) {
		next := &d.Blocks[c.last+1]
		if next.Kind == Empty && next.Start == len(d.Src) {
			return before, ""
		}
		after = pad(kind, next.Kind, d.outerEnd(c.last), d.outerStart(c.last+1))
	}
	return before, after
}

// matches reports whether the new document has the intended blocks, and no other changes.
func (d *Doc) matches(next *Doc, c change) bool {
	if !d.sameAround(next, c.first, c.last, len(c.parts)) {
		return false
	}
	for i, p := range c.parts {
		b := &next.Blocks[c.first+i]
		if b.Kind != p.kind || p.kind == Heading && b.Level != p.level || p.kind.IsList() && (b.Indent != p.indent || b.Marker != p.marker) {
			return false
		}
		if !p.kind.IsText() {
			if next.Source(c.first+i) != p.source {
				return false
			}
			continue
		}
		if !slices.EqualFunc(next.Items(c.first+i), p.items, sameItem) || !p.keep && hasEmptyStyle(b.spans) {
			return false
		}
	}
	return true
}

// sameAround reports whether the blocks from first to last are replaced with count blocks, and
// all other ones are the same.
func (d *Doc) sameAround(next *Doc, first, last, inserted int) bool {
	removed := last - first + 1
	count := len(d.Blocks) - removed + inserted
	isEnd := func(doc *Doc, i int) bool { return doc.Blocks[i].Kind == Empty && doc.Blocks[i].Start == len(doc.Src) }
	switch len(next.Blocks) {
	case count:
	case count + 1: // The place at the end was added.
		if !isEnd(next, count) {
			return false
		}
	case count - 1:
		if last == len(d.Blocks)-1 || !isEnd(d, len(d.Blocks)-1) {
			return false
		}
		count--
	default:
		return false
	}

	for i := range first {
		a, b := &d.Blocks[i], &next.Blocks[i]
		if a.Kind != b.Kind || a.Start != b.Start || a.End != b.End {
			return false
		}
	}
	delta := len(next.Src) - len(d.Src)
	for i := first + inserted; i < count; i++ {
		a, b := &d.Blocks[i+removed-inserted], &next.Blocks[i]
		if a.Kind != b.Kind || a.Start+delta != b.Start || a.End+delta != b.End || a.Level != b.Level && a.Kind == Heading {
			return false
		}
	}
	return true
}

func sameItem(a, b Item) bool {
	return a.Text == b.Text && (a.Kind == b.Kind || a.IsText() && b.IsText()) && a.Style == b.Style && (a.Style&markup.Link == 0 || a.URL == b.URL)
}

func hasEmptyStyle(spans []markup.Span) bool {
	for i := 1; i < len(spans); i++ {
		if spans[i-1].Open && spans[i].Kind == markup.Marker && !spans[i].Open {
			return true
		}
	}
	return false
}

// shorten limits an edit to the text which is really changed.
func (d *Doc) shorten(e *Edit) {
	text := []rune(e.Text)
	// Text which is typed next to the same character is inserted before the caret, so that
	// it belongs to the text which was typed before.
	limit := min(len(text), e.End-e.Start, max(e.Caret-e.Start-1, 0))
	prefix := 0
	for prefix < limit && text[prefix] == d.Src[e.Start+prefix] {
		prefix++
	}
	e.Start += prefix
	text = text[prefix:]
	for len(text) > 0 && e.End > e.Start && text[len(text)-1] == d.Src[e.End-1] {
		text = text[:len(text)-1]
		e.End--
	}
	for len(text) > 0 && e.End > e.Start && text[0] == d.Src[e.Start] {
		text = text[1:]
		e.Start++
	}
	e.Text = string(text)
}

// rawEdit changes the source code without checking the result.
func (d *Doc) rawEdit(start, end int, text string, caret int) Edit {
	src := slices.Concat(d.Src[:start], []rune(text), d.Src[end:])
	keep := -1
	if b := &d.Blocks[d.PosAt(start).Block]; b.Kind == Source {
		keep = b.Start // It is displayed as code until it is left.
	}
	return Edit{Start: start, End: end, Text: text, Caret: caret, Anchor: caret, Doc: NewWithSource(src, keep)}
}

// codeEdit changes the source code of a block. In an element the change must not have an
// effect on anything else.
func (d *Doc) codeEdit(block, start, end int, text string, caret int) (Edit, bool) {
	e := d.rawEdit(start, end, text, caret)
	if b := &d.Blocks[block]; b.Element != nil {
		if !d.sameAround(e.Doc, block, block, 1) {
			return Edit{}, false
		}
		next := &e.Doc.Blocks[block]
		if next.Element == nil || next.Start != b.Start || next.End != b.End+len([]rune(text))-(end-start) {
			return Edit{}, false
		}
	}
	return e, true
}

// Replace replaces source code, for example of a formula. The caret is placed after it.
func (d *Doc) Replace(start, end int, text string) Edit {
	return d.rawEdit(start, end, text, start+len([]rune(text)))
}

func (d *Doc) moveTo(caret, anchor Pos) Edit {
	return Edit{Caret: d.Offset(caret), Anchor: d.Offset(anchor), Doc: d}
}

func newItems(text string, style markup.Style, url string) []Item {
	var items []Item
	for src := []rune(text); len(src) > 0; {
		n := cluster(src)
		it := Item{Kind: markup.Text, Text: string(src[:n]), Style: style, URL: url}
		if src[0] == '\n' {
			it = Item{Kind: markup.LineBreak, Text: "\n", Style: style &^ markup.Code, URL: url}
		}
		items = append(items, it)
		src = src[n:]
	}
	return items
}

// splice replaces the selection with other parts. The first and the last one are joined with
// the text around the selection.
func (d *Doc) splice(from, to Pos, insert []part) change {
	from, to, whole := d.expand(from, to)
	c := change{first: from.Block, last: to.Block, whole: whole}
	a, b := d.part(from.Block), d.part(to.Block)
	if whole && d.Blocks[from.Block].Element != nil {
		a, from.Index = part{kind: Empty, old: -1}, 0
	}
	if whole && d.Blocks[to.Block].Element != nil {
		b, to.Index = part{kind: Empty, old: -1}, 0
	}
	left, right := part{kind: Empty, old: -1}, part{kind: Empty, old: -1}

	switch {
	case a.kind.IsText():
		left = a.with(slices.Clone(a.items[:from.Index]))
	case a.kind == Math && from.Index > 0:
		c.parts = append(c.parts, a)
	case a.kind.IsCode() && from.Index > 0:
		source := string([]rune(a.source)[:from.Index])
		c.parts = append(c.parts, part{kind: Source, source: strings.TrimRight(source, " \n"), old: -1})
	}
	var tail []part
	switch {
	case b.kind.IsText():
		right = b.with(slices.Clone(b.items[to.Index:]))
		if from.Block == to.Block && b.kind != Empty {
			right.kind, right.old = Paragraph, -1
			right = right.with(right.items)
		}
	case b.kind == Math && to.Index == 0:
		tail = append(tail, b)
	case b.kind.IsCode() && to.Index < len([]rune(b.source)):
		source := string([]rune(b.source)[to.Index:])
		tail = append(tail, part{kind: Source, source: strings.TrimLeft(source, " \n"), old: -1})
	}

	join := func(p part, items []Item) part { return p.with(slices.Concat(p.items, items)) }
	if len(insert) > 0 && (insert[0].kind == Paragraph || insert[0].kind == Empty) {
		left = join(left, insert[0].items)
		insert = insert[1:]
	}
	if len(insert) == 0 {
		index := len(left.items)
		if index == 0 && a.kind == Empty && right.kind != Empty && (from.Block != to.Block || whole) {
			left = right
		} else {
			left = join(left, right.items)
		}
		if left.kind != Empty || len(c.parts)+len(tail) == 0 {
			c.parts = append(c.parts, left)
			c.caret = Pos{len(c.parts) - 1, index}
		} else if len(c.parts) > 0 {
			last := c.parts[len(c.parts)-1]
			c.caret = Pos{len(c.parts) - 1, 1}
			if last.kind == Source {
				c.caret.Index = len([]rune(last.source))
			}
		}
	} else {
		if left.kind != Empty {
			c.parts = append(c.parts, left)
		}
		c.parts = append(c.parts, insert...)
		last := &c.parts[len(c.parts)-1]
		c.caret = Pos{len(c.parts) - 1, 1}
		if last.kind == Source {
			c.caret.Index = len([]rune(last.source))
		} else if last.kind.IsText() {
			c.caret.Index = len(last.items)
			*last = join(*last, right.items)
		}
		if !last.kind.IsText() && right.kind != Empty {
			c.parts = append(c.parts, right)
		}
	}
	c.parts = append(c.parts, tail...)
	c.anchor = c.caret
	return c
}

// patches returns the source code of the changed blocks if only the visible source code of
// the selection is replaced.
func (d *Doc) patches(from, to Pos, offset int, texts ...string) []string {
	a, b := &d.Blocks[from.Block], &d.Blocks[to.Block]
	if !a.Kind.IsText() || !b.Kind.IsText() || a.Kind == Empty && from.Block != to.Block || from.Block != to.Block && (a.Element != nil || b.Element != nil) {
		return nil
	}
	end := offset
	var markers strings.Builder
	if from != to {
		offset, end = d.Offset(from), d.Offset(to)
		if from.Block == to.Block {
			items := d.Items(from.Block)
			offset, end = items[from.Index].Start, items[to.Index-1].End
			for _, s := range a.spans {
				if s.Kind == markup.Marker && s.Start >= offset && s.End <= end {
					markers.WriteString(d.Text(s.Start, s.End))
				}
			}
		}
	}
	var result []string
	for _, text := range texts {
		result = append(result, d.Text(a.Start, offset)+text+markers.String()+d.Text(end, b.End))
	}
	return result
}

func escapeText(text string) string {
	var w writer
	w.escape = true
	for _, r := range text {
		w.item(Item{Kind: markup.Text, Text: string(r)})
	}
	return w.String()
}

// Type replaces the selection between two offsets with text of a style.
func (d *Doc) Type(start, end int, text string, style markup.Style, url string) (Edit, bool) {
	from, to := d.PosAt(min(start, end)), d.PosAt(max(start, end))
	if a := &d.Blocks[from.Block]; a.Kind.IsCode() && from.Block == to.Block {
		return d.typeCode(from.Block, a.Start+from.Index, a.Start+to.Index, text)
	}
	if d.SelectedCells(from, to) {
		return d.clear(from, to, newItems(text, style, url))
	}
	if text == "" {
		return d.Delete(start, end)
	}
	var previous Item
	if from == to {
		if edit, ok := d.autoFormat(from, text); ok {
			return edit, true
		}
		if from.Index > 0 && d.Blocks[from.Block].Kind.IsText() {
			previous = d.Items(from.Block)[from.Index-1]
		}
		isStart := from.Index == 0 || previous.Kind == markup.SoftBreak || previous.Kind == markup.LineBreak
		if isStart && strings.TrimSpace(text) == "" {
			return Edit{}, false // Typst ignores it.
		}
	}

	c := d.splice(from, to, []part{{kind: Paragraph, items: newItems(text, style, url), old: -1}})
	if !strings.Contains(text, "\n") {
		if at, _ := d.StyleAt(start); from != to || at == style {
			c.raw = d.patches(from, to, start, text, escapeText(text))
		}
		withPrevious := func(source string) string {
			b := &d.Blocks[from.Block]
			return d.Text(b.Start, previous.Start) + source + d.Text(previous.End, start) + text + d.Text(start, b.End)
		}
		if previous.source == `\_` || previous.source == `\*` {
			// Inside of a word it is not necessary to escape them.
			c.raw = slices.Insert(c.raw, 0, withPrevious(previous.Text))
		} else if previous.source != "" && previous.Kind == markup.Text && previous.End <= start && strings.Contains("@</.", previous.source) {
			// It has got a meaning together with the new text.
			c.raw = append(c.raw, withPrevious(`\`+previous.source))
		}
	}
	c.style, c.hasStyle = style, true
	edit, ok := d.apply(c)
	if !ok && previous.Kind == markup.Reference && !strings.Contains(previous.source, "[") {
		// The text would become a part of the name, unless the reference is a function.
		at := d.Offset(Pos{from.Block, from.Index - 1})
		function, ok := d.insertItems(at, start, []Item{{Kind: markup.Call, Text: "#ref(<" + referenceLabel(previous.source) + ">)", source: "#ref(<" + referenceLabel(previous.source) + ">)", Style: previous.Style, URL: previous.URL}})
		if !ok {
			return Edit{}, false
		}
		if edit, ok = function.Doc.Type(function.Caret, function.Caret, text, style, url); ok {
			return d.combined(edit), true
		}
	}
	return edit, ok
}

// typeCode edits a source block. Brackets are closed automatically, as everything after an
// open one belongs to it.
func (d *Doc) typeCode(block, start, end int, text string) (Edit, bool) {
	next := rune(0)
	if end < len(d.Src) {
		next = d.Src[end]
	}
	if len(text) == 1 && start == end {
		r := rune(text[0])
		if next == r && strings.ContainsRune(")]}\"$", r) {
			return Edit{Caret: end + 1, Anchor: end + 1, Doc: d}, true
		}
		closing := map[rune]string{'(': ")", '[': "]", '{': "}", '"': `"`, '$': "$"}[r]
		if closing != "" && (next == 0 || unicode.IsSpace(next) || strings.ContainsRune(")]},;", next)) {
			return d.codeEdit(block, start, end, text+closing, start+1)
		}
	}
	return d.codeEdit(block, start, end, text, start+len([]rune(text)))
}

// autoFormat creates a list, a heading or code if its marker is typed.
func (d *Doc) autoFormat(at Pos, text string) (Edit, bool) {
	b := &d.Blocks[at.Block]
	if text == "#" && b.Kind == Empty {
		return d.apply(change{first: at.Block, last: at.Block, parts: []part{{kind: Source, source: "#", old: -1}}, caret: Pos{0, 1}, anchor: Pos{0, 1}})
	}
	if text != " " || b.Kind != Paragraph || at.Index == 0 {
		return Edit{}, false
	}
	items := d.Items(at.Block)
	var marker strings.Builder
	for _, it := range items[:at.Index] {
		if !it.IsText() || it.Style != 0 {
			return Edit{}, false
		}
		marker.WriteString(it.Text)
	}
	p := part{old: at.Block, items: items[at.Index:]}
	switch m := marker.String(); {
	case m == "-" || m == "*":
		p.kind, p.marker = Bullet, "-"
	case m == "+":
		p.kind, p.marker = Numbered, "+"
	case len(m) <= 6 && strings.Trim(m, "=") == "":
		p.kind, p.level = Heading, len(m)
	case strings.HasSuffix(m, ".") && len(m) < 5:
		if _, err := strconv.ParseUint(m[:len(m)-1], 10, 16); err != nil {
			return Edit{}, false
		}
		p.kind, p.marker = Numbered, m
	default:
		return Edit{}, false
	}
	return d.apply(change{first: at.Block, last: at.Block, parts: []part{p}})
}

// Delete removes the selection between two offsets.
func (d *Doc) Delete(start, end int) (Edit, bool) {
	from, to := d.PosAt(min(start, end)), d.PosAt(max(start, end))
	if from == to {
		return Edit{}, false
	}
	return d.delete(from, to)
}

func (d *Doc) delete(from, to Pos) (Edit, bool) {
	a := &d.Blocks[from.Block]
	isPart := from.Index > 0 || to.Index < d.Len(to.Block) || a.Part != nil && a.Part.Kind == markup.CodePart
	if a.Kind.IsCode() && from.Block == to.Block && isPart {
		return d.codeEdit(from.Block, a.Start+from.Index, a.Start+to.Index, "", a.Start+from.Index)
	}
	if a.Part != nil && a.Part.RowSpan > 0 && from.Block == to.Block && !a.Kind.IsText() || d.SelectedCells(from, to) {
		return d.clear(from, to, nil)
	}
	c := d.splice(from, to, nil)
	c.raw = d.patches(from, to, 0, "")
	return d.apply(c)
}

// clear removes the content of the selected parts of an element. The first one gets other
// content.
func (d *Doc) clear(from, to Pos, items []Item) (Edit, bool) {
	from, to, _ = d.expand(from, to)
	c := change{first: from.Block, last: to.Block}
	isFirst := true
	for i := from.Block; i <= to.Block; i++ {
		p := d.part(i)
		if b := &d.Blocks[i]; d.inRectangle(from.Block, to.Block, i) {
			if p.kind.IsText() {
				p = p.with(nil)
				if isFirst {
					p = p.with(items)
					c.caret = Pos{len(c.parts), len(items)}
				}
				isFirst = false
			} else if b.Part.RowSpan > 0 {
				p = part{kind: Cell, brackets: true, old: i}
			}
		}
		c.parts = append(c.parts, p)
	}
	c.anchor = c.caret
	return d.apply(c)
}

// Backspace removes the text between two offsets, or the character before the caret. At the
// start of a block its format is removed first, before it is joined with the previous one.
func (d *Doc) Backspace(start, end int, word bool) (Edit, bool) {
	if start != end {
		return d.Delete(start, end)
	}
	at := d.PosAt(start)
	if at.Index > 0 {
		if word {
			return d.delete(d.PrevWord(at), at)
		}
		return d.delete(d.Prev(at), at)
	}
	b := &d.Blocks[at.Block]
	switch {
	case b.Kind == Heading || b.Kind.IsList():
		return d.SetKind(start, end, Paragraph, 0)
	case b.Kind == Quote:
		return d.ToggleQuote(start)
	case b.Kind == Code && b.Part.Kind == markup.CodePart && b.Start == b.End:
		return d.RemoveElement(at.Block)
	case b.Element != nil && b.Kind != Object:
		return Edit{}, false
	}
	if at.Block == 0 {
		if b.Kind == Empty && len(d.Blocks) > 1 {
			return d.removeEmpty(at.Block, Pos{1, 0})
		}
		return Edit{}, false
	}
	prev := d.Prev(at)
	before := &d.Blocks[prev.Block]
	switch {
	case before.Kind.IsText() && b.Kind.IsText() && before.Element == nil:
		return d.delete(prev, at)
	case before.Kind == Empty:
		return d.removeEmpty(prev.Block, at)
	case b.Kind == Empty && b.Start < len(d.Src):
		return d.removeEmpty(at.Block, prev)
	case before.Kind.IsAtom():
		return d.moveTo(prev, Pos{prev.Block, 0}), true
	}
	return d.moveTo(prev, prev), true
}

// removeEmpty removes an empty paragraph next to another block, and moves the caret there.
func (d *Doc) removeEmpty(block int, caret Pos) (Edit, bool) {
	if d.Blocks[caret.Block].Element != nil {
		// Remove the space before it, or after it.
		start, end, gap := 0, d.outerStart(block+min(1, len(d.Blocks)-1-block)), "\n\n"
		if block > 0 {
			start = d.outerEnd(block - 1)
		}
		if block == 0 {
			gap = ""
		} else if block == len(d.Blocks)-1 {
			end, gap = len(d.Src), "\n"
		}
		next := d.rawEdit(start, end, gap, start)
		if len(next.Doc.Blocks) != len(d.Blocks)-1 {
			return Edit{}, false
		}
		if block < caret.Block {
			caret.Block--
		}
		next.Caret = next.Doc.Offset(caret)
		next.Anchor = next.Caret
		return next, true
	}
	c := change{first: min(block, caret.Block), last: max(block, caret.Block), parts: []part{d.part(caret.Block)}}
	c.caret = Pos{0, caret.Index}
	c.anchor = c.caret
	return d.apply(c)
}

// DeleteForward removes the text between two offsets, or the character after the caret.
func (d *Doc) DeleteForward(start, end int, word bool) (Edit, bool) {
	if start != end {
		return d.Delete(start, end)
	}
	at := d.PosAt(start)
	if at.Index < d.Len(at.Block) {
		if word {
			return d.delete(at, d.NextWord(at))
		}
		return d.delete(at, d.Next(at))
	}
	next := Pos{at.Block + 1, 0}
	switch {
	case next.Block == len(d.Blocks) || d.Blocks[at.Block].Element != nil && d.Blocks[at.Block].Kind != Object:
		return Edit{}, false
	case d.Blocks[at.Block].Kind.IsText() && d.Blocks[next.Block].Kind.IsText() && d.Blocks[next.Block].Element == nil:
		return d.delete(at, next)
	case d.Blocks[at.Block].Kind == Empty:
		return d.removeEmpty(at.Block, next)
	case d.Blocks[next.Block].Kind.IsAtom():
		return d.moveTo(Pos{next.Block, 1}, next), true
	}
	return d.moveTo(next, next), true
}

// Enter starts a new paragraph or a new item of a list at an offset.
func (d *Doc) Enter(offset int) (Edit, bool) {
	at := d.PosAt(offset)
	b := &d.Blocks[at.Block]
	size := d.Len(at.Block)
	if b.Element != nil {
		return d.enterPart(at, offset)
	}
	if edit, ok := d.startCode(at); ok {
		return edit, true
	}
	kept := d.part(at.Block)
	empty := part{kind: Empty, old: -1}
	c := change{first: at.Block, last: at.Block, caret: Pos{Block: 1}, anchor: Pos{Block: 1}}

	switch {
	case !b.Kind.IsText() && at.Index == size && at.Block+1 < len(d.Blocks) && d.Blocks[at.Block+1].Kind == Empty:
		return d.moveTo(d.Next(at), d.Next(at)), true
	case b.Kind == Source:
		if at.Index == size {
			c.parts = []part{kept, empty}
			if edit, ok := d.apply(c); ok {
				return edit, true
			}
		}
		return d.codeLine(at.Block, b.Start+at.Index)
	case b.Kind == Empty || at.Index == 0 && size > 0 && !b.Kind.IsList():
		c.parts = []part{empty, kept}
	case b.Kind == Math:
		c.parts = []part{kept, empty}
	case b.Kind.IsList() && size == 0:
		if b.Level > 1 {
			return d.Indent(offset, offset, -1)
		}
		return d.SetKind(offset, offset, Paragraph, 0)
	default:
		first, second := kept.with(slices.Clone(kept.items[:at.Index])), kept.with(slices.Clone(kept.items[at.Index:]))
		second.old = -1
		if b.Kind == Heading {
			second.kind = Paragraph
			second = second.with(second.items)
		} else if number, err := strconv.Atoi(strings.TrimSuffix(b.Marker, ".")); err == nil && b.Kind == Numbered && b.Marker != "+" {
			second.marker = strconv.Itoa(number+1) + "."
		}
		c.parts = []part{first, second}
		if second.kind != Empty {
			c.raw = []string{d.Text(b.Start, offset) + d.gapBetween(first, second) + second.prefix() + strings.TrimLeft(d.Text(offset, b.End), " ")}
		} else {
			c.raw = []string{d.Source(at.Block) + d.gapBetween(first, second)}
		}
	}
	return d.apply(c)
}

// codeLine starts a new line of code with the same indentation.
func (d *Doc) codeLine(block, offset int) (Edit, bool) {
	start := offset
	for start > 0 && d.Src[start-1] != '\n' {
		start--
	}
	line := d.Text(start, offset)
	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	text := "\n" + indent
	caret := 0
	if offset > 0 && strings.ContainsRune("([{", d.Src[offset-1]) {
		text += "  "
		caret = len(text)
		if offset < len(d.Src) && strings.ContainsRune(")]}", d.Src[offset]) {
			text += "\n" + indent
		}
	}
	if caret == 0 {
		caret = len(text)
	}
	return d.codeEdit(block, offset, offset, text, offset+caret)
}

// blocks returns the parts for all blocks of a selection, with the selection in them.
func (d *Doc) blocks(start, end int) (change, Pos, Pos) {
	anchor, caret := d.PosAt(start), d.PosAt(end)
	from, to := anchor, caret
	if to.before(from) {
		from, to = to, from
	}
	c := change{first: from.Block, last: to.Block}
	for i := from.Block; i <= to.Block; i++ {
		c.parts = append(c.parts, d.part(i))
	}
	c.anchor, c.caret = Pos{anchor.Block - c.first, anchor.Index}, Pos{caret.Block - c.first, caret.Index}
	return c, from, to
}

// SetKind changes the type of all text blocks of a selection. The level is only used for
// headings. In this and the following functions the caret is at end.
func (d *Doc) SetKind(start, end int, kind Kind, level int) (Edit, bool) {
	c, _, _ := d.blocks(start, end)
	for i := range c.parts {
		p := &c.parts[i]
		if !p.kind.IsText() || p.kind == Empty && len(c.parts) > 1 || d.Blocks[c.first+i].Element != nil {
			continue
		}
		wasList := p.kind.IsList()
		p.kind, p.level, p.keep = kind, level, false
		p.marker = map[Kind]string{Bullet: "-", Numbered: "+"}[kind]
		if !wasList || !kind.IsList() {
			p.indent, p.reindent = 0, true
		}
		*p = p.with(p.items)
	}
	return d.apply(c)
}

// Indent moves the items of lists in a selection to another level, with all nested ones.
func (d *Doc) Indent(start, end int, delta int) (Edit, bool) {
	c, _, _ := d.blocks(start, end)
	b := &d.Blocks[c.first]
	if !b.Kind.IsList() {
		return Edit{}, false
	}
	target := -1
	for i := c.first - 1; i >= 0 && d.Blocks[i].Kind.IsList() && target < 0; i-- {
		prev := &d.Blocks[i]
		if delta > 0 && prev.Indent <= b.Indent {
			if prev.Indent < b.Indent {
				return Edit{}, false // It is already nested in the previous item.
			}
			target = prev.Indent + len(prev.Marker) + 1
		} else if delta < 0 && prev.Indent < b.Indent {
			target = prev.Indent
		}
	}
	if target < 0 {
		if delta > 0 || b.Indent == 0 {
			return Edit{}, false
		}
		target = 0
	}
	for i := c.last + 1; i < len(d.Blocks) && d.Blocks[i].Kind.IsList() && d.Blocks[i].Indent > b.Indent; i++ {
		c.parts = append(c.parts, d.part(i))
		c.last = i
	}
	for i := range c.parts {
		if p := &c.parts[i]; p.kind.IsList() {
			p.indent = max(p.indent+target-b.Indent, 0)
			p.keep, p.reindent = false, true
		}
	}
	return d.apply(c)
}

// HasStyle reports whether all text of a selection has the style.
func (d *Doc) HasStyle(start, end int, style markup.Style) bool {
	c, from, to := d.blocks(start, end)
	found := false
	for i, p := range c.parts {
		for index, it := range p.items {
			if start, end := d.Span(from, to, c.first+i); index < start || index >= end || !it.IsText() {
				continue
			}
			if it.Style&style == 0 {
				return false
			}
			found = true
		}
	}
	return found
}

// SetStyle adds a style to the text of a selection, or removes it. The URL is only used for
// links.
func (d *Doc) SetStyle(start, end int, style markup.Style, on bool, url string) (Edit, bool) {
	c, from, to := d.blocks(start, end)
	for i := range c.parts {
		p := &c.parts[i]
		if !p.kind.IsText() || len(p.items) == 0 {
			continue
		}
		items := slices.Clone(p.items)
		changed := false
		start, end := d.Span(from, to, c.first+i)
		for index := start; index < end; index++ {
			it := &items[index]
			if style == markup.Code && (!it.IsText() || it.Text == "`") {
				continue
			}
			old := *it
			it.Style &^= style
			if on {
				it.Style |= style
				if style == markup.Super || style == markup.Sub {
					it.Style &^= markup.Super | markup.Sub ^ style
				}
			}
			if style == markup.Link {
				it.URL = url
			}
			changed = changed || !sameItem(old, *it)
		}
		if changed {
			*p = p.with(items)
		}
	}
	edit, ok := d.apply(c)
	return edit, ok && edit.Changes()
}

// InsertFormula replaces the selection with a formula, given with its dollar signs. A formula
// for an own line becomes a block.
func (d *Doc) InsertFormula(start, end int, source string, display bool) (Edit, bool) {
	from, to := d.PosAt(min(start, end)), d.PosAt(max(start, end))
	if b := &d.Blocks[from.Block]; b.Kind.IsCode() && from.Block == to.Block {
		return d.codeEdit(from.Block, b.Start+from.Index, b.Start+to.Index, source, b.Start+from.Index+len([]rune(source)))
	}
	inline := part{kind: Paragraph, old: -1, items: []Item{{Kind: markup.InlineMath, Text: source, source: source}}}
	if display {
		if b := &d.Blocks[from.Block]; b.Element == nil && (b.Kind == Paragraph || !b.Kind.IsText() || b.Kind == Empty) {
			if edit, ok := d.apply(d.splice(from, to, []part{{kind: Math, source: source, old: -1}})); ok {
				return edit, true
			}
		}
	} else if style, url := d.StyleAt(start); from == to {
		inline.items[0].Style, inline.items[0].URL = style&^markup.Code, url
	}
	if d.SelectedCells(from, to) {
		return d.clear(from, to, inline.items)
	}
	return d.apply(d.splice(from, to, []part{inline}))
}

// Paste replaces the selection with text. It is Typst code, unless it is not valid.
func (d *Doc) Paste(start, end int, text string) (Edit, bool) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	from, to := d.PosAt(min(start, end)), d.PosAt(max(start, end))
	if b := &d.Blocks[from.Block]; b.Kind.IsCode() && from.Block == to.Block {
		return d.codeEdit(from.Block, b.Start+from.Index, b.Start+to.Index, text, b.Start+from.Index+len([]rune(text)))
	}
	if edit, ok := d.pasteTable(from, to, text); ok {
		return edit, true
	}
	if strings.TrimSpace(text) == "" {
		text = " "
	}

	var parts []part
	pasted := New([]rune(text))
	isCode := func(source string) bool {
		return strings.HasPrefix(source, "#") || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "```")
	}
	for i := range pasted.Blocks {
		p := pasted.part(i)
		if b := &pasted.Blocks[i]; b.Element != nil {
			if i > b.Element.First {
				continue
			}
			p = part{kind: Source, source: pasted.Text(b.Element.Start, b.Element.End)}
		}
		if p.kind == Source && !isCode(p.source) {
			parts = nil
			break
		}
		if p.kind != Empty {
			p.keep, p.old = false, -1
			parts = append(parts, p)
		}
	}
	if parts == nil {
		for paragraph := range strings.SplitSeq(text, "\n\n") {
			if items := newItems(strings.Trim(paragraph, "\n"), 0, ""); len(items) > 0 {
				parts = append(parts, part{kind: Paragraph, old: -1, items: items})
			}
		}
	} else if first := &parts[0]; strings.HasPrefix(text, " ") && first.kind == Paragraph {
		first.items = slices.Insert(first.items, 0, newItems(" ", 0, "")...) // It separates words.
	}
	if len(parts) == 0 {
		return Edit{}, false
	}
	if d.Blocks[from.Block].Element != nil && d.Blocks[from.Block].Element == d.Blocks[to.Block].Element {
		items := joinParts(parts)
		if from.Block != to.Block {
			return d.clear(from, to, items)
		}
		parts = []part{{kind: Paragraph, old: -1, items: items}}
	} else if slices.ContainsFunc(pasted.Blocks, func(b Block) bool { return b.Element != nil }) {
		return d.pasteElements(from, to, parts)
	}
	return d.apply(d.splice(from, to, parts))
}

// joinParts returns the content of blocks for a place which can only contain one paragraph.
func joinParts(parts []part) []Item {
	var items []Item
	for _, p := range parts {
		if len(items) > 0 {
			items = append(items, Item{Kind: markup.LineBreak, Text: "\n"})
		}
		switch p.kind {
		case Math:
			items = append(items, Item{Kind: markup.InlineMath, Text: p.source, source: p.source})
		case Source:
			items = append(items, newItems(strings.TrimSpace(p.source), 0, "")...)
		default:
			items = append(items, p.items...)
		}
	}
	return items
}
