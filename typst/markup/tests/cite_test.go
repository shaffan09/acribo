package tests

import (
	"bytes"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"acribo/typst/markup"
)

func TestCitations(t *testing.T) {
	src := "See @a, @b:c.d. and @e[p. 7]. me #cite(<f>, form: \"prose\", supplement: [Ch. *2*])\n" +
		"// @no\n`@no` \\@no $@no$ #let x = [@g] #figure(caption: [#cite(label(\"x/y\"))], image(\"@no\"))\n#f(cite(<h>), x.cite(<no>)) #cite(<i>, style: \"apa\") ```@no```\n"
	var got []string
	runes := []rune(src)
	for _, c := range markup.Citations(runes) {
		got = append(got, c.Key+"|"+c.Form+"|"+c.Supplement+"|"+strconv.FormatBool(c.HasOther))
		if key := string(runes[c.KeyStart:c.KeyEnd]); key != c.Key {
			t.Errorf("the offsets of %q contain %q", c.Key, key)
		}
	}
	want := "a|||false b:c.d|||false e||p. 7|false f|prose|Ch. *2*|false g|||false x/y|||false h|||false i|||true"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
	if c, ok := markup.CitationAt(runes, 5); !ok || c.Key != "a" {
		t.Errorf("got %+v", c)
	}
	if _, ok := markup.CitationAt(runes, 1); ok {
		t.Error("there is no citation at the start")
	}
}

func TestCitationSource(t *testing.T) {
	for _, test := range []struct {
		c             markup.Citation
		before, after string
		want          string
	}{
		{markup.Citation{Key: "a"}, "x ", " y", "@a"},
		{markup.Citation{Key: "a"}, "x ", ".", "@a"},
		{markup.Citation{Key: "a"}, "", "", "@a"},
		{markup.Citation{Key: "a"}, "x ", "y", "#cite(<a>)"},
		{markup.Citation{Key: "a"}, "x ", "[y]", "#cite(<a>);"},
		{markup.Citation{Key: "a"}, "x ", ".y", "#cite(<a>);"},
		{markup.Citation{Key: "a"}, "x ", "(y)", "@a"},
		{markup.Citation{Key: "a", Supplement: "p. 7"}, "", "y", "@a[p. 7]"},
		{markup.Citation{Key: "a", Supplement: "see ] #x"}, "", "", `@a[see \] \#x]`},
		{markup.Citation{Key: "a", Supplement: "*b*"}, "", "", `@a[*b*]`},
		{markup.Citation{Key: "a", Form: "year"}, "", " (", `#cite(<a>, form: "year")`},
		{markup.Citation{Key: "a", Form: "year"}, "", "(", `#cite(<a>, form: "year");`},
		{markup.Citation{Key: "x/y", Supplement: "1"}, "", "", `#cite(label("x/y"), supplement: [1])`},
		{markup.Citation{Key: "a."}, "", "", `#cite(<a.>)`},
	} {
		src := []rune(test.before + test.after)
		at := len([]rune(test.before))
		got := test.c.SourceAt(src, at, at)
		if got != test.want {
			t.Errorf("%+v before %q: got %s, want %s", test.c, test.after, got, test.want)
		}
		if c, ok := markup.ParseCitation(got); !ok || c.Key != test.c.Key || c.Form != test.c.Form {
			t.Errorf("%s: got %+v", got, c)
		}
	}
}

func TestBibliography(t *testing.T) {
	style := func(src string) string {
		c, ok := markup.SetBibliographyStyle([]rune(src), "apa")
		if !ok {
			return ""
		}
		return string(c.Apply([]rune(src)))
	}
	add := func(src string) string {
		c, ok := markup.AddBibliographyFile([]rune(src), "b.bib")
		if !ok {
			return ""
		}
		return string(c.Apply([]rune(src)))
	}
	for _, test := range []struct{ src, paths, style, styled, added string }{
		{`#bibliography("a.bib")`, "a.bib", "", `#bibliography("a.bib", style: "apa")`, `#bibliography(("a.bib", "b.bib"))`},
		{`#bibliography(("a.bib", "/c.yml"), title: [R], style: "mla")`, "a.bib /c.yml", "mla", `#bibliography(("a.bib", "/c.yml"), title: [R], style: "apa")`, `#bibliography(("a.bib", "/c.yml", "b.bib"), title: [R], style: "mla")`},
		{`#show: ieee.with(x: 1, bibliography: bibliography("a.bib"))`, "a.bib", "", `#show: ieee.with(x: 1, bibliography: bibliography("a.bib", style: "apa"))`, `#show: ieee.with(x: 1, bibliography: bibliography(("a.bib", "b.bib")))`},
		{"#set bibliography(style: \"mla\")\n#bibliography(\"a.bib\")", "a.bib", "mla", "#set bibliography(style: \"apa\")\n#bibliography(\"a.bib\")", "#set bibliography(style: \"mla\")\n#bibliography((\"a.bib\", \"b.bib\"))"},
		{`// #bibliography("a.bib")`, "", "", "", ""},
		{`#bibliography(bytes("a"))`, "", "", "", ""},
		{`#bibliography("b.bib")`, "b.bib", "", `#bibliography("b.bib", style: "apa")`, ""},
	} {
		b, ok := markup.FindBibliography([]rune(test.src))
		if ok != (test.paths != "") || strings.Join(b.Paths, " ") != test.paths || b.Style != test.style {
			t.Errorf("%s: got %+v", test.src, b)
		}
		if got := style(test.src); got != test.styled {
			t.Errorf("got  %s\nwant %s", got, test.styled)
		}
		if got := add(test.src); got != test.added {
			t.Errorf("got  %s\nwant %s", got, test.added)
		}
	}
	for src, want := range map[string]string{"": "#bibliography(\"r.bib\", style: \"apa\")\n", "Text\n\n\n": "Text\n\n#bibliography(\"r.bib\", style: \"apa\")\n"} {
		if got := string(markup.InsertBibliography([]rune(src), "r.bib", "apa").Apply([]rune(src))); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestBibliographyElement(t *testing.T) {
	for src, want := range map[string]bool{
		"#bibliography(\"a.bib\", style: \"apa\")\n": true, "#bibliography(\"a.bib\") <refs>\n": true,
		"#bibliography(\"a.bib\", other: 1)\n": false, "#bibliography(style: \"apa\")\n": false, "Text #bibliography(\"a.bib\")\n": false,
	} {
		b := markup.Parse([]rune(src)).Blocks[0]
		if got := b.Element != nil && b.Element.Kind == markup.BibliographyElement; got != want {
			t.Errorf("%q: got %v", src, got)
		}
	}
}

// TestCitationsInTypst compiles all kinds of citations.
func TestCitationsInTypst(t *testing.T) {
	typst, err := exec.LookPath("typst")
	if err != nil {
		t.Skip("typst is not installed")
	}
	var doc []rune
	for _, key := range []string{"a", "b:c.d", "x/y", "e."} {
		for _, form := range markup.Forms {
			for _, supplement := range []string{"", "p. 7", "] #x // $"} {
				for _, after := range []string{" ", "z ", "(z) ", "[z] ", ". "} {
					c := markup.Citation{Key: key, Form: form, Supplement: supplement}
					at := len(doc)
					doc = append(doc, []rune(after)...)
					source := c.SourceAt(doc, at, at)
					doc = append(doc[:at], []rune(source+after)...)
				}
			}
		}
	}
	doc = append(doc, []rune("\n#bibliography(bytes(\"@misc{a,title={A}} @misc{b:c.d,title={A}} @misc{x/y,title={A}} @misc{e.,title={A}}\"))\n")...)
	cmd := exec.Command(typst, "compile", "-f", "pdf", "-", "-")
	cmd.Stdin = strings.NewReader(string(doc))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Errorf("%v: %s", err, stderr.String())
	}
}

func TestDifference(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     markup.Change
	}{
		{"same", "same", markup.Change{Start: 4, End: 4}},
		{"", "new", markup.Change{Text: "new"}},
		{"old", "", markup.Change{End: 3}},
		{"a größe b", "a größer b", markup.Change{Start: 7, End: 7, Text: "r"}},
		{"aaa", "aa", markup.Change{Start: 2, End: 3}},
		{"one two three", "one 2 three", markup.Change{Start: 4, End: 7, Text: "2"}},
	} {
		got := markup.Difference([]rune(c.from), []rune(c.to))
		if got != c.want || string(got.Apply([]rune(c.from))) != c.to {
			t.Errorf("Difference(%q, %q) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestIncludes(t *testing.T) {
	src := `#include "a.typ"
// #include "comment.typ"
#include("b \"c\".typ")
` + "`#include \"raw.typ\"`" + `
#[text #include "/d.typ"]
#{ include "e.typ"; let included = "x"; "include"; a.include }
#let part = include "f.typ"
#if true { include "g.typ" }
include "text.typ" #include file`
	want := []string{"a.typ", "/d.typ", "e.typ", "f.typ", "g.typ"}
	if got := markup.Includes([]rune(src)); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
