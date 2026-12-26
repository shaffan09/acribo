package tests

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"acribo/typst/markup"
	"acribo/typst/richdoc"
)

// program describes the content of all documents. Styles are written like (strong:text).
const program = `
#let show-all(c) = {
  if c == none { return "" }
  let f = repr(c.func())
  if f == "text" or f == "symbol" { return c.text }
  if f == "space" { return " " }
  if f == "linebreak" { return "\n" }
  if f == "parbreak" { return "¶" }
  if f == "smartquote" { return if c.double { "\"" } else { "'" } }
  if f == "raw" { return "(raw:" + c.text + ")" }
  if f == "sequence" { return c.children.map(show-all).join() }
  if f == "link" and c.body == [#c.dest] { return c.dest }
  if f == "item" { return "(item:" + show-all(c.body) + ")" }
  if c.has("body") { return "(" + f + ":" + show-all(c.body) + ")" }
  if c.has("child") { return show-all(c.child) }
  "(" + f + ")"
}
#metadata(json(bytes(sys.inputs.docs)).map(src => {
  let c = eval(src, mode: "markup")
  if type(c) == content { show-all(c) } else { "" }
})) <result>
`

func compile(t *testing.T, docs []string) ([]string, error) {
	t.Helper()
	typst, err := exec.LookPath("typst")
	if err != nil {
		t.Skip("typst is not installed")
	}
	input, err := json.Marshal(docs)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(typst, "query", "-", "<result>", "--field", "value", "--one", "--input", "docs="+string(input))
	cmd.Stdin = strings.NewReader(program)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.New(stderr.String())
	}
	var result []string
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatal(err)
	}
	return result, nil
}

// compileAll is like compile, but returns errors as results.
func compileAll(t *testing.T, docs []string) []string {
	t.Helper()
	result, err := compile(t, docs)
	if err == nil {
		return result
	}
	if len(docs) == 1 {
		message, _, _ := strings.Cut(err.Error(), "\n")
		return []string{"(" + message + ")"}
	}
	half := len(docs) / 2
	return append(compileAll(t, docs[:half]), compileAll(t, docs[half:])...)
}

// describe returns what the document should look like in the notation of the program.
func describe(d *richdoc.Doc) string {
	var out strings.Builder
	for i, b := range d.Blocks {
		if i > 0 {
			out.WriteString("¶")
		}
		if strings.HasPrefix(d.Source(i), "/*") && b.Kind == richdoc.Source {
			continue
		}
		if b.Kind == richdoc.Source || b.Kind == richdoc.Math {
			out.WriteString("(source)")
			continue
		}
		open := markup.Style(0)
		names := map[markup.Style]string{markup.Bold: "strong", markup.Italic: "emph", markup.Code: "raw"}
		items := d.Items(i)
		for _, it := range append(items, richdoc.Item{}) {
			if it.Kind == markup.Comment {
				it.Text = "" // Typst ignores it.
			}
			if open != 0 && it.Style != open {
				out.WriteString(")")
				open = 0
			}
			if it.Style != open {
				out.WriteString("(" + names[it.Style] + ":")
				open = it.Style
			}
			out.WriteString(it.Text)
		}
	}
	return out.String()
}

// withNote inserts a comment, if it is possible.
func withNote(d *richdoc.Doc, at int) *richdoc.Doc {
	c, ok := markup.InsertNote(d.Src, at, at, markup.Note{Text: "= n"})
	if !ok {
		return d
	}
	return richdoc.New(c.Apply(d.Src))
}

var shorthands = strings.NewReplacer("–", "--", "—", "---", "…", "...", "−", "-", "’", "'", "‘", "'", "“", `"`, "”", `"`)

// TestTypedText checks that Typst displays typed characters as they are displayed here.
func TestTypedText(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	const chars = "ab 1*_`$#<>@~[]/\\=+-:.;(){}\"'"
	var docs []*richdoc.Doc
	var sources []string
	for range 1500 {
		d, at := richdoc.New(nil), 0
		for range 2 + random.IntN(9) {
			char := string(chars[random.IntN(len(chars))])
			if d.Len(0) == 0 && char == "#" {
				continue // This starts code.
			}
			style, url := d.StyleAt(at)
			if random.IntN(5) == 0 {
				style = []markup.Style{0, markup.Bold, markup.Italic, markup.Code}[random.IntN(4)]
			}
			if random.IntN(12) == 0 {
				d = withNote(d, at)
			}
			if edit, ok := d.Type(at, at, char, style, url); ok {
				d, at = edit.Doc, edit.Caret
			}
		}
		if k := d.Blocks[0].Kind; k != richdoc.Paragraph {
			continue // A list or a heading was started.
		}
		docs = append(docs, d)
		sources = append(sources, string(d.Src))
	}

	failed := 0
	for i, got := range compileAll(t, sources) {
		want := strings.TrimRight(describe(docs[i]), " ")
		got = strings.TrimRight(shorthands.Replace(got), " ")
		// Typst joins spaces.
		normalize := func(s string) string {
			return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' }), " ")
		}
		if normalize(got) != normalize(want) {
			if failed++; failed <= 15 {
				t.Errorf("%q is displayed as\n     %q\nwant %q", sources[i], got, want)
			}
		}
	}
	t.Logf("%d of %d differ", failed, len(sources))
}

// outline is like describe for documents with several blocks and bold text.
func outline(d *richdoc.Doc) string {
	var out strings.Builder
	for i, b := range d.Blocks {
		switch b.Kind {
		case richdoc.Heading:
			out.WriteString("(heading:")
		case richdoc.Bullet, richdoc.Numbered:
			out.WriteString("(item:")
		case richdoc.Source, richdoc.Math:
			if strings.HasPrefix(d.Source(i), "/*") {
				continue
			}
			out.WriteString("(" + d.Source(i))
		}
		bold := false
		for _, it := range d.Items(i) {
			if it.Kind == markup.Comment {
				continue
			}
			if isBold := it.Style&markup.Bold != 0; isBold != bold {
				bold = isBold
				if bold {
					out.WriteString("(strong:")
				}
			}
			out.WriteString(it.Text)
		}
	}
	return out.String()
}

// TestBlockStructure checks that Typst finds the same blocks after random edits.
func TestBlockStructure(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	var docs []*richdoc.Doc
	var sources []string
	for range 1500 {
		d := richdoc.New([]rune("a b\n\n- c\n- d\n\n= e\nf *g h*"))
		for range 3 + random.IntN(12) {
			pos := func() int { return d.Offset(d.PosAt(random.IntN(len(d.Src) + 1))) }
			start, end := pos(), pos()
			var edit richdoc.Edit
			var ok bool
			switch random.IntN(10) {
			case 9:
				d = withNote(d, start)
			case 0, 1:
				edit, ok = d.Enter(start)
			case 2:
				edit, ok = d.Backspace(start, start, random.IntN(2) == 0)
			case 3:
				edit, ok = d.SetKind(start, end, richdoc.Kind(random.IntN(4)), 1+random.IntN(3))
			case 4:
				edit, ok = d.Indent(start, start, 1-2*random.IntN(2))
			case 5:
				edit, ok = d.SetStyle(start, end, markup.Bold, random.IntN(3) > 0, "")
			case 6:
				edit, ok = d.Paste(start, start, []string{"x\n\n+ y", "- *z*", "1. x", "u v"}[random.IntN(4)])
			case 7:
				edit, ok = d.DeleteForward(start, start, random.IntN(2) == 0)
			case 8:
				edit, ok = d.Type(start, start, string("ab-+=1. *_"[random.IntN(10)]), 0, "")
			}
			if ok {
				d = edit.Doc
			}
		}
		if slices.ContainsFunc(d.Blocks, func(b richdoc.Block) bool {
			return b.Kind == richdoc.Source && strings.TrimSpace(strings.ReplaceAll(string(d.Src[b.Start:b.End]), "/* @note: = n */", "")) != ""
		}) {
			continue // The source code of a comment was edited.
		}
		docs = append(docs, d)
		sources = append(sources, string(d.Src))
	}

	failed := 0
	ignored := strings.NewReplacer(")", "", " ", "", "¶", "", "\n", "")
	for i, got := range compileAll(t, sources) {
		// Only a comment is bold in (strong:).
		if want := ignored.Replace(outline(docs[i])); ignored.Replace(strings.ReplaceAll(strings.ReplaceAll(shorthands.Replace(got), "(strong:)", ""), ")(strong:", "")) != want {
			if failed++; failed <= 12 {
				t.Errorf("%q is displayed as\n     %q\nwant %q", sources[i], got, want)
			}
		}
	}
	t.Logf("%d of %d differ", failed, len(sources))
}
