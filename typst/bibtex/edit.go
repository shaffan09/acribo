package bibtex

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Edit is a change of the source code. The text between Start and End is replaced.
type Edit struct {
	Start, End int
	Text       string
}

// Changes reports whether the text is changed.
func (e Edit) Changes() bool { return e.Start != e.End || e.Text != "" }

// Apply returns the source code after the edit.
func (e Edit) Apply(src []rune) []rune {
	return slices.Concat(src[:e.Start], []rune(e.Text), src[e.End:])
}

// Shorten limits the edit to the text which is really changed, so that typed characters are
// undone together.
func (e Edit) Shorten(src []rune) Edit {
	text := []rune(e.Text)
	for len(text) > 0 && e.Start < e.End && text[0] == src[e.Start] {
		text = text[1:]
		e.Start++
	}
	for len(text) > 0 && e.Start < e.End && text[len(text)-1] == src[e.End-1] {
		text = text[:len(text)-1]
		e.End--
	}
	e.Text = string(text)
	return e
}

// Value is the name and the content of a field.
type Value struct{ Name, Text string }

// quoted returns the source code of a value.
func quoted(name, value string, quotes bool) string {
	if name == "month" && slices.Contains(months, strings.ToLower(value)) {
		return strings.ToLower(value)
	}
	if quotes && !strings.Contains(value, `"`) {
		return `"` + value + `"`
	}
	return "{" + value + "}"
}

// clean removes line breaks at the ends, and spaces which have no meaning.
func clean(value string) string { return strings.TrimSpace(strings.ReplaceAll(value, "\r", "")) }

// SetField changes a field, or adds it. It is removed if the value is empty. It fails if the
// brackets in the value are not balanced.
func (f *File) SetField(entry int, name, value string) (Edit, bool) {
	e := &f.Entries[entry]
	name, value = strings.ToLower(strings.TrimSpace(name)), clean(value)
	if !IsBalanced(value) || name == "" || strings.ContainsFunc(name, func(r rune) bool { return !isKeyRune(r) || r == '@' }) {
		return Edit{}, false
	}
	old := e.field(name)
	switch {
	case value == "" && old == nil:
		return Edit{Start: e.End, End: e.End}, true
	case value == "":
		return f.removeField(entry, name), true
	case old != nil && clean(old.Value) == value:
		return Edit{Start: old.End, End: old.End}, true
	case old != nil:
		return Edit{Start: old.ValueStart, End: old.End, Text: quoted(name, value, f.Src[old.ValueStart] == '"')}, true
	}

	if len(e.Fields) == 0 {
		at, comma := f.afterComma(e.KeyEnd)
		text := "\n  " + name + " = " + quoted(name, value, false) + ","
		if !comma {
			text = "," + text
		}
		if at < len(f.Src) && !unicode.IsSpace(f.Src[at]) {
			text += "\n"
		}
		return Edit{Start: at, End: at, Text: text}, true
	}
	last := e.Fields[len(e.Fields)-1]
	assign := f.assign(e, name)
	text := f.separator(last.Start) + name + assign + quoted(name, value, f.Src[last.ValueStart] == '"')
	if at, comma := f.afterComma(last.End); comma {
		return Edit{Start: at, End: at, Text: text + ","}, true
	}
	return Edit{Start: last.End, End: last.End, Text: "," + text}, true
}

// assign returns the equal sign for a new field with the space around it. It is aligned if the
// other ones are.
func (f *File) assign(e *Entry, name string) string {
	last := e.Fields[len(e.Fields)-1]
	size := func(field Field) int { return len([]rune(field.Name)) }
	left, right, ok := strings.Cut(string(f.Src[last.Start+size(last):last.ValueStart]), "=")
	if !ok || strings.TrimSpace(left+right) != "" || strings.Contains(left+right, "\n") {
		return " = "
	}
	column := size(last) + len(left)
	aligned := false
	for _, field := range e.Fields[:len(e.Fields)-1] {
		source := string(f.Src[field.Start+size(field) : field.ValueStart])
		if strings.IndexByte(source, '=')+size(field) != column {
			aligned = false
			break
		}
		aligned = aligned || size(field) != size(last)
	}
	if aligned {
		left = strings.Repeat(" ", max(column-len([]rune(name)), 1))
	}
	return left + "=" + right
}

// separator returns the space before a field.
func (f *File) separator(start int) string {
	at := start
	for at > 0 && unicode.IsSpace(f.Src[at-1]) {
		at--
	}
	space := string(f.Src[at:start])
	if index := strings.LastIndexByte(space, '\n'); index >= 0 {
		return space[index:]
	}
	return " "
}

// afterComma returns the position after a comma which follows pos, or pos if there is none.
func (f *File) afterComma(pos int) (int, bool) {
	at := pos
	for at < len(f.Src) && unicode.IsSpace(f.Src[at]) {
		at++
	}
	if at < len(f.Src) && f.Src[at] == ',' {
		return at + 1, true
	}
	return pos, false
}

func (f *File) removeField(entry int, name string) Edit {
	e := &f.Entries[entry]
	i := slices.IndexFunc(e.Fields, func(f Field) bool { return f.Name == name })
	switch {
	case i+1 < len(e.Fields):
		return Edit{Start: e.Fields[i].Start, End: e.Fields[i+1].Start}
	case i > 0:
		return Edit{Start: e.Fields[i-1].End, End: e.Fields[i].End}
	}
	start, _ := f.afterComma(e.KeyEnd)
	end, _ := f.afterComma(e.Fields[i].End)
	return Edit{Start: start, End: end}
}

// SetKey changes the key of an entry.
func (f *File) SetKey(entry int, key string) (Edit, bool) {
	if !IsValidKey(key) {
		return Edit{}, false
	}
	e := &f.Entries[entry]
	return Edit{Start: e.KeyStart, End: e.KeyEnd, Text: key}, true
}

// SetType changes the type of an entry.
func (f *File) SetType(entry int, kind string) (Edit, bool) {
	if !IsValidKey(kind) {
		return Edit{}, false
	}
	e := &f.Entries[entry]
	return Edit{Start: e.TypeStart, End: e.TypeEnd, Text: kind}, true
}

// Delete removes an entry with the empty lines after it.
func (f *File) Delete(entry int) Edit {
	start, end := f.Entries[entry].Start, f.Entries[entry].End
	for end < len(f.Src) && unicode.IsSpace(f.Src[end]) {
		end++
	}
	if end == len(f.Src) {
		for start > 0 && unicode.IsSpace(f.Src[start-1]) {
			start--
		}
		if start > 0 {
			return Edit{Start: start, End: end, Text: "\n"}
		}
	}
	return Edit{Start: start, End: end}
}

// Add appends source code after the last entry.
func (f *File) Add(source string) Edit {
	end := len(f.Src)
	start := end
	for start > 0 && unicode.IsSpace(f.Src[start-1]) {
		start--
	}
	text := strings.TrimSpace(source) + "\n"
	if start > 0 {
		text = "\n\n" + text
	}
	return Edit{Start: start, End: end, Text: text}
}

// Format returns the source code of a new entry. Values with brackets which are not balanced
// are left out.
func Format(kind, key string, values []Value) string {
	var out strings.Builder
	out.WriteString("@" + kind + "{" + key + ",\n")
	for _, v := range values {
		if text := clean(v.Text); text != "" && IsBalanced(text) {
			out.WriteString("  " + strings.ToLower(v.Name) + " = " + quoted(v.Name, text, false) + ",\n")
		}
	}
	out.WriteString("}\n")
	return out.String()
}

// Values returns the fields of an entry.
func (e *Entry) Values() []Value {
	values := make([]Value, len(e.Fields))
	for i, f := range e.Fields {
		values[i] = Value{f.Name, f.Value}
	}
	return values
}

// UniqueKey returns a key which is not used yet.
func UniqueKey(key string, used func(string) bool) string {
	if !used(key) {
		return key
	}
	for c := 'a'; c <= 'z'; c++ {
		if next := key + string(c); !used(next) {
			return next
		}
	}
	for i := 2; ; i++ {
		if next := key + "-" + strconv.Itoa(i); !used(next) {
			return next
		}
	}
}
