package tests

import (
	"testing"

	"acribo/typst/markup"
	"acribo/typst/richdoc"
)

func TestInsertCitations(t *testing.T) {
	a, page := markup.Citation{Key: "a"}, markup.Citation{Key: "b", Supplement: "p. 7"}
	prose, odd := markup.Citation{Key: "a", Form: "prose"}, markup.Citation{Key: "x/y"}
	for _, test := range []struct {
		src        string
		start, end int
		list       []markup.Citation
		want       string
	}{
		{"See .\n", 4, 4, []markup.Citation{a}, "See @a.\n"},
		{"See x\n", 4, 4, []markup.Citation{a}, "See #cite(<a>)x\n"},
		{"See \n", 4, 4, []markup.Citation{a, page}, "See @a @b[p. 7]\n"},
		{"\n", 0, 0, []markup.Citation{prose}, "#cite(<a>, form: \"prose\")\n"},
		{"", 0, 0, []markup.Citation{a}, "@a"},
		{"See \n", 4, 4, []markup.Citation{odd, a}, "See #cite(label(\"x/y\")) @a\n"},
		{"See @old now\n", 4, 8, []markup.Citation{page}, "See @b[p. 7] now\n"},
		{"*See * x\n", 5, 5, []markup.Citation{a}, "*See @a* x\n"},
	} {
		edit, ok := richdoc.New([]rune(test.src)).InsertCitations(test.start, test.end, test.list)
		if !ok {
			t.Errorf("%q: %v was not inserted", test.src, test.list)
			continue
		}
		if got := string(edit.Doc.Src); got != test.want {
			t.Errorf("%q: got %q, want %q", test.src, got, test.want)
		}
	}
}
