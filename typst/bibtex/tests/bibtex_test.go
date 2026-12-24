package tests

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"acribo/typst/bibtex"
)

const sample = `% A comment with me@example.com
@string{jl = "Journal of Light"}
@comment{ignored, {nested}}

@Article{doe:2001,
  author    = {Doe, Jane and Rick van der Roe},
  title     = "On {Light} and \"{U}ber",
  journal   = jl # { Letters},
  year      = 2001,
  month     = jan,
}

@book{newton,% comment, with a comma
	title={Opticks},
	author={Isaac Newton}, year={1704}}
@misc{empty,}
`

func TestParse(t *testing.T) {
	f := bibtex.Parse([]rune(sample))
	if len(f.Entries) != 3 || len(f.Broken) != 0 {
		t.Fatalf("got %d entries, %v broken", len(f.Entries), f.Broken)
	}
	e := f.Entries[0]
	if e.Key != "doe:2001" || e.Type != "Article" || e.Get("journal") != "Journal of Light Letters" || e.Get("month") != "jan" {
		t.Errorf("got %+v", e)
	}
	r := e.Reference()
	if r.Title != "On Light and Über" || r.Label() != "Doe & van der Roe 2001" || r.Year != "2001" || len(r.Missing) != 0 {
		t.Errorf("got %+v", r)
	}
	if r := f.Entries[1].Reference(); r.Label() != "Newton 1704" || !slices.Equal(r.Missing, []string{"publisher"}) {
		t.Errorf("got %+v", r)
	}
	if e := f.Entries[2]; e.Key != "empty" || len(e.Fields) != 0 || !slices.Equal(e.Missing(), []string{"title"}) {
		t.Errorf("got %+v", e)
	}
}

func TestBroken(t *testing.T) {
	for _, src := range []string{
		"@book{a, title = {Open\n\n@book{b, title={B}}\n",
		"@book{a, title {A}}\n@book{b, title={B}}\n",
		"@book{a title={A}}\n@book{b, title={B}}\n",
		"@book{a, title={A} year={1}}\n@book{b, title={B}}\n",
		"@book{a, title=\"A}\"}\n@book{b, title={B}}\n",
		"@book{a}\n@book{b, title={B}}\n",
		"@book(a, title={A})\n@book{b, title={B}}\n",
		"@book{a, title={A},, year={1}}\n@book{b, title={B}}\n",
		"@ with, more\n@book{b, title={B}}\n",
	} {
		f := bibtex.Parse([]rune(src))
		if len(f.Broken) != 1 || f.Broken[0] != 0 || len(f.Entries) != 1 || f.Entries[0].Key != "b" {
			t.Errorf("%q: got %+v", src, f)
		}
	}
}

func TestInvalidValues(t *testing.T) {
	for value, want := range map[string]bool{
		"year = {2000}": true, "year = 2000": true, "year = {2000--2001}": true, "year = {in press}": false, "year = {20000}": false,
		"title = {a $x$}": true, "title = {a $x}": false, `title = {5\$}`: true, "month = feb": true, "title = abbreviation": false,
	} {
		f := bibtex.Parse([]rune("@misc{k, " + value + "}"))
		if got := len(f.Entries) == 1 && len(f.Entries[0].Reference().Invalid) == 0; got != want {
			t.Errorf("%s: got %v", value, got)
		}
	}
}

func TestEdits(t *testing.T) {
	const aligned = "@book{k,\n  title  = {A},\n  author = {B},\n}\n"
	set := func(name, value string) func(*bibtex.File) (bibtex.Edit, bool) {
		return func(f *bibtex.File) (bibtex.Edit, bool) { return f.SetField(0, name, value) }
	}
	for _, test := range []struct {
		src  string
		edit func(f *bibtex.File) (bibtex.Edit, bool)
		want string // empty if it fails
	}{
		{"@book{k, title={A} % c\n}", set("year", "1"), "@book{k, title={A}, year={1} % c\n}"},
		{aligned, set("title", "New"), "@book{k,\n  title  = {New},\n  author = {B},\n}\n"},
		{aligned, set("title", "A"), aligned},
		{aligned, set("year", "1999"), "@book{k,\n  title  = {A},\n  author = {B},\n  year   = {1999},\n}\n"},
		{aligned, set("publisher", "P"), "@book{k,\n  title  = {A},\n  author = {B},\n  publisher = {P},\n}\n"},
		{aligned, set("title", ""), "@book{k,\n  author = {B},\n}\n"},
		{aligned, set("author", ""), "@book{k,\n  title  = {A},\n}\n"},
		{aligned, set("title", "a}b"), ""},
		{aligned, set("title", `a\`), ""},
		{aligned, set("a b", "c"), ""},
		{aligned, set("month", "Feb"), "@book{k,\n  title  = {A},\n  author = {B},\n  month  = feb,\n}\n"},
		{"@book{k, title=\"A\"}", set("title", "B"), "@book{k, title=\"B\"}"},
		{"@book{k, title=\"A\"}", set("title", `B "C"`), "@book{k, title={B \"C\"}}"},
		{"@book{k, title={A}}", set("year", "1"), "@book{k, title={A}, year={1}}"},
		{"@book{k, title={A}}", set("title", ""), "@book{k,}"},
		{"@book{k,}", set("year", "1"), "@book{k,\n  year = {1},\n}"},
		{"@book{k,\n}", set("year", "1"), "@book{k,\n  year = {1},\n}"},
		{"@book{k, title={A}}", func(f *bibtex.File) (bibtex.Edit, bool) { return f.SetKey(0, "new:1") }, "@book{new:1, title={A}}"},
		{"@book{k, title={A}}", func(f *bibtex.File) (bibtex.Edit, bool) { return f.SetKey(0, "a b") }, ""},
		{"@book{k, title={A}}", func(f *bibtex.File) (bibtex.Edit, bool) { return f.SetType(0, "misc") }, "@misc{k, title={A}}"},
		{"@a{x,}\n\n@b{y,}\n\n@c{z,}\n", func(f *bibtex.File) (bibtex.Edit, bool) { return f.Delete(1), true }, "@a{x,}\n\n@c{z,}\n"},
		{"@a{x,}\n\n@b{y,}\n", func(f *bibtex.File) (bibtex.Edit, bool) { return f.Delete(1), true }, "@a{x,}\n"},
		{"@a{x,}\n", func(f *bibtex.File) (bibtex.Edit, bool) { return f.Delete(0), true }, ""},
		{"@a{x,}", func(f *bibtex.File) (bibtex.Edit, bool) { return f.Add("@b{y,}\n"), true }, "@a{x,}\n\n@b{y,}\n"},
		{"", func(f *bibtex.File) (bibtex.Edit, bool) { return f.Add("@b{y,}"), true }, "@b{y,}\n"},
	} {
		f := bibtex.Parse([]rune(test.src))
		edit, ok := test.edit(f)
		got := ""
		if ok {
			got = string(edit.Apply(f.Src))
			if short := edit.Shorten(f.Src); string(short.Apply(f.Src)) != got || short.End-short.Start > edit.End-edit.Start {
				t.Errorf("%q: %+v was shortened to %+v", test.src, edit, short)
			}
		}
		if got != test.want {
			t.Errorf("%q:\n got %q\nwant %q", test.src, got, test.want)
		}
	}
}

func TestDecode(t *testing.T) {
	for value, want := range map[string]string{
		`{NASA} and {\'E}cole`:           "NASA and École",
		`G{\"o}del, \"Uber, Erd\H{o}s`:   "Gödel, Über, Erdős",
		`Stra\ss e, \o{}re, \aa`:         "Straße, øre, å",
		`\c{c}a, \v{S}, na\"{\i}ve, \~n`: "ça, Š, naïve, ñ",
		`1--2, a---b, R\&D, 5\%`:         "1–2, a—b, R&D, 5%",
		`\textit{In vivo} \emph{x}`:      "In vivo x",
		"a\n  b":                         "a b",
		`ends with \`:                    `ends with \`,
		`Übung`:                          "Übung",
	} {
		if got := bibtex.Decode(value); got != want {
			t.Errorf("%q: got %q, want %q", value, got, want)
		}
	}
}

func TestNames(t *testing.T) {
	for value, want := range map[string]string{
		"Doe, Jane and Roe, Rick":            "Doe & Roe",
		"Jane Doe":                           "Doe",
		"{World Health Organization}":        "World Health Organization",
		"{Barnes and Noble} and A. B. Smith": "Barnes and Noble & Smith",
		"Ludwig van Beethoven":               "van Beethoven",
		"A and B and C":                      "A et al.",
		"Doe, Jane and others":               "Doe et al.",
		"King, Jr., Martin Luther":           "King",
		"Jane\n  Doe\n and\tRick Roe":        "Doe & Roe",
	} {
		r := (&bibtex.Entry{Fields: []bibtex.Field{{Name: "author", Value: value}}}).Reference()
		if got := r.AuthorText(); got != want {
			t.Errorf("%q: got %q, want %q", value, got, want)
		}
	}
}

func TestNewKey(t *testing.T) {
	r := bibtex.Reference{Authors: []string{"Erdős-Straß"}, Year: "2001", Title: "On the Übung of X"}
	if got := bibtex.NewKey(r); got != "erdosstrass2001ubung" {
		t.Errorf("got %q", got)
	}
	used := []string{"a", "aa", "ab"}
	if got := bibtex.UniqueKey("a", func(k string) bool { return slices.Contains(used, k) }); got != "ac" {
		t.Errorf("got %q", got)
	}
	if got := bibtex.NewKey(bibtex.Reference{}); !bibtex.IsValidKey(got) {
		t.Errorf("got %q", got)
	}
}

func TestHayagriva(t *testing.T) {
	src := "# comment\nharry:\n    type: Book\n    title: Harry Potter\n    author: [\"Rowling, J. K.\", \"Doe, X\"]\n    date: 1997-06-26\n\"other\":\n    type: Article\n    title:\n        value: Short\n    author:\n        name: Doe\n    parent:\n        type: Periodical\n        title: Journal\n        date: 2004\n"
	list, err := bibtex.ParseHayagriva([]rune(src))
	if err != nil || len(list) != 2 {
		t.Fatalf("got %+v, %v", list, err)
	}
	if r := list[0]; r.Label() != "Rowling & Doe 1997" || r.Offset != 10 {
		t.Errorf("got %+v", r)
	}
	if r := list[1]; r.Label() != "Doe 2004" || r.Title != "Short" || r.Container != "Journal" || string([]rune(src)[r.Offset:r.Offset+7]) != `"other"` {
		t.Errorf("got %+v", r)
	}
	if _, err := bibtex.ParseHayagriva([]rune("a: [")); err == nil {
		t.Error("an invalid file has no error")
	}
}

// TestTypstAcceptsEdits compiles files after changes.
func TestTypstAcceptsEdits(t *testing.T) {
	typst, err := exec.LookPath("typst")
	if err != nil {
		t.Skip("typst is not installed")
	}
	f := bibtex.Parse([]rune(sample))
	apply := func(edit bibtex.Edit, ok bool) {
		if !ok {
			t.Fatal("the edit failed")
		}
		f = bibtex.Parse(edit.Apply(f.Src))
	}
	apply(f.Delete(2), true)
	apply(f.SetField(0, "month", "feb"))
	apply(f.SetField(0, "pages", "1--2"))
	apply(f.SetField(1, "publisher", "{Royal} Society"))
	apply(f.SetField(1, "title", ""))
	apply(f.SetField(1, "title", "Opticks"))
	apply(f.Add(bibtex.Format("misc", "third", []bibtex.Value{{Name: "title", Text: "T"}, {Name: "month", Text: "Mar"}, {Name: "note", Text: ""}})), true)
	cmd := exec.Command(typst, "compile", "-f", "pdf", "-", "-")
	source := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(string(f.Src))
	cmd.Stdin = strings.NewReader("@doe:2001 @newton @third\n#bibliography(bytes(\"" + source + "\"))")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil || stderr.Len() > 0 {
		t.Errorf("%v: %s\n%s", err, stderr.String(), string(f.Src))
	}
}

func FuzzParse(f *testing.F) {
	f.Add(sample)
	f.Add("@a{b, c = {d} # e, }\n@")
	f.Fuzz(func(t *testing.T, text string) {
		src := []rune(text)
		file := bibtex.Parse(src)
		end := 0
		for i, e := range file.Entries {
			if e.Start < end || e.End > len(src) || e.End <= e.Start {
				t.Fatalf("entry %d has the offsets %d to %d", i, e.Start, e.End)
			}
			end = e.End
			e.Reference()
			edit, ok := file.SetField(i, "title", "new {T}")
			if !ok {
				t.Fatal("the edit failed")
			}
			next := bibtex.Parse(edit.Apply(src))
			if len(next.Entries) != len(file.Entries) || next.Entries[i].Get("title") != "new {T}" {
				t.Fatalf("got %q", string(edit.Apply(src)))
			}
			for _, old := range e.Fields {
				if old.Name != "title" && next.Entries[i].Get(old.Name) != e.Get(old.Name) {
					t.Fatalf("%s was changed: %q", old.Name, string(next.Src))
				}
			}
		}
		_, _ = bibtex.ParseHayagriva(src)
	})
}
