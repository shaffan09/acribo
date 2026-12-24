package richdoc

import (
	"regexp"
	"slices"
	"strings"

	"acribo/typst/markup"
)

// replacement is a change of the source code. If several of them overlap, for example because
// they remove the same space, the common part belongs to the first one.
type replacement struct {
	start, end int
	text       string
}

// replaceAll returns the edit for several changes.
func (d *Doc) replaceAll(list []replacement) Edit {
	slices.SortStableFunc(list, func(a, b replacement) int { return a.start - b.start })
	start := list[0].start
	var text strings.Builder
	at := start
	for _, r := range list {
		text.WriteString(d.Text(at, max(r.start, at)) + r.text)
		at = max(at, r.end)
	}
	return d.rawEdit(start, at, text.String(), start)
}

// changeElement applies changes of an element, after which it has count blocks. The caret is
// placed at the position returned by caret.
func (d *Doc) changeElement(e *Element, count int, caret func(next *Doc, e *Element) (Pos, bool), list ...replacement) (Edit, bool) {
	if len(list) == 0 {
		return Edit{}, false
	}
	edit := d.replaceAll(list)
	if !d.sameAround(edit.Doc, e.First, e.Last(), count) {
		return Edit{}, false
	}
	next := edit.Doc.Blocks[e.First].Element
	if next == nil || len(next.Parts) != count {
		return Edit{}, false
	}
	at, ok := caret(edit.Doc, next)
	if !ok {
		return Edit{}, false
	}
	edit.Caret = edit.Doc.Offset(at)
	edit.Anchor = edit.Caret
	return edit, true
}

// combined returns the edit which leads to another document in one step.
func (d *Doc) combined(next Edit) Edit {
	e := Edit{Start: 0, End: len(d.Src), Text: string(next.Doc.Src), Caret: next.Caret, Anchor: next.Anchor, Doc: next.Doc}
	d.shorten(&e)
	return e
}

func (d *Doc) newlines(start, end int) int { return strings.Count(d.Text(start, end), "\n") }

// insertSource inserts source code for blocks before or after a block, or replaces it if it
// is empty. It returns the index of the first new block.
func (d *Doc) insertSource(block int, after bool, source string) (edit Edit, first int, ok bool) {
	inserted := New([]rune(source))
	count := len(inserted.Blocks)
	if last := &inserted.Blocks[count-1]; count > 1 && last.Kind == Empty {
		count--
	}
	first, last := block, block-1 // no block is replaced
	start, end := d.outerStart(block), d.outerStart(block)
	prev, next := block-1, block
	switch b := &d.Blocks[block]; {
	case b.Kind == Empty:
		last, next = block, block+1
	case after:
		if b.Element != nil {
			block = b.Element.Last()
		}
		first, last = block+1, block
		start, end = d.outerEnd(block), d.outerEnd(block)
		prev, next = block, block+1
	case b.Element != nil:
		first, last = b.Element.First, b.Element.First-1
		prev, next = b.Element.First-1, b.Element.First
	}
	before, behind := "", ""
	if prev >= 0 {
		before = strings.Repeat("\n", max(2-d.newlines(d.outerEnd(prev), start), 0))
	}
	if next < len(d.Blocks) && d.Blocks[next].Start < len(d.Src) {
		behind = strings.Repeat("\n", max(2-d.newlines(end, d.outerStart(next)), 0))
	} else if d.newlines(end, len(d.Src)) == 0 {
		behind = "\n"
	}
	edit = d.rawEdit(start, end, before+source+behind, start)
	if !d.sameAround(edit.Doc, first, last, count) {
		return Edit{}, 0, false
	}
	return edit, first, true
}

// InsertBlock inserts the source code of an element at the selection, which is replaced. The
// caret is placed in it, or after it if it has no text.
func (d *Doc) InsertBlock(start, end int, source string) (Edit, bool) {
	doc, at := d, start
	if start != end {
		removed, ok := d.Delete(start, end)
		if !ok {
			return Edit{}, false
		}
		doc, at = removed.Doc, removed.Caret
	}
	edit, first, ok := doc.insertSource(doc.PosAt(at).Block, true, source)
	if !ok {
		return Edit{}, false
	}
	next := edit.Doc
	caret := Pos{first, 0}
	if b := &next.Blocks[first]; b.Kind == Object && b.Part.RowSpan == 0 {
		caret = Pos{first, 1}
		if last := b.Element.Last(); last+1 < len(next.Blocks) && len(b.Element.Parts) == 1 {
			caret = Pos{last + 1, 0}
		}
	}
	edit.Caret = next.Offset(caret)
	edit.Anchor = edit.Caret
	return d.combined(edit), true
}

// pasteElements inserts blocks which are not only text.
func (d *Doc) pasteElements(from, to Pos, parts []part) (Edit, bool) {
	var source strings.Builder
	for i, p := range parts {
		if i > 0 {
			source.WriteString(d.gapBetween(parts[i-1], p))
		}
		source.WriteString(p.write(d, writer{escape: true}))
	}
	return d.InsertBlock(d.Offset(from), d.Offset(to), source.String())
}

// AddParagraph adds an empty paragraph before or after a block, or moves to an existing one.
func (d *Doc) AddParagraph(block int, after bool) (Edit, bool) {
	neighbor := block - 1
	if e := d.Blocks[block].Element; e != nil {
		neighbor = e.First - 1
		if after {
			neighbor = e.Last() + 1
		}
	} else if after {
		neighbor = block + 1
	}
	if neighbor >= 0 && neighbor < len(d.Blocks) && d.Blocks[neighbor].Kind == Empty {
		return d.moveTo(Pos{neighbor, 0}, Pos{neighbor, 0}), true
	}
	// There are three empty lines around an empty paragraph, one less at the start or the end.
	at, count, index := d.outerStart(block), 2, neighbor+1
	switch {
	case after && neighbor == len(d.Blocks):
		at, index = d.outerEnd(block), neighbor
		count = 1
	case after:
		at, index = d.outerEnd(block), neighbor
		count = 4 - d.newlines(at, d.outerStart(neighbor))
	case neighbor >= 0:
		count = 4 - d.newlines(d.outerEnd(neighbor), at)
	}
	edit := d.rawEdit(at, at, strings.Repeat("\n", max(count, 1)), at)
	if len(edit.Doc.Blocks) != len(d.Blocks)+1 || edit.Doc.Blocks[index].Kind != Empty {
		return Edit{}, false
	}
	edit.Caret = edit.Doc.Offset(Pos{index, 0})
	edit.Anchor = edit.Caret
	return edit, true
}

// enterPart handles a new line in a part of an element.
func (d *Doc) enterPart(at Pos, offset int) (Edit, bool) {
	b := &d.Blocks[at.Block]
	atEnd := at.Index == d.Len(at.Block)
	switch {
	case b.Kind == Object && b.Part.RowSpan == 0:
		return d.AddParagraph(at.Block, at.Index > 0)
	case b.Kind == Code:
		if b.Part.Kind == markup.CodePart && atEnd && b.End > b.Start && d.Src[b.End-1] == '\n' {
			// An empty line at the end leaves the code.
			edit, ok := d.codeEdit(at.Block, b.End-1, b.End, "", b.End-1)
			if !ok {
				return edit, false
			}
			next, ok := edit.Doc.AddParagraph(at.Block, true)
			if !ok {
				return edit, false
			}
			return d.combined(next), true
		}
		return d.codeLine(at.Block, offset)
	case b.Kind == Caption || b.Kind == Quote && atEnd:
		return d.AddParagraph(at.Block, true)
	case b.Kind == Cell || b.Kind == Quote:
		style, url := d.StyleAt(offset)
		return d.Type(offset, offset, "\n", style, url)
	}
	return Edit{}, false
}

var fenceStart = regexp.MustCompile("^```([\\w+#-]*)$")

// startCode replaces a paragraph with only three backticks with a code block.
func (d *Doc) startCode(at Pos) (Edit, bool) {
	b := &d.Blocks[at.Block]
	if b.Kind != Paragraph || at.Index != d.Len(at.Block) {
		return Edit{}, false
	}
	var text strings.Builder
	for _, it := range d.Items(at.Block) {
		if !it.IsText() {
			return Edit{}, false
		}
		text.WriteString(it.Text)
	}
	match := fenceStart.FindStringSubmatch(text.String())
	if match == nil {
		return Edit{}, false
	}
	return d.replaceBlock(at.Block, "```"+match[1]+"\n\n```", Pos{})
}

// replaceBlock replaces a block with the source code of an element.
func (d *Doc) replaceBlock(block int, source string, caret Pos) (Edit, bool) {
	b := &d.Blocks[block]
	edit := d.rawEdit(b.Start, b.End, source, b.Start)
	next := edit.Doc
	if block >= len(next.Blocks) || next.Blocks[block].Element == nil {
		return Edit{}, false
	}
	e := next.Blocks[block].Element
	if e.First != block || e.Start != b.Start || !d.sameAround(next, block, block, len(e.Parts)) {
		return Edit{}, false
	}
	if b.Kind.IsText() && next.Blocks[block].Kind == Quote && !slices.EqualFunc(d.Items(block), next.Items(block), sameItem) {
		return Edit{}, false
	}
	caret.Block += block
	caret.Index = min(caret.Index, next.Len(caret.Block))
	edit.Caret = next.Offset(caret)
	edit.Anchor = edit.Caret
	return edit, true
}

// ToggleQuote changes the paragraph at an offset to a quote, or a quote to a paragraph.
func (d *Doc) ToggleQuote(offset int) (Edit, bool) {
	at := d.PosAt(offset)
	switch b := &d.Blocks[at.Block]; b.Kind {
	case Empty, Paragraph:
		return d.replaceBlock(at.Block, "#quote(block: true)["+d.Text(b.ContentStart, b.End)+"]", Pos{0, at.Index})
	case Quote:
		if len(b.Element.Parts) > 1 {
			return Edit{}, false // The author would be lost.
		}
		c := change{first: at.Block, last: at.Block, whole: true, raw: []string{d.Source(at.Block)}}
		c.parts = []part{part{kind: Paragraph, old: -1}.with(d.Items(at.Block))}
		c.caret = Pos{0, at.Index}
		c.anchor = c.caret
		return d.apply(c)
	}
	return Edit{}, false
}

// RemoveElement removes the element with a block.
func (d *Doc) RemoveElement(block int) (Edit, bool) {
	e := d.Blocks[block].Element
	if e == nil {
		return Edit{}, false
	}
	return d.apply(change{first: e.First, last: e.Last(), whole: true, parts: []part{{kind: Empty, old: -1}}})
}

// ShowSource displays the element with a block as source code, which can be edited until the
// caret leaves it.
func (d *Doc) ShowSource(block int) (Edit, bool) {
	e := d.Blocks[block].Element
	if e == nil {
		return Edit{}, false
	}
	start := e.Start
	for start > 0 && d.Src[start-1] != '\n' {
		start--
	}
	next := NewWithSource(d.Src, start)
	if at := next.PosAt(e.Start); next.Blocks[at.Block].Kind != Source {
		return Edit{}, false
	}
	return Edit{Caret: e.Start, Anchor: e.Start, Doc: next}, true
}

// ToggleCaption adds a caption to an image, a table or code, or removes it.
func (d *Doc) ToggleCaption(block int) (Edit, bool) {
	e := d.Blocks[block].Element
	if e == nil || e.Kind == markup.QuoteElement || e.Kind == markup.DividerElement || e.Kind == markup.BibliographyElement {
		return Edit{}, false
	}
	index := block - e.First
	toCaption := func(next *Doc, e *Element) (Pos, bool) {
		for i, p := range e.Parts {
			if p.Kind == markup.CaptionPart {
				return Pos{e.First + i, 0}, true
			}
		}
		return Pos{}, false
	}
	count := len(e.Parts)
	switch {
	case e.Caption.End > 0:
		start, end := d.argWithComma(e.Caption.Start, e.Caption.End)
		return d.changeElement(e, count-1, func(next *Doc, e *Element) (Pos, bool) {
			return Pos{e.First + min(index, len(e.Parts)-1), 0}, true
		}, replacement{start, end, ""})
	case e.Figure:
		return d.changeElement(e, count+1, toCaption, replacement{e.BodyEnd, e.BodyEnd, ", caption: []"})
	}
	return d.changeElement(e, count+1, toCaption,
		replacement{e.Start, e.BodyStart, "#figure(\n  "}, replacement{e.BodyEnd, e.BodyEnd, ",\n  caption: [],\n)"})
}

// argWithComma returns the range of an argument with the comma which separates it.
func (d *Doc) argWithComma(start, end int) (int, int) {
	next := end
	for next < len(d.Src) && isSpaceRune(d.Src[next]) {
		next++
	}
	if next < len(d.Src) && d.Src[next] == ',' {
		next++
		comma, newLine := next, false
		for next < len(d.Src) && isSpaceRune(d.Src[next]) {
			newLine = newLine || d.Src[next] == '\n'
			next++
		}
		before := start
		for before > 0 && d.Src[before-1] == ' ' {
			before--
		}
		if newLine && before > 0 && d.Src[before-1] == ',' {
			return before, comma // The next line is kept.
		}
		if d.Src[next] != ')' {
			return start, next
		}
	}
	// It is the last one.
	for start > 0 && isSpaceRune(d.Src[start-1]) {
		start--
	}
	if start > 0 && d.Src[start-1] == ',' {
		start--
	}
	return start, end
}

func isSpaceRune(r rune) bool { return r == ' ' || r == '\n' || r == '\t' || r == '\r' }

// SetWidth changes the width of an image. It is removed if width is empty.
func (d *Doc) SetWidth(block int, width string) (Edit, bool) {
	b := &d.Blocks[block]
	if b.Element == nil || b.Kind != Object || b.Part.Path == "" {
		return Edit{}, false
	}
	stay := func(*Doc, *Element) (Pos, bool) { return Pos{block, 0}, true }
	source := d.Source(block)
	change := replacement{b.End - 1, b.End - 1, ", width: " + width}
	if b.Part.Width != "" {
		at := strings.LastIndex(source, b.Part.Width)
		start := b.Start + len([]rune(source[:at]))
		change = replacement{start, start + len([]rune(b.Part.Width)), width}
		if width == "" {
			name := b.Start + len([]rune(source[:strings.LastIndex(source[:at], "width")]))
			change.start, change.end = d.argWithComma(name, change.end)
		}
	} else if width == "" {
		return Edit{}, false
	} else if strings.HasSuffix(strings.TrimRight(source[:len(source)-1], " \n"), ",") {
		change.text = " width: " + width
	}
	return d.changeElement(b.Element, len(b.Element.Parts), stay, change)
}

// SetLanguage changes the language of a code block.
func (d *Doc) SetLanguage(block int, name string) (Edit, bool) {
	b := &d.Blocks[block]
	if b.Element == nil || b.Element.Kind != markup.CodeElement || !fenceStart.MatchString("```"+name) {
		return Edit{}, false
	}
	e := b.Element
	index := d.PosAt(b.Start).Index
	return d.changeElement(e, len(e.Parts), func(*Doc, *Element) (Pos, bool) { return Pos{block, index}, true },
		replacement{e.NameStart, e.NameStart + len([]rune(e.Name)), name})
}

// ReplaceInline replaces source code in a text, for example of a footnote. The rest of the
// document must not change.
func (d *Doc) ReplaceInline(start, end int, source string) (Edit, bool) {
	block := d.PosAt(start).Block
	if !d.Blocks[block].Kind.IsText() || d.PosAt(end).Block != block {
		return Edit{}, false
	}
	edit := d.Replace(start, end, source)
	if !d.sameAround(edit.Doc, block, block, 1) || !edit.Doc.Blocks[block].Kind.IsText() {
		return Edit{}, false
	}
	if at := edit.Doc.PosAt(start); source != "" && (at.Index >= edit.Doc.Len(block) || edit.Doc.Items(block)[at.Index].source != source) {
		return Edit{}, false
	}
	return edit, true
}
