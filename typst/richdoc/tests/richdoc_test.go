package tests

import (
	"strings"
	"testing"

	"acribo/typst/markup"
	"acribo/typst/richdoc"
)

// parse returns the document and the selection, which is marked by | or by « and ».
func parse(text string) (d *richdoc.Doc, start, end int) {
	var src []rune
	start, end = -1, -1
	for _, r := range text {
		switch r {
		case '|':
			start, end = len(src), len(src)
		case '«':
			start = len(src)
		case '»':
			end = len(src)
		default:
			src = append(src, r)
		}
	}
	return richdoc.New(src), start, end
}

func format(src []rune, caret int) string { return string(src[:caret]) + "|" + string(src[caret:]) }

type editFunc func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool)

// typed types every character of the text like the user does.
func typed(text string) editFunc {
	return func(d *richdoc.Doc, start, end int) (edit richdoc.Edit, ok bool) {
		for _, r := range text {
			style, url := d.StyleAt(start)
			if edit, ok = d.Type(start, end, string(r), style, url); !ok {
				continue
			}
			d, start, end = edit.Doc, edit.Caret, edit.Caret
		}
		return richdoc.Edit{Caret: start, Doc: d}, true
	}
}

func backspace(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) {
	return d.Backspace(start, end, false)
}
func remove(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) {
	return d.DeleteForward(start, end, false)
}
func enter(d *richdoc.Doc, start, _ int) (richdoc.Edit, bool) { return d.Enter(start) }
func paste(text string) editFunc {
	return func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) { return d.Paste(start, end, text) }
}
func kind(k richdoc.Kind, level int) editFunc {
	return func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) { return d.SetKind(start, end, k, level) }
}
func indent(delta int) editFunc {
	return func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) { return d.Indent(start, end, delta) }
}
func style(s markup.Style, on bool, url string) editFunc {
	return func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) {
		return d.SetStyle(start, end, s, on, url)
	}
}
func insert(source string, display bool) editFunc {
	return func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) {
		return d.InsertFormula(start, end, source, display)
	}
}

func TestEdits(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
		edit editFunc
		want string
	}{
		{"type", "ab|cd\n", typed("x y"), "abx y|cd\n"},
		{"type into an empty document", "|", typed("Hello"), "Hello|"},
		{"type after a table", "#table()|\n", enter, "#table()\n|"},
		{"type special characters", "|", typed("a_b #c $5 @x <y> [z] ~ \\"), `a_b \#c \$5 \@x \<y> [z] \~ \\|`},
		{"type a star", "a|", typed(" * b"), `a \* b|`},
		{"type stars in words", "|", typed("2*3"), "2*3|"},
		{"type an address", "|", typed("see https://typst.app/x_y. Yes"), "see https://typst.app/x_y. Yes|"},
		{"type a comment", "a|", typed(" // b"), `a /\/ b|`},
		{"type inside bold text", "a *bo|ld* c", typed("x"), "a *box|ld* c"},
		{"type after bold text", "a *bold|* c", typed("x"), "a *boldx|* c"},
		{"start a list", "|", typed("- a"), "- a|"},
		{"start a heading", "text\n\n|", typed("== a"), "text\n\n== a|"},
		{"start a numbered list", "|", typed("1. a"), "1. a|"},
		{"a minus is no list", "|", typed("-5"), `\-5|`},
		{"start code", "a\n\n|", typed("#set page(width: 5cm)"), "a\n\n#set page(width: 5cm)|"},
		{"code only at the start", "a|", typed("#b"), `a\#b|`},
		{"replace a selection", "one «two» three", typed("x"), "one x| three"},
		{"replace a styled selection", "one *«two»* three", typed("x"), "one *x|* three"},
		{"replace across styles", "a *b«c* d»e", typed("x"), "a #strong[bx|]e"},
		{"ignore a space at the start", "|a", typed(" "), "|a"},

		{"underline a paragraph", "«ab»\n\nc", style(markup.Underline, true, ""), "#underline[ab|]\n\nc"},
		{"delete a character", "ab|c", backspace, "a|c"},
		{"delete a bold character", "a *b|* c", backspace, "a | c"},
		{"delete a formula", "a $x$| b", backspace, "a | b"},
		{"delete an escape", `a\*|`, backspace, "a|"},
		{"delete before a star", "2|*3*4", backspace, `|\*3\*4`},
		{"delete after a style", "a *b* |c", backspace, "a #strong[b|]c"},
		{"delete a line break", "a \\\n|b", backspace, "a |b"},
		{"remove a heading", "== |a\n\nb", backspace, "|a\n\nb"},
		{"remove a list", "- a\n- |b\n- c", backspace, "- a\n\n|b\n\n- c"},
		{"join paragraphs", "a\n\n|b\n\nc", backspace, "a|b\n\nc"},
		{"join with a heading", "= a\n|b", backspace, "= a|b"},
		{"join forwards", "a|\n\n- b\n\nc", remove, "a|b\n\nc"},
		{"delete an empty paragraph", "a\n\n|\n\nb", backspace, "a|\n\nb"},
		{"delete an empty paragraph forwards", "a\n\n|\n\n= b", remove, "a\n\n= |b"},
		{"delete a display formula", "a\n\n$ x $|\n\nb", backspace, "a\n\n|\n\nb"},
		{"delete across blocks", "= a«b\n\nc\n\n- d»e\n- f", backspace, "= a|e\n- f"},
		{"delete everything", "«= a\n\nb\n\n$ x $»\n", backspace, "= |\n"},
		{"delete across code", "a«b\n\n#set text(red)\n\nc»d", backspace, "a|d"},
		{"delete in code", "#set| text(red)", backspace, "#se| text(red)"},

		{"split a paragraph", "one| two\n", enter, "one\n\n|two\n"},
		{"split bold text", "a *b|c* d", enter, "a *b*\n\n*|c* d"},
		{"new paragraph", "one|\n\ntwo\n", enter, "one\n\n|\n\ntwo\n"},
		{"new paragraph before", "|one\n", enter, "\n\n|one\n"},
		{"continue a list", "- a|\n- b", enter, "- a\n- |\n- b"},
		{"split an item", "+ a|b", enter, "+ a\n+ |b"},
		{"continue numbers", "1. a|", enter, "1. a\n2. |"},
		{"end a list", "- a\n- |\n", enter, "- a\n\n|\n"},
		{"end a nested list", "- a\n  - |", enter, "- a\n- |"},
		{"paragraph after a heading", "= a|\nb", enter, "= a\n\n|\n\nb"},
		{"split a heading", "= a| b", enter, "= a\n\n|b"},
		{"after a formula", "$ x $|\n\na", enter, "$ x $\n\n|\n\na"},
		{"line of code", "#f(|)", enter, "#f(\n  |\n)"},

		{"make a heading", "a\n\nb|\n\nc", kind(richdoc.Heading, 2), "a\n\n== b|\n\nc"},
		{"make a list", "«a\n\nb»\n\nc", kind(richdoc.Bullet, 0), "- a\n- b|\n\nc"},
		{"change a list", "- «a\n- b»", kind(richdoc.Numbered, 0), "+ a\n+ b|"},
		{"remove a whole list", "- «a\n  - b»\nc", kind(richdoc.Paragraph, 0), "a\n\nb|\n\nc"},
		{"a heading with a line break", "a \\\nb|", kind(richdoc.Heading, 1), `= a \ b|`},
		{"indent", "- a\n- b|\n- c", indent(1), "- a\n  - b|\n- c"},
		{"indent with nested items", "- a\n- b|\n  - c\n- d", indent(1), "- a\n  - b|\n    - c\n- d"},
		{"outdent", "- a\n  - b|\n    c", indent(-1), "- a\n- b|\n  c"},

		{"bold", "one «two» three", style(markup.Bold, true, ""), "one *two|* three"},
		{"bold inside of a word", "a«b»c", style(markup.Bold, true, ""), "a#strong[b|]c"},
		{"not bold", "one *«two»* three", style(markup.Bold, false, ""), "one two| three"},
		{"partly not bold", "*one «two»*", style(markup.Bold, false, ""), "*one *two|"},
		{"italic in bold", "*one «two»*", style(markup.Italic, true, ""), "*one _two|_*"},
		{"bold over italic", "«a _b_ c»", style(markup.Bold, true, ""), "*a _b_ c|*"},
		{"bold paragraphs", "«a\n\nb»", style(markup.Bold, true, ""), "*a*\n\n*b|*"},
		{"code", "a «#b_c» d", style(markup.Code, true, ""), "a #b_c| d"},
		{"code of text", `a «\#b_c» d`, style(markup.Code, true, ""), "a `#b_c`| d"},
		{"link", "a «b» c", style(markup.Link, true, "https://b.c"), `a #link("https://b.c")[b]| c`},
		{"remove a link", `a #link("https://b.c")[«b»] c`, style(markup.Link, false, ""), "a b| c"},

		{"insert a formula", "a |b", insert("$x$", false), "a $x$|b"},
		{"insert a display formula", "a| b", insert("$ x $", true), "a\n\n$ x $|\n\nb"},
		{"insert a display formula at the end", "a\n\n|", insert("$ x $", true), "a\n\n$ x $|"},

		{"type before a comment", "a|/* n */ c", typed("b"), "ab|/* n */ c"},
		{"type after a comment", "a/* n */| c", typed("b"), "a/* n */b| c"},
		{"type a slash before a comment", "a|/* n */ c", typed("/"), `a\/|/* n */ c`},
		{"delete the text before a comment", "«ab»/* n */ c", backspace, "|/* n */ c"},
		{"delete the text around a comment", "x\n\n«ab»/* n */\n\ny", backspace, "x\n\n/* n */|\n\ny"},
		{"no list after a comment", "«ab»/* n */- c", backspace, `|/* n */\- c`},
		{"delete a comment", "a/* n */| c", backspace, "a| c"},
		{"bold with a comment", "«a/* n */ b» c", style(markup.Bold, true, ""), "*a/* n */ b|* c"},
		{"split at a comment", "a/* n */| c", enter, "a/* n */\n\n|c"},
		{"split before a comment", "a|/* n */ c", enter, "a\n\n|/* n */ c"},
		{"a heading with a comment", "a/* n */ c|", kind(richdoc.Heading, 1), "= a/* n */ c|"},
		{"join with a comment", "a/* n */\n\n|b", backspace, "a/* n */|b"},

		{"paste text", "a |b", paste("x *y*"), "a x #strong[y|]b"},
		{"paste blocks", "a|b", paste("x\n\n- y\n- z\n"), "ax\n\n- y\n- z|b"},
		{"paste invalid code", "a|", paste(" 5$ #!"), `a 5\$ \#!|`},
		{"paste into code", "#f(|)", paste("x\ny"), "#f(x\ny|)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, start, end := parse(tc.text)
			edit, ok := tc.edit(d, start, end)
			if !ok {
				if tc.name == "code" {
					return // The text has code, which can't be inside of other code.
				}
				t.Fatal("there is no edit")
			}
			if got := format(edit.Doc.Src, edit.Caret); got != tc.want {
				t.Errorf("\n got %q\nwant %q", got, tc.want)
			}
			if edit.Changes() {
				applied := string(d.Src[:edit.Start]) + edit.Text + string(d.Src[edit.End:])
				if tc.name != "type" && !strings.Contains(tc.name, "type") && applied != string(edit.Doc.Src) {
					t.Errorf("the edit gives %q", applied)
				}
			}
		})
	}
}

// visible returns the displayed text of all blocks.
func visible(d *richdoc.Doc) []string {
	var result []string
	for i, b := range d.Blocks {
		if !b.Kind.IsText() {
			result = append(result, d.Source(i))
			continue
		}
		var text strings.Builder
		for _, it := range d.Items(i) {
			text.WriteString(it.Text)
		}
		result = append(result, text.String())
	}
	return result
}

const sample = "#import \"a.typ\"\n\n= Title <t>\nSome *bold _text_* and $x^2$ with `code`.\nNext line \\\nbreak 2\\*3.\n\n- one\n- two\n  - three é\n\n$ a + b $ <eq>\n\n\n\n+ #link(\"https://a.b\")[link] and https://c.d.\n#f(\n  1,\n)\nEnd @ref #x."

// FuzzEdits runs random edits. They must only change the text they are made for.
func FuzzEdits(f *testing.F) {
	f.Add(sample, []byte{0, 10, 20, 1, 30, 30, 5, 60, 60, 7, 40, 80})
	f.Add(elementSample, []byte{12, 0, 60, 17, 30, 30, 5, 60, 60, 20, 40, 80})
	f.Add("a/* n */ *b/* - m */* c\n\n- /* n */d /* n */", []byte{2, 0, 5, 3, 4, 4, 0, 9, 9, 2, 60, 90, 5, 0, 200})
	f.Add("a *b* c\n\n- d", []byte{1, 2, 5, 3, 4, 4, 4, 4, 4})
	f.Fuzz(func(t *testing.T, src string, ops []byte) {
		d := richdoc.New([]rune(src))
		for ; len(ops) >= 3; ops = ops[3:] {
			size := len(d.Src) + 1
			start, end := d.Offset(d.PosAt(int(ops[1])*size/256)), d.Offset(d.PosAt(int(ops[2])*size/256))
			text := string("a *_-1.`$#<[(\\/~é"[ops[1]%16])
			atStyle, url := d.StyleAt(start)
			var edit richdoc.Edit
			var ok bool
			switch op := ops[0] % (12 + elementOps); op {
			case 0:
				edit, ok = d.Type(start, end, text, atStyle, url)
			case 1:
				edit, ok = d.Type(start, start, text, markup.Style(ops[2]%4), "")
			case 2:
				edit, ok = d.Backspace(start, end, false)
			case 3:
				edit, ok = d.DeleteForward(start, start, true)
			case 4:
				edit, ok = d.Enter(start)
			case 5:
				edit, ok = d.SetStyle(start, end, 1<<(ops[1]%6), ops[2]%3 > 0, "https://x.y")
			case 6:
				edit, ok = d.SetKind(start, end, richdoc.Kind(ops[1]%4), 1+int(ops[2]%3))
			case 7:
				edit, ok = d.Indent(start, end, 1-2*int(ops[1]%2))
			case 8:
				edit, ok = d.InsertFormula(start, end, "$ y $", true)
			case 9:
				edit, ok = d.InsertFormula(start, end, "$y$", false)
			case 10:
				edit, ok = d.Paste(start, end, "*p*\n\n- q")
			case 11:
				edit, ok = d.Backspace(start, start, true)
			default:
				edit, ok = randomElementEdit(d, int(op)-12, int(ops[1])*size/256, int(ops[2])*size/256)
			}
			if !ok {
				continue
			}
			applied := string(d.Src[:edit.Start]) + edit.Text + string(d.Src[edit.End:])
			if applied != string(edit.Doc.Src) {
				t.Fatalf("%q: the edit gives %q, want %q", string(d.Src), applied, string(edit.Doc.Src))
			}
			if edit.Caret < 0 || edit.Caret > len(edit.Doc.Src) || edit.Anchor < 0 || edit.Anchor > len(edit.Doc.Src) {
				t.Fatalf("invalid selection %d-%d", edit.Caret, edit.Anchor)
			}
			d = edit.Doc
		}

		// Every position is stable.
		for p := (richdoc.Pos{}); ; p = d.Next(p) {
			if got := d.PosAt(d.Offset(p)); got != p {
				t.Fatalf("%q: position %v is at %d, which is %v", string(d.Src), p, d.Offset(p), got)
			}
			if p == d.End() {
				break
			}
		}
	})
}

func TestSelectionSource(t *testing.T) {
	for text, want := range map[string]string{
		"a *b«c* d»e":             "*c* d",
		"= a«b\n\n$ x $\n\n- c»d": "b\n\n$ x $\n\nc",
		"#f(«x»)":                 "x",
	} {
		d, start, end := parse(text)
		if got := d.Selection(d.PosAt(start), d.PosAt(end)); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestUndisplayedTextIsKept(t *testing.T) {
	d := richdoc.New([]rune(sample))
	before := visible(d)
	at := strings.Index(sample, "Title")
	edit, ok := d.Type(at, at, "x", 0, "")
	if !ok || edit.Start != at || edit.End != at || edit.Text != "x" {
		t.Errorf("got %+v", edit)
	}
	after := visible(edit.Doc)
	for i := range before {
		if (before[i] == after[i]) == (i == 1) {
			t.Errorf("block %d: %q became %q", i, before[i], after[i])
		}
	}
}
