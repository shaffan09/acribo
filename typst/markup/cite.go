package markup

import (
	"slices"
	"strconv"
	"strings"
)

// Change is a replacement of the source code between two offsets.
type Change struct {
	Start, End int
	Text       string
}

// Apply returns the source code after the change.
func (c Change) Apply(src []rune) []rune {
	return slices.Concat(src[:c.Start], []rune(c.Text), src[c.End:])
}

// Difference returns the smallest replacement which turns one text into another.
func Difference(from, to []rune) Change {
	start := 0
	for start < len(from) && start < len(to) && from[start] == to[start] {
		start++
	}
	end, last := len(from), len(to)
	for end > start && last > start && from[end-1] == to[last-1] {
		end--
		last--
	}
	return Change{Start: start, End: end, Text: string(to[start:last])}
}

// Citation refers to an entry of the bibliography. References to other labels look the same.
type Citation struct {
	Start, End int
	Key        string
	// Form is empty, prose, full, author or year.
	Form string
	// Supplement is the source code of the text after it, like a page.
	Supplement string
	// KeyStart and KeyEnd are the offsets of the key in the source code.
	KeyStart, KeyEnd int
	// HasOther is set if there are arguments which are not known.
	HasOther bool
}

// Forms are the values of Citation.Form.
var Forms = []string{"", "prose", "author", "year", "full"}

// Citations returns all citations and references of a document, also the ones inside of code.
func Citations(src []rune) []Citation {
	var list []Citation
	p := &parser{scanner: scanner{src: src}, keep: -1}
	scanner{src: src, onCall: func(c call) {
		if found, ok := p.citation(c); ok {
			list = append(list, found)
		}
	}}.markup(0, false, nil)
	slices.SortFunc(list, func(a, b Citation) int { return a.Start - b.Start })
	return list
}

// CitationAt returns the citation which contains the offset.
func CitationAt(src []rune, offset int) (Citation, bool) {
	var found Citation
	ok := false
	for _, c := range Citations(src) {
		if c.Start <= offset && offset <= c.End {
			found, ok = c, true // An inner one is after the outer one.
		}
	}
	return found, ok
}

// ParseCitation parses the source code of a single citation. It fails if it has arguments which
// are not known.
func ParseCitation(source string) (Citation, bool) {
	list := Citations([]rune(source))
	if len(list) == 0 || list[0].Start != 0 || list[0].HasOther {
		return Citation{}, false
	}
	return list[0], list[0].End == len([]rune(strings.TrimSuffix(source, ";")))
}

func (p *parser) citation(c call) (Citation, bool) {
	result := Citation{Start: c.start, End: c.end}
	switch c.name {
	case "@":
		result.KeyStart, result.KeyEnd = c.start+1, c.open
		result.Key = string(p.src[c.start+1 : c.open])
		if c.end > c.open {
			result.Supplement = string(p.src[c.open+1 : c.end-1])
		}
		return result, true
	case "cite":
	default:
		return result, false
	}
	args, _, ok := p.args(c.open)
	if !ok {
		return result, false
	}
	for _, a := range args {
		value := p.value(a)
		switch a.Name {
		case "":
			result.KeyStart, result.KeyEnd = a.ValueStart+1, a.End-1
			if text, ok := strings.CutPrefix(value, "label("); ok {
				text, ok = strings.CutSuffix(text, ")")
				key, err := strconv.Unquote(strings.TrimSpace(text))
				if !ok || err != nil || result.Key != "" {
					return result, false
				}
				result.Key = key
				result.KeyStart, result.KeyEnd = a.ValueStart+len("label(\""), a.End-len("\")")
				continue
			}
			if p.label(a.ValueStart) != a.End || result.Key != "" {
				return result, false
			}
			result.Key = value[1 : len(value)-1]
		case "form":
			form, err := strconv.Unquote(value)
			if form == "normal" {
				form = ""
			}
			if err != nil || !slices.Contains(Forms, form) {
				result.HasOther = true
				continue
			}
			result.Form = form
		case "supplement":
			if !strings.HasPrefix(value, "[") || p.group(a.ValueStart, nil) != a.End {
				result.HasOther = true
				continue
			}
			result.Supplement = value[1 : len(value)-1]
		default:
			result.HasOther = true
		}
	}
	return result, result.Key != ""
}

// isPlain reports whether a key can be written after an @.
func isPlain(key string) bool {
	src := []rune("@" + key)
	return len(src) > 1 && isWord(src[1]) && scanner{src: src}.referenceName(0) == len(src)
}

// content returns text as the content of square brackets. Markup is kept if it is valid.
func content(text string) string {
	text = "[" + strings.TrimSpace(text) + "]"
	src := []rune(text)
	if (scanner{src: src}).group(0, nil) == len(src) && !strings.Contains(text, "//") && !strings.Contains(text, "/*") {
		return text
	}
	var out strings.Builder
	for _, r := range src[1 : len(src)-1] {
		if strings.ContainsRune("\\[]#$*_`<>@/", r) {
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return "[" + out.String() + "]"
}

// Sources returns the possible source codes, the best one first. The other ones are needed if
// the text after the citation would become a part of it.
func (c Citation) Sources() []string {
	args := "<" + c.Key + ">"
	if src := []rune(args); (&parser{scanner: scanner{src: src}}).label(0) != len(src) {
		args = "label(" + strconv.Quote(c.Key) + ")"
	}
	at := "@" + c.Key
	if c.Form != "" {
		args += `, form: "` + c.Form + `"`
	}
	if strings.TrimSpace(c.Supplement) != "" {
		text := content(c.Supplement)
		args += ", supplement: " + text
		at += text
	}
	call := "#cite(" + args + ")"
	if c.Form == "" && isPlain(c.Key) {
		return []string{at, call, call + ";"}
	}
	return []string{call, call + ";"}
}

// SourceAt returns the source code for the place between two offsets of a document.
func (c Citation) SourceAt(src []rune, start, end int) string {
	sources := c.Sources()
	for _, source := range sources {
		next := slices.Concat(src[:start], []rune(source), src[end:])
		size := start + len([]rune(source))
		if source[0] == '#' {
			if codeEnd, _ := (scanner{src: next}).code(start, nil); codeEnd == size {
				return source
			}
		} else if nameEnd := (scanner{src: next}).referenceName(start); nameEnd == size && next[min(size, len(next)-1)] != '[' || nameEnd < size && next[nameEnd] == '[' {
			return source
		}
	}
	return sources[len(sources)-1]
}

// Bibliography is a call which displays the list of references.
type Bibliography struct {
	Start, End int
	// Paths are the files. They are relative to the document, or to the project if they start
	// with a slash.
	Paths []string
	// Style is the name of a style or a file. It is empty for the default one.
	Style string

	paths, style Arg
	open         int
}

// bibliography parses a call. It fails if a file or an argument is not known.
func (p *parser) bibliography(c call) (Bibliography, bool) {
	b := Bibliography{Start: c.start, End: c.end, open: c.open}
	args, end, ok := p.args(c.open)
	if !ok || end != c.end {
		return b, false
	}
	for _, a := range args {
		switch a.Name {
		case "":
			values, ok := p.array(a)
			if !ok || b.Paths != nil {
				return b, false
			}
			for _, value := range values {
				path, err := strconv.Unquote(value)
				if err != nil || path == "" {
					return b, false
				}
				b.Paths = append(b.Paths, path)
			}
			b.paths = a
		case "style":
			style, err := strconv.Unquote(p.value(a))
			if err != nil {
				return b, false
			}
			b.Style, b.style = style, a
		case "title", "full":
		default:
			return b, false
		}
	}
	return b, true
}

// bibliographies returns the calls with files, and the ones of set rules.
func bibliographies(src []rune) (calls, rules []Bibliography) {
	p := &parser{scanner: scanner{src: src}, keep: -1}
	scanner{src: src, onCall: func(c call) {
		if c.name != "bibliography" {
			return
		}
		if b, ok := p.bibliography(c); ok && b.Paths != nil {
			calls = append(calls, b)
		} else if ok {
			rules = append(rules, b)
		}
	}}.markup(0, false, nil)
	return calls, rules
}

// FindBibliography returns the list of references of a document. The style can also be the one
// of a set rule.
func FindBibliography(src []rune) (Bibliography, bool) {
	calls, rules := bibliographies(src)
	if len(calls) == 0 {
		return Bibliography{}, false
	}
	b := calls[0]
	for _, rule := range rules {
		if b.style.End == 0 && rule.style.End != 0 {
			b.Style = rule.Style
		}
	}
	return b, true
}

// SetBibliographyStyle changes the style of the list of references.
func SetBibliographyStyle(src []rune, style string) (Change, bool) {
	calls, rules := bibliographies(src)
	if len(calls) == 0 {
		return Change{}, false
	}
	value := strconv.Quote(style)
	b := calls[0]
	if b.style.End == 0 {
		for _, rule := range rules {
			if rule.style.End != 0 {
				b.style = rule.style
			}
		}
	}
	if b.style.End != 0 {
		return Change{b.style.ValueStart, b.style.End, value}, true
	}
	return Change{b.paths.End, b.paths.End, ", style: " + value}, true
}

// AddBibliographyFile adds a file to the list of references.
func AddBibliographyFile(src []rune, path string) (Change, bool) {
	calls, _ := bibliographies(src)
	if len(calls) == 0 || slices.Contains(calls[0].Paths, path) {
		return Change{}, false
	}
	b := calls[0]
	values := make([]string, 0, len(b.Paths)+1)
	for _, p := range append(slices.Clone(b.Paths), path) {
		values = append(values, strconv.Quote(p))
	}
	return Change{b.paths.Start, b.paths.End, "(" + strings.Join(values, ", ") + ")"}, true
}

// InsertBibliography adds a list of references at the end of a document.
func InsertBibliography(src []rune, path, style string) Change {
	end := len(src)
	for end > 0 && strings.ContainsRune(" \t\r\n", src[end-1]) {
		end--
	}
	text := "#bibliography(" + strconv.Quote(path)
	if style != "" {
		text += ", style: " + strconv.Quote(style)
	}
	text += ")\n"
	if end > 0 {
		text = "\n\n" + text
	}
	return Change{end, len(src), text}
}

// RenameCitations changes the key of all citations with it. It returns their number.
func RenameCitations(src []rune, old, key string) (Change, int) {
	isLabel := func(key string) bool {
		label := []rune("<" + key + ">")
		return (&parser{scanner: scanner{src: label}}).label(0) == len(label)
	}
	count, start, at := 0, 0, 0
	var text strings.Builder
	for _, c := range Citations(src) {
		if c.Key != old || c.Start < at && count > 0 {
			continue
		}
		from, to, source := c.KeyStart, c.KeyEnd, key
		isAt := src[c.Start] == '@'
		if isAt && !isPlain(key) || !isAt && !isLabel(key) && src[c.KeyStart-1] == '<' {
			from, to = c.KeyStart-1, c.KeyEnd+1
			source = "label(" + strconv.Quote(key) + ")"
			if isAt {
				c.Key = key
				from, to, source = c.Start, c.End, c.SourceAt(src, c.Start, c.End)
			}
		}
		if count == 0 {
			start, at = from, from
		}
		text.WriteString(string(src[at:from]) + source)
		at = to
		count++
	}
	return Change{start, at, text.String()}, count
}
