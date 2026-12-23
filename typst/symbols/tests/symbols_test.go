package tests

import (
	"testing"

	"looz.ws/typstify/typst/symbols"
)

func TestCategoriesExist(t *testing.T) {
	for _, name := range symbols.CategoryNamesForTest() {
		if _, ok := symbols.Lookup(name); !ok {
			t.Errorf("unknown symbol %q", name)
		}
	}
}

func TestLookup(t *testing.T) {
	for name, want := range map[string]string{
		"alpha": "α", "arrow": "→", "arrow.r": "→", "arrow.long.r": "⟶", "arrow.r.long": "⟶", "arrow.long": "⟶", "sum": "∑",
	} {
		if got, ok := symbols.Lookup(name); !ok || got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"", "alph", "alpha.foo", "x"} {
		if got, ok := symbols.Lookup(name); ok {
			t.Errorf("%s: got %q", name, got)
		}
	}
	for char, want := range map[string]string{"α": "alpha", "∑": "sum", "∈": "in", "∞": "oo"} {
		if got, _ := symbols.NameOf(char); got != want {
			t.Errorf("%s: got %q, want %q", char, got, want)
		}
	}
}

func TestSearch(t *testing.T) {
	for query, want := range map[string]string{
		"alpha": "α", "Alpha": "Α", "leq": "≤", "infty": "∞", "integral": "∫", "∮": "∮", "arrow.r": "→", "subset": "⊂",
	} {
		got := symbols.Search(query, 20)
		if len(got) == 0 || got[0].Char != want {
			t.Errorf("%s: got %v, want %s first", query, got, want)
		}
	}
	if got := symbols.Search("arrow", 7); len(got) != 7 {
		t.Errorf("got %d symbols", len(got))
	}
}
