package markup

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Note is a comment for the people who work on the document. It is stored as a comment of Typst
// like /* @note(author, date): text */, so that it is never a part of the result. Comments which
// start with TODO or FIXME are notes too.
type Note struct {
	Start, End   int
	Author, Date string
	Text         string
	// Keyword is TODO or FIXME, or empty.
	Keyword string
	// Line is set for a comment which starts with //.
	Line bool
	// Context is the source code before it in the same line.
	Context string
}

var (
	notePattern = regexp.MustCompile(`(?s)^/\*\s*@note(?:\(([^()\n]*)\))?:\s*(.*?)\s*\*/$`)
	todoPattern = regexp.MustCompile(`(?s)^(?://+|/\*+)\s*(TODO|FIXME)\b[:\s]*(.*)$`)
	datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	addressEnd  = regexp.MustCompile(`https?://\S*$`)
)

const maxContext = 60

// Notes returns the notes of a document in their order.
func Notes(src []rune) []Note {
	var list []Note
	scanner{src: src, onComment: func(start, end int) {
		if n, ok := parseNote(string(src[start:end])); ok {
			n.Start, n.End = start, end
			n.Context = contextOf(src, start)
			list = append(list, n)
		}
	}}.markup(0, false, nil)
	slices.SortFunc(list, func(a, b Note) int { return a.Start - b.Start })
	return slices.CompactFunc(list, func(a, b Note) bool { return a.Start == b.Start })
}

// NoteAt returns the note which contains the offset.
func NoteAt(src []rune, offset int) (Note, bool) {
	for _, n := range Notes(src) {
		if n.Start < offset && offset < n.End {
			return n, true
		}
	}
	return Note{}, false
}

// IsNote reports whether the source code of a comment is a note.
func IsNote(source string) bool {
	_, ok := parseNote(source)
	return ok
}

func parseNote(source string) (Note, bool) {
	if m := notePattern.FindStringSubmatch(source); m != nil {
		n := Note{Text: unescapeComment(m[2])}
		// The date is the last value. Both can be missing.
		n.Author = strings.TrimSpace(m[1])
		at := strings.LastIndex(n.Author, ",")
		if date := strings.TrimSpace(n.Author[at+1:]); datePattern.MatchString(date) {
			n.Author, n.Date = strings.TrimSpace(n.Author[:max(at, 0)]), date
		}
		return n, true
	}
	m := todoPattern.FindStringSubmatch(source)
	if m == nil {
		return Note{}, false
	}
	n := Note{Keyword: m[1], Text: m[2], Line: strings.HasPrefix(source, "//")}
	if !n.Line {
		n.Text = unescapeComment(strings.TrimRight(strings.TrimSuffix(n.Text, "*/"), "* \t\r\n"))
	}
	n.Text = strings.TrimSpace(n.Text)
	return n, true
}

func contextOf(src []rune, end int) string {
	start := end
	for start > 0 && src[start-1] != '\n' {
		start--
	}
	text := []rune(strings.TrimSpace(string(src[start:end])))
	if len(text) <= maxContext {
		return string(text)
	}
	text = text[len(text)-maxContext:]
	if at := slices.Index(text, ' '); at >= 0 {
		text = text[at+1:]
	}
	return "… " + string(text)
}

// Source returns the source code of the note. Line breaks become spaces.
func (n Note) Source() string {
	text := strings.Join(strings.Fields(n.Text), " ")
	if n.Line {
		return "// " + n.Keyword + ": " + text
	}
	text = escapeComment(text)
	if n.Keyword != "" {
		return "/* " + n.Keyword + ": " + text + " */"
	}
	// The author must not end the brackets or the comment.
	author := strings.Join(strings.FieldsFunc(n.Author, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("()/*", r) }), " ")
	details := strings.Join(slices.DeleteFunc([]string{author, n.Date}, func(s string) bool { return s == "" }), ", ")
	if details != "" {
		details = "(" + details + ")"
	}
	return "/* @note" + details + ": " + text + " */"
}

// escapeComment adds a backslash between the characters which would start or end a comment.
func escapeComment(text string) string {
	return mapDelimiters(text, func(slashes int) int { return slashes + 1 })
}

func unescapeComment(text string) string {
	return mapDelimiters(text, func(slashes int) int { return max(slashes-1, 0) })
}

// mapDelimiters changes the number of backslashes between a star and a slash.
func mapDelimiters(text string, count func(slashes int) int) string {
	var out strings.Builder
	runes := []rune(text)
	for i := 0; i < len(runes); {
		out.WriteRune(runes[i])
		if runes[i] != '*' && runes[i] != '/' {
			i++
			continue
		}
		next := i + 1
		for next < len(runes) && runes[next] == '\\' {
			next++
		}
		slashes := next - i - 1
		if next < len(runes) && (runes[next] == '*' || runes[next] == '/') && runes[next] != runes[i] {
			slashes = count(slashes)
		}
		out.WriteString(strings.Repeat(`\`, slashes))
		i = next
	}
	return out.String()
}

// InsertNote returns the change which inserts a note after the text between two offsets, or after
// the word if they are the same. It fails if the note would not be a comment there, or if it had
// an effect on the text.
func InsertNote(src []rune, start, end int, n Note) (Change, bool) {
	if start < 0 || start > end || end > len(src) {
		return Change{}, false
	}
	for end > start && unicode.IsSpace(src[end-1]) {
		end--
	}
	doc := Parse(src)
	if start == end {
		if end = noteOffset(doc, end); end < 0 {
			return Change{}, false
		}
	}
	places := []int{end, end - 1} // It can't follow a star or a slash.
	line := string(src[scanner{src: src}.lineStart(end):end])
	if address := addressEnd.FindString(line); address != "" {
		places = []int{end - len([]rune(address))} // It would be a part of the address.
	}
	for _, at := range places {
		if at < 0 || at < end && end-at == 1 && src[at] != '*' && src[at] != '/' {
			continue
		}
		c := Change{Start: at, End: at, Text: n.Source()}
		if isHidden(doc, c.Apply(src), at) {
			return c, true
		}
	}
	return Change{}, false
}

// noteOffset returns the place for a note at the caret, or -1.
func noteOffset(doc *Document, at int) int {
	index := slices.IndexFunc(doc.Blocks, func(b Block) bool { return at < b.End || b.End == len(doc.Src) })
	if index < 0 {
		return -1
	}
	if doc.Blocks[index].Kind == Blank {
		if index == 0 {
			return -1
		}
		return doc.Blocks[index-1].ContentEnd
	}
	s := scanner{src: doc.Src}
	if strings.TrimSpace(string(doc.Src[s.lineStart(at):at])) == "" || at < doc.Blocks[index].ContentStart {
		// A comment before the text could change its meaning.
		at = s.lineEnd(at)
		for at > 0 && (doc.Src[at-1] == ' ' || doc.Src[at-1] == '\t' || doc.Src[at-1] == '\r') {
			at--
		}
		return at
	}
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }
	if isWord(s.char(at - 1)) {
		for isWord(s.char(at)) {
			at++
		}
	}
	return at
}

func (s scanner) lineStart(pos int) int {
	for pos > 0 && s.src[pos-1] != '\n' {
		pos--
	}
	return pos
}

// isHidden reports whether the new source code only has another note at an offset.
func isHidden(doc *Document, src []rune, at int) bool {
	old, notes := Notes(doc.Src), Notes(src)
	if len(notes) != len(old)+1 || !slices.ContainsFunc(notes, func(n Note) bool { return n.Start == at }) {
		return false
	}
	if len(Equations(src)) != len(Equations(doc.Src)) || len(Citations(src)) != len(Citations(doc.Src)) {
		return false
	}
	return slices.EqualFunc(doc.Blocks, Parse(src).Blocks, func(a, b Block) bool {
		if a.Kind != b.Kind || a.Level != b.Level || (a.Element == nil) != (b.Element == nil) {
			return false
		}
		return a.Element == nil || len(a.Element.Parts) == len(b.Element.Parts)
	})
}

// FindNote returns the note with a source code which is closest to an offset.
func FindNote(src []rune, source string, offset int) (Note, bool) {
	best, found := Note{}, false
	distance := func(n Note) int { return max(n.Start-offset, offset-n.Start) }
	for _, n := range Notes(src) {
		if string(src[n.Start:n.End]) == source && (!found || distance(n) < distance(best)) {
			best, found = n, true
		}
	}
	return best, found
}

// Remove returns the change which removes the note. If it is alone in its lines, they are removed
// too.
func (n Note) Remove(src []rune) Change {
	s := scanner{src: src}
	start, end := s.lineStart(n.Start), s.lineEnd(n.End)
	before, after := strings.TrimSpace(string(src[start:n.Start])), strings.TrimSpace(string(src[n.End:end]))
	switch {
	case before == "" && after == "":
		if end < len(src) {
			end++
		} else if start > 0 {
			start--
		}
		return Change{Start: start, End: end}
	case after == "" && n.Line:
		start = n.Start
		for src[start-1] == ' ' || src[start-1] == '\t' {
			start--
		}
		return Change{Start: start, End: n.End}
	}
	return Change{Start: n.Start, End: n.End}
}
