// Package bibtex reads and edits bibliographies.
//
// It accepts the same files as Typst, which can't use a file with a single broken entry.
// The source code of a BibTeX file is never changed by parsing it. An edit is a replacement of
// the smallest part which is needed, so that everything else stays as it was written. All
// offsets are in runes.
package bibtex

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// File is a parsed BibTeX file.
type File struct {
	Src     []rune
	Entries []Entry
	// Broken are the offsets of entries which can't be read.
	Broken []int

	strings map[string]string
}

// Entry is a reference. The offsets include the @ and the closing bracket.
type Entry struct {
	Type, Key          string
	Start, End         int
	TypeStart, TypeEnd int
	KeyStart, KeyEnd   int
	Fields             []Field
}

// Field is a value of an entry.
type Field struct {
	// Name is in lower case.
	Name string
	// Value is the content without its delimiters. Abbreviations are replaced.
	Value      string
	Start, End int
	ValueStart int
	// Invalid is set if Typst can't read the value, for example an unknown abbreviation.
	Invalid bool
}

// Get returns the value of the first field which is not empty.
func (e *Entry) Get(names ...string) string {
	for _, name := range names {
		if f := e.field(name); f != nil && strings.TrimSpace(f.Value) != "" {
			return f.Value
		}
	}
	return ""
}

func (e *Entry) field(name string) *Field {
	for i := range e.Fields {
		if e.Fields[i].Name == name {
			return &e.Fields[i]
		}
	}
	return nil
}

var months = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}

type parser struct {
	src  []rune
	pos  int
	file *File
}

// Parse reads all entries. Text between them is ignored.
func Parse(src []rune) *File {
	f := &File{Src: src, strings: map[string]string{}}
	p := parser{src: src, file: f}
	for p.pos < len(src) {
		if src[p.pos] == '%' {
			p.skipLine()
			continue
		}
		if src[p.pos] != '@' {
			p.pos++
			continue
		}
		start := p.pos
		if !p.entry() {
			f.Broken = append(f.Broken, start)
			// A missing bracket must not hide the following entries.
			p.pos = p.nextEntry(start + 1)
		}
	}
	return f
}

// nextEntry returns the start of the next line with an @ at its start.
func (p *parser) nextEntry(pos int) int {
	lineStart := false
	for ; pos < len(p.src); pos++ {
		switch c := p.src[pos]; {
		case c == '\n':
			lineStart = true
		case c == '@' && lineStart:
			return pos
		case !unicode.IsSpace(c):
			lineStart = false
		}
	}
	return pos
}

func (p *parser) char() rune {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *parser) skipLine() {
	for p.pos < len(p.src) && p.src[p.pos] != '\n' {
		p.pos++
	}
}

// skipSpace skips space and comments.
func (p *parser) skipSpace() {
	for p.pos < len(p.src) {
		switch c := p.src[p.pos]; {
		case c == '%':
			p.skipLine()
		case unicode.IsSpace(c):
			p.pos++
		default:
			return
		}
	}
}

func isKeyRune(r rune) bool {
	return r != 0 && !unicode.IsSpace(r) && !strings.ContainsRune(`{}(),="#%\`, r)
}

func (p *parser) name() string {
	start := p.pos
	for isKeyRune(p.char()) && p.char() != '@' {
		p.pos++
	}
	return string(p.src[start:p.pos])
}

func (p *parser) entry() bool {
	e := Entry{Start: p.pos}
	p.pos++
	p.skipSpace()
	e.TypeStart = p.pos
	e.Type = p.name()
	e.TypeEnd = p.pos
	p.skipSpace()
	if e.Type == "" || p.char() != '{' {
		return false
	}
	switch strings.ToLower(e.Type) {
	case "comment", "preamble":
		return p.skipGroup()
	case "string":
		p.pos++
		field, ok := p.field()
		if !ok {
			return false
		}
		p.file.strings[field.Name] = field.Value
		if p.skipSpace(); p.char() == ',' {
			p.pos++
			p.skipSpace()
		}
		p.pos++
		return p.pos <= len(p.src) && p.src[p.pos-1] == '}'
	}

	p.pos++
	p.skipSpace()
	e.KeyStart = p.pos
	for isKeyRune(p.char()) {
		p.pos++
	}
	e.KeyEnd = p.pos
	e.Key = string(p.src[e.KeyStart:e.KeyEnd])
	if p.skipSpace(); p.char() != ',' {
		return false
	}
	p.pos++
	for {
		p.skipSpace()
		if p.char() != '}' {
			field, ok := p.field()
			if !ok {
				return false
			}
			e.Fields = append(e.Fields, field)
			if p.skipSpace(); p.char() == ',' {
				p.pos++
				continue
			}
		}
		if p.char() != '}' {
			return false
		}
		p.pos++
		e.End = p.pos
		p.file.Entries = append(p.file.Entries, e)
		return true
	}
}

// skipGroup skips a group in brackets.
func (p *parser) skipGroup() bool {
	depth := 0
	for p.pos++; p.pos < len(p.src); p.pos++ {
		switch c := p.src[p.pos]; {
		case c == '}' && depth == 0:
			p.pos++
			return true
		case c == '{':
			depth++
		case c == '}':
			depth--
		}
	}
	return false
}

func (p *parser) field() (Field, bool) {
	p.skipSpace()
	f := Field{Start: p.pos}
	f.Name = strings.ToLower(p.name())
	p.skipSpace()
	if f.Name == "" || p.char() != '=' {
		return f, false
	}
	p.pos++
	p.skipSpace()
	f.ValueStart = p.pos
	var value strings.Builder
	for {
		text, known, ok := p.value()
		if !ok {
			return f, false
		}
		f.Invalid = f.Invalid || !known
		value.WriteString(text)
		f.End = p.pos
		p.skipSpace()
		if p.char() != '#' {
			break
		}
		p.pos++
		p.skipSpace()
	}
	f.Value = value.String()
	f.Invalid = f.Invalid || !IsValidValue(f.Name, f.Value)
	p.pos = f.End
	return f, true
}

var yearStart = regexp.MustCompile(`^\s*-?\d{1,4}(\D|$)`)

// IsValidValue reports whether Typst can read a value.
func IsValidValue(name, value string) bool {
	if name == "year" && !yearStart.MatchString(value) {
		return false
	}
	return strings.Count(strings.ReplaceAll(value, `\$`, ""), "$")%2 == 0
}

// value reads a part of a value: text in brackets or quotes, a number or an abbreviation, which
// may be unknown.
func (p *parser) value() (text string, known, ok bool) {
	start := p.pos
	switch open := p.char(); open {
	case '{', '"':
		depth := 0
		for p.pos++; p.pos < len(p.src); p.pos++ {
			switch c := p.src[p.pos]; {
			case c == '\\':
				p.pos++ // The next character is not a delimiter.
			case depth == 0 && (open == '{' && c == '}' || open == '"' && c == '"'):
				p.pos++
				return string(p.src[start+1 : p.pos-1]), true, true
			case c == '{':
				depth++
			case c == '}':
				if depth--; depth < 0 {
					return "", false, false
				}
			}
		}
		return "", false, false
	}
	name := p.name()
	if value, ok := p.file.strings[strings.ToLower(name)]; ok {
		return value, true, true
	}
	isNumber := strings.Trim(name, "0123456789") == ""
	return name, isNumber || slices.Contains(months, strings.ToLower(name)), name != ""
}

// IsBalanced reports whether a value can be written in brackets.
func IsBalanced(value string) bool {
	depth := 0
	runes := []rune(value)
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '\\':
			if i++; i == len(runes) {
				return false // It would escape the closing bracket.
			}
		case '{':
			depth++
		case '}':
			if depth--; depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

// IsValidKey reports whether a key can be used in a BibTeX file.
func IsValidKey(key string) bool {
	return key != "" && !strings.ContainsFunc(key, func(r rune) bool { return !isKeyRune(r) || strings.ContainsRune("@~'<>[]", r) })
}

// Find returns the index of the first entry with a key, or -1.
func (f *File) Find(key string) int {
	return slices.IndexFunc(f.Entries, func(e Entry) bool { return e.Key == key })
}
