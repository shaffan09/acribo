package tests

import (
	"fmt"
	"strings"
	"testing"

	"acribo/typst/markup"
)

const document = `#import "template.typ": *
#set page(
  paper: "a4",
)

= Introduction <intro>
In this *thesis* we _measure_ light, see @newton[p. 7].
It has $c = 3$ and ` + "`code`" + `.

== The #emph[second] part
- one
- two with
  a second line
  - nested $x$
+ first
3. third

$ integral_0^1 x dif x $ <eq:int>

A #link("https://typst.app")[link], https://example.com/a_b. And #strong[bold _both_].

` + "```rust\nfn main() {}\n\nlet x = 1;\n```" + `

/ Term: description
#figure(
  image("a.png"),
  caption: [The *spectrum* of $E$

  in color],
) <fig>
// a comment
Text \* with \u{41} escapes \
and a snake_case word, 2*3*4.
`

var kindNames = map[markup.BlockKind]string{
	markup.Paragraph: "par", markup.Heading: "head", markup.Bullet: "bullet", markup.Numbered: "num", markup.Math: "math", markup.Source: "src", markup.Blank: "blank", markup.Container: "element",
}

// describe returns the kinds and the displayed content of all blocks except of blank ones.
func describe(doc *markup.Document) []string {
	var result []string
	for _, b := range doc.Blocks {
		if b.Kind == markup.Blank {
			continue
		}
		text := string(doc.Src[b.ContentStart:b.ContentEnd])
		if b.Kind.IsText() {
			var out strings.Builder
			for _, s := range b.Spans {
				content := s.Text
				switch s.Kind {
				case markup.Text:
					content = string(doc.Src[s.Start:s.End])
				case markup.Marker:
					continue
				case markup.InlineMath:
					content = string(doc.Src[s.Start:s.End])
				case markup.Reference, markup.Call, markup.Label, markup.InlineCode, markup.Comment:
					content = "{" + content + "}"
				}
				for style, name := range []string{"B", "I", "U", "S", "L", "C"} {
					if s.Style&(1<<style) != 0 {
						content = name + "(" + content + ")"
					}
				}
				out.WriteString(content)
			}
			text = out.String()
		}
		name := kindNames[b.Kind]
		if b.Level > 0 {
			name += fmt.Sprint(b.Level)
		}
		result = append(result, name+": "+text)
	}
	return result
}

func TestParse(t *testing.T) {
	want := []string{
		`src: #import "template.typ": *`,
		"src: #set page(\n  paper: \"a4\",\n)",
		"head1: Introduction {intro}",
		"par: In this B(thesis) we I(measure) light, see {@newton[p. 7]}. It has $c = 3$ and C(code).",
		"head2: The I(second) part",
		"bullet1: one",
		"bullet1: two with a second line",
		"bullet2: nested $x$",
		"num1: first",
		"num1: third",
		"math: $ integral_0^1 x dif x $",
		"par: A L(link), L(https://example.com/a_b). And B(bold )I(B(both)).",
		"element: ```rust\nfn main() {}\n\nlet x = 1;\n```",
		"src: / Term: description",
		"src: #figure(\n  image(\"a.png\"),\n  caption: [The *spectrum* of $E$\n\n  in color],\n) <fig>",
		"src: // a comment",
		"par: Text * with A escapes \nand a snake_case word, 2*3*4.",
	}
	got := describe(markup.Parse([]rune(document)))
	for i := range max(len(got), len(want)) {
		g, w := "", ""
		if i < len(got) {
			g = got[i]
		}
		if i < len(want) {
			w = want[i]
		}
		if g != w {
			t.Errorf("block %d:\n got %q\nwant %q", i, g, w)
		}
	}
}

func TestComments(t *testing.T) {
	for src, want := range map[string]string{
		"a/* b */ c":              "par: a{} c",
		"*a/* b */* c":            "par: B(a)B({}) c",
		"/* a */ b":               "par: {} b",
		"/* a */ /* b */ c /*d*/": "par: {} {} c {}",
		"= a /* b */ <c>":         "head1: a {} {c}",
		"- a /* /* b */ */":       "bullet1: a {}",
		"a\n/* b */ c":            "par: a {} c",
		"a /* b\nc */ d":          "src: a /* b\nc */ d",
		"/* a */":                 "src: /* a */",
		"/* a */ /* b */":         "src: /* a */ /* b */",
		"/* a */= b":              "src: /* a */= b",
		"- /* a */- b":            "src: - /* a */- b",
		"/* a */ // b":            "src: /* a */ // b",
		"/* a */#set text(red)":   "src: /* a */#set text(red)",
		"a /* b":                  "src: a /* b",
		"*a*/* b */":              "src: *a*/* b */",
		"*a*/b":                   "src: *a*/b",
		"-/* a */ b":              "bullet1: {} b",
		"=/* a */":                "head1: {}",
		"a // b":                  "src: a // b",
	} {
		if got := strings.Join(describe(markup.Parse([]rune(src))), "|"); got != want {
			t.Errorf("%q:\n got %q\nwant %q", src, got, want)
		}
		checkLossless(t, src)
	}
}

func TestUncertainTextIsSource(t *testing.T) {
	for _, src := range []string{
		"an *open style", "a `raw", "a $x", "text // comment", "text #if x [a] else [b] more", "a #foo(", "#", "*a _b* c_", "#strong[a", "a # b", "- - a", "a ] b", "a <b",
	} {
		for _, b := range markup.Parse([]rune(src)).Blocks {
			if b.Kind != markup.Source {
				t.Errorf("%q: got %v", src, describe(markup.Parse([]rune(src))))
			}
		}
	}
}

func checkLossless(t *testing.T, src string) {
	t.Helper()
	doc := markup.Parse([]rune(src))
	pos := 0
	for i, b := range doc.Blocks {
		if b.Start != pos || b.End < b.Start || b.End == b.Start && i < len(doc.Blocks)-1 {
			t.Fatalf("%q: block %d is at %d-%d, want %d", src, i, b.Start, b.End, pos)
		}
		if b.ContentStart < b.Start || b.ContentEnd < b.ContentStart || b.ContentEnd > b.End {
			t.Fatalf("%q: block %d has the content %d-%d in %d-%d", src, i, b.ContentStart, b.ContentEnd, b.Start, b.End)
		}
		pos = b.End
		checkSpans := func(spans []markup.Span, start, end int) {
			for _, s := range spans {
				if s.Start != start || s.End <= s.Start {
					t.Fatalf("%q: a span of block %d is at %d-%d, want %d", src, i, s.Start, s.End, start)
				}
				start = s.End
			}
			if start != end {
				t.Fatalf("%q: the spans of block %d end at %d, want %d", src, i, start, end)
			}
		}
		if b.Kind.IsText() {
			checkSpans(b.Spans, b.ContentStart, b.ContentEnd)
		}
		if b.Element != nil {
			at := b.Element.Start
			for _, part := range b.Element.Parts {
				if part.Start < at || part.End < part.Start || part.End > b.Element.End {
					t.Fatalf("%q: a part of block %d is at %d-%d", src, i, part.Start, part.End)
				}
				at = part.End
				if !part.IsCode && part.Kind != markup.ObjectPart {
					checkSpans(part.Spans, part.Start, part.End)
				}
			}
		}
	}
	if pos != len(doc.Src) {
		t.Fatalf("%q: the blocks end at %d, want %d", src, pos, len(doc.Src))
	}
}

func TestLossless(t *testing.T) {
	runes := []rune(document)
	for i := range runes {
		checkLossless(t, string(runes[:i]))
		checkLossless(t, string(runes[i:]))
	}
}

func FuzzLossless(f *testing.F) {
	for _, part := range strings.Split(document, "\n\n") {
		f.Add(part)
	}
	for src := range elements {
		f.Add(src)
	}
	f.Add("a /* b */ *c/* d */* /* e */= f")
	f.Fuzz(func(t *testing.T, src string) {
		checkLossless(t, src)
		for _, e := range markup.Equations([]rune(src)) {
			e.Source([]rune(src))
		}
	})
}

func TestEquations(t *testing.T) {
	src := []rune("Text $a$ and \\$5 `$b$` // $c$\n" + `#let f = $d$` + "\n#g(\"$\", [$ e $], $\"$\"$) // http\nhttps://a.b $f$ $ g\n$ #h[$i$]")
	want := []string{"a", "d", "e", `"$"`, "f", "g", "i"}
	var got []string
	for _, e := range markup.Equations(src) {
		got = append(got, e.Source(src))
		if display := e.Source(src) == "e" || e.Source(src) == "g"; display != e.Display {
			t.Errorf("%s: got display %v", e.Source(src), e.Display)
		}
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", got, want)
	}

	if e, ok := markup.EquationAt(src, 6); !ok || e.Source(src) != "a" {
		t.Errorf("got %v, %v", e, ok)
	}
	if e, ok := markup.EquationAt(src, 10); ok {
		t.Errorf("got %v outside of a formula", e)
	}
}

func TestReplacement(t *testing.T) {
	for _, tc := range []struct {
		src, formula string
		display      bool
		want         string
	}{
		{"$x$", "y", false, "$y$"},
		{"$x$", "y", true, "$ y $"},
		{"$ x $", "y", true, "$ y $"},
		{"$ x $", "y", false, "$y$"},
		{"$\n  x\n$", "y", true, "$\n  y\n$"},
		{"$x $", "y", false, "$y $"},
		{"$x$", `a \`, false, `$a \ $`},
	} {
		src := []rune(tc.src)
		e, ok := markup.EquationAt(src, 1)
		if !ok {
			t.Fatalf("%q has no formula", tc.src)
		}
		if got := e.Replacement(src, tc.formula, tc.display); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.src, got, tc.want)
		}
	}
	if got := (markup.Equation{}).Replacement(nil, "x", true); got != "$ x $" {
		t.Errorf("got %q for a new formula", got)
	}
}
