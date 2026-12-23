// Package symbols contains the names of the symbols which are available in formulas.
package symbols

//go:generate go run ./gen symbols.txt

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/sahilm/fuzzy"
)

//go:embed symbols.txt
var table string

// Symbol is a character with its name in Typst, e.g. "arrow.r.long".
type Symbol struct {
	Name string
	Char string
}

type index struct {
	all    []Symbol
	byName map[string]string
	byChar map[string]string
	// variants are the modifiers and characters of all symbols with the same first name.
	variants map[string][]variant
}

type variant struct {
	modifiers []string
	char      string
}

var load = sync.OnceValue(func() *index {
	idx := &index{
		byName:   make(map[string]string),
		byChar:   make(map[string]string),
		variants: make(map[string][]variant),
	}
	for line := range strings.Lines(table) {
		name, char, ok := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if !ok {
			continue
		}
		idx.all = append(idx.all, Symbol{Name: name, Char: char})
		idx.byName[name] = char
		// The first and shortest name is the most common one.
		plain := Plain(char)
		if old, ok := idx.byChar[plain]; !ok || len(name) < len(old) {
			idx.byChar[plain] = name
		}
		parts := strings.Split(name, ".")
		idx.variants[parts[0]] = append(idx.variants[parts[0]], variant{modifiers: parts[1:], char: char})
	}
	return idx
})

// Plain removes the variation selectors, which only choose between text and emoji style.
func Plain(char string) string {
	return strings.Map(func(r rune) rune {
		if r == '\ufe0e' || r == '\ufe0f' {
			return -1
		}
		return r
	}, char)
}

// All returns all symbols.
func All() []Symbol { return load().all }

// Lookup returns the character of a symbol. Like in Typst, the modifiers can have any
// order, and the variant with the fewest additional modifiers is used.
func Lookup(name string) (char string, ok bool) {
	idx := load()
	if char, ok := idx.byName[name]; ok {
		return char, true
	}

	parts := strings.Split(name, ".")
	extra := -1
	for _, v := range idx.variants[parts[0]] {
		if slices.ContainsFunc(parts[1:], func(m string) bool { return !slices.Contains(v.modifiers, m) }) {
			continue
		}
		if n := len(v.modifiers) - len(parts) + 1; extra < 0 || n < extra {
			char, extra = v.char, n
		}
	}
	return char, extra >= 0
}

// NameOf returns the name of a character.
func NameOf(char string) (string, bool) {
	name, ok := load().byChar[Plain(char)]
	return name, ok
}

type searchSource []Symbol

func (s searchSource) String(i int) string { return s[i].Name }
func (s searchSource) Len() int            { return len(s) }

// Search returns the symbols matching the query, which is a part of a name or a character.
// The best matches are first.
func Search(query string, limit int) []Symbol {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}

	var found []Symbol
	add := func(s Symbol) {
		// The same character often has several names.
		if len(found) < limit && !slices.ContainsFunc(found, func(f Symbol) bool { return Plain(f.Char) == Plain(s.Char) }) {
			found = append(found, s)
		}
	}
	if utf8.RuneCountInString(Plain(query)) == 1 && query[0] >= utf8.RuneSelf {
		if name, ok := NameOf(query); ok {
			add(Symbol{Name: name, Char: Plain(query)})
		}
		return found
	}

	if char, ok := Lookup(query); ok {
		add(Symbol{Name: query, Char: char}) // names are case-sensitive
	}
	query = strings.ToLower(query)
	for _, alias := range aliases[query] {
		if char, ok := Lookup(alias); ok {
			add(Symbol{Name: alias, Char: char})
		}
	}
	all := load().all
	for _, matches := range []func(name string) bool{
		func(name string) bool { return name == query },
		func(name string) bool { return strings.HasPrefix(name, query) },
		func(name string) bool { return strings.Contains(name, query) },
	} {
		for _, s := range all {
			if matches(strings.ToLower(s.Name)) {
				add(s)
			}
		}
	}
	for _, match := range fuzzy.FindFrom(query, searchSource(all)) {
		add(all[match.Index])
	}
	return found
}
