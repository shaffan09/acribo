package tests

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"looz.ws/typstify/typst/markup"
	"looz.ws/typstify/typst/richdoc"
)

type blockEdit func(d *richdoc.Doc, block int) (richdoc.Edit, bool)

// inBlock runs an edit for the block with the caret.
func inBlock(edit blockEdit) editFunc {
	return func(d *richdoc.Doc, start, _ int) (richdoc.Edit, bool) { return edit(d, d.PosAt(start).Block) }
}

// inCell runs an edit for the cell with the caret.
func inCell(edit func(d *richdoc.Doc, block, row, col int) (richdoc.Edit, bool)) editFunc {
	return inBlock(func(d *richdoc.Doc, block int) (richdoc.Edit, bool) {
		_, row, col, _ := d.TableAt(block)
		return edit(d, block, row, col)
	})
}

func row(below bool) editFunc {
	return inCell(func(d *richdoc.Doc, block, row, _ int) (richdoc.Edit, bool) { return d.InsertRow(block, row, below) })
}
func column(after bool) editFunc {
	return inCell(func(d *richdoc.Doc, block, _, col int) (richdoc.Edit, bool) { return d.InsertColumn(block, col, after) })
}
func deleteRow(d *richdoc.Doc, block, row, _ int) (richdoc.Edit, bool) {
	return d.DeleteRow(block, row)
}
func deleteColumn(d *richdoc.Doc, block, _, col int) (richdoc.Edit, bool) {
	return d.DeleteColumn(block, col)
}
func align(to string) editFunc {
	return inCell(func(d *richdoc.Doc, block, _, col int) (richdoc.Edit, bool) { return d.SetAlign(block, col, to) })
}
func next(delta int) editFunc {
	return inBlock(func(d *richdoc.Doc, block int) (richdoc.Edit, bool) { return d.NextCell(block, delta) })
}
func block(source string) editFunc {
	return func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) { return d.InsertBlock(start, end, source) }
}
func width(w string) editFunc {
	return inBlock(func(d *richdoc.Doc, block int) (richdoc.Edit, bool) { return d.SetWidth(block, w) })
}
func addParagraph(after bool) editFunc {
	return inBlock(func(d *richdoc.Doc, block int) (richdoc.Edit, bool) { return d.AddParagraph(block, after) })
}
func toggleQuote(d *richdoc.Doc, start, _ int) (richdoc.Edit, bool) { return d.ToggleQuote(start) }

const refused = "(refused)"

func TestElementEdits(t *testing.T) {
	const table = "#table(\n  columns: 2,\n  [a], [b],\n  [c], [d],\n)\n"
	for _, tc := range []struct {
		name string
		text string
		edit editFunc
		want string
	}{
		{"type in a cell", "#table([a|], [b])", typed("x *]"), `#table([ax \*\]|], [b])`},
		{"type in an empty cell", "#table([|], [b])", typed("- x"), `#table([\- x|], [b])`},
		{"type a hash in a cell", "#table([|])", typed("#a"), `#table([\#a|])`},
		{"type over cells", "#table(columns: 2, [«a], [b], [c»], [d])", typed("x"), "#table(columns: 2, [x|], [b], [], [d])"},
		{"delete a character in a cell", "#table([ab|], [b])", backspace, "#table([a|], [b])"},
		{"delete at the start of a cell", "#table([a], [|b])", backspace, refused},
		{"delete at the end of a cell", "#table([a|], [b])", remove, refused},
		{"delete cells", "#table(columns: 2, [«a], [*b*], $x$, [d»])", backspace, "#table(columns: 2, [|], [], [], [])"},
		{"delete an expression", "#table(«$x$», [d])", backspace, "#table([|], [d])"},
		{"delete a table", "a«b\n\n#table([c], [d])\n\ne»f", backspace, "a|f"},
		{"delete a part of a table with other text", "ab\n\n#table([c], [«d])\n\ne»f", backspace, "ab\n\n|f"},
		{"delete up to a table", "a«b\n\n#table([c»], [d])\n\nef", backspace, "a|\n\nef"},
		{"backspace after a table", "#table([a])\n\n|b", backspace, "#table([a|])\n\nb"},
		{"backspace in an empty paragraph after a table", "#table([a])\n\n|\n\nb", backspace, "#table([a|])\n\nb"},
		{"backspace after an image", "#image(\"a\")\n\n|b", backspace, "#image(\"a\")|\n\nb"},
		{"delete an image", "x\n\n«#image(\"a\")»\n\nb", backspace, "x\n\n|\n\nb"},
		{"delete an image with its caption", "x\n\n#figure(image(\"a\")|, caption: [b])\n", backspace, "x\n\n|\n"},
		{"delete a divider forwards", "x|\n\n#pagebreak()\n", remove, "x\n\n#pagebreak()|\n"},
		{"line break in a cell", "#table([a|b])", enter, "#table([a\\ |b])"},
		{"formula in a cell", "#table([a|])", insert("$x$", false), "#table([a$x$|])"},
		{"display formula in a cell", "#table([a|])", insert("$ x $", true), "#table([a$ x $|])"},
		{"bold cells", "#table(columns: 2, [«a], [b], [c»], [d])", style(markup.Bold, true, ""), "#table(columns: 2, [*a*], [b], [*c|*], [d])"},
		{"bold text around a table", "«a\n\n#table([b])\n\nc»", style(markup.Bold, true, ""), "*a*\n\n#table([*b*])\n\n*c|*"},
		{"highlight", "a «b»", style(markup.Highlight, true, ""), "a #highlight[b|]"},
		{"superscript replaces subscript", "a #sub[«b»]", style(markup.Super, true, ""), "a #super[b|]"},
		{"heading around a table", "«a\n\n#table([b])\n\nc»", kind(richdoc.Heading, 1), "= a\n\n#table([b])\n\n= c|"},
		{"paste text into a cell", "#table([a|])", paste("b *c*\n\n- d"), "#table([ab *c*\\ d|])"},
		{"type code in a cell", "#table($x|$, [b])", typed("+(y"), "#table($x+(y|$, [b])"},
		{"code of a cell stays a cell", "#table($x$|, [b])", typed(","), refused + "#table($x$|, [b])"},

		{"row below", strings.Replace(table, "a", "a|", 1), row(true), "#table(\n  columns: 2,\n  [a], [b],\n  [|], [],\n  [c], [d],\n)\n"},
		{"row above", strings.Replace(table, "d", "|d", 1), row(false), "#table(\n  columns: 2,\n  [a], [b],\n  [], [|],\n  [c], [d],\n)\n"},
		{"row at the end", strings.Replace(table, "[c", "[c|", 1), row(true), "#table(\n  columns: 2,\n  [a], [b],\n  [c], [d],\n  [|], [],\n)\n"},
		{"row after an incomplete one", "#table(columns: 2, [a], [b], [c|])", row(true), "#table(columns: 2, [a], [b], [c], [], [|], [])"},
		{"row below a header", "#table(columns: 1, table.header([a|]), [b])", row(true), "#table(columns: 1, table.header([a]), [|], [b])"},
		{"row in a cell with two rows", "#table(columns: 2, table.cell(rowspan: 2)[a|], [b], [c])", row(false), "#table(columns: 2, [|], [], table.cell(rowspan: 2)[a], [b], [c])"},
		{"row between two rows of a cell", "#table(columns: 2, table.cell(rowspan: 2)[a], [b|], [c])", row(true), refused},
		{"delete a row", strings.Replace(table, "a", "a|", 1), inCell(deleteRow), "#table(\n  columns: 2,\n  [|c], [d],\n)\n"},
		{"delete the last row", strings.Replace(table, "d", "d|", 1), inCell(deleteRow), "#table(\n  columns: 2,\n  [a], [|b],\n)\n"},
		{"delete a header", "#table(table.header([a|]), [b])", inCell(deleteRow), "#table([|b])"},
		{"delete the only row", "x\n\n#table([a|])\n\ny", inCell(deleteRow), "x\n\n|\n\ny"},
		{"column after", strings.Replace(table, "a", "a|", 1), column(true), "#table(\n  columns: 3,\n  [a], [|], [b],\n  [c], [], [d],\n)\n"},
		{"column before", strings.Replace(table, "a", "a|", 1), column(false), "#table(\n  columns: 3,\n  [|], [a], [b],\n  [], [c], [d],\n)\n"},
		{"column at the end", strings.Replace(table, "d", "d|", 1), column(true), "#table(\n  columns: 3,\n  [a], [b], [],\n  [c], [d], [|],\n)\n"},
		{"first column", "#table([a|], [b])", column(true), "#table(columns: 2, [a], [|], [b], [])"},
		{"column with a width", "#table(columns: (1fr, 2cm), align: (left, right), [a], [b|])", column(true), "#table(columns: (1fr, 2cm, auto), align: (left, right, right), [a], [b], [|])"},
		{"delete a column", strings.Replace(table, "[b", "[b|", 1), inCell(deleteColumn), "#table(\n  columns: 1,\n  [|a],\n  [c],\n)\n"},
		{"delete a column in a header", "#table(columns: 2, table.header([a|], [b]), [c], [d])", inCell(deleteColumn), "#table(columns: 1, table.header([|b]), [d])"},
		{"add a header", strings.Replace(table, "d", "d|", 1), inBlock((*richdoc.Doc).ToggleHeader), "#table(\n  columns: 2,\n  table.header([a], [b]),\n  [c], [|d],\n)\n"},
		{"remove a header", "#table(columns: 2, table.header([a|], [b]), [c])", inBlock((*richdoc.Doc).ToggleHeader), "#table(columns: 2, [|a], [b], [c])"},
		{"align", strings.Replace(table, "d", "d|", 1), align("center"), "#table(\n  columns: 2,\n  align: (auto, center),\n  [a], [b],\n  [c], [|d],\n)\n"},
		{"change the alignment", "#table(columns: 2, align: left + horizon, [a], [b|])", align("right"), "#table(columns: 2, align: (left + horizon, right + horizon), [a], [|b])"},
		{"next cell", "#table([|a], [b])", next(1), "#table([a], [b|])"},
		{"previous cell", "#table([a], [|b])", next(-1), "#table([a|], [b])"},
		{"a new row after the last cell", "#table(columns: 2, [a], [b|])", next(1), "#table(columns: 2, [a], [b], [|], [])"},

		{"add a caption", "#table([a|]) <t>\n", inBlock((*richdoc.Doc).ToggleCaption), "#figure(\n  table([a]),\n  caption: [|],\n) <t>\n"},
		{"add a caption to a figure", "#figure(image(\"a\")|)\n", inBlock((*richdoc.Doc).ToggleCaption), "#figure(image(\"a\"), caption: [|])\n"},
		{"remove a caption", "#figure(image(\"a\"), caption: [b|])\n", inBlock((*richdoc.Doc).ToggleCaption), "#figure(|image(\"a\"))\n"},
		{"leave a caption", "#figure(image(\"a\"), caption: [b|])\n\nc", enter, "#figure(image(\"a\"), caption: [b])\n\n|\n\nc"},
		{"set a width", "#image(\"a\")|", width("50%"), "#|image(\"a\", width: 50%)"},
		{"change a width", "#image(\"a\", width: 20%, height: 2cm)|", width("50%"), "#|image(\"a\", width: 50%, height: 2cm)"},
		{"remove a width", "#image(\"a\", width: 20%)|", width(""), "#|image(\"a\")"},

		{"insert a table", "a|b\n\nc", block(richdoc.TableSource(2, 2, true)), "ab\n\n#table(\n  columns: 2,\n  table.header([|], []),\n  [], [],\n)\n\nc"},
		{"insert into an empty document", "|", block("#table([])"), "#table([|])\n"},
		{"insert in an empty paragraph", "a\n\n|\n\nb", block("#table([])"), "a\n\n#table([|])\n\nb"},
		{"insert after a table", "#table([a|])\nb", block("#table([])"), "#table([a])\n\n#table([|])\n\nb"},
		{"insert a page break", "a|\n\nb", block("#pagebreak()"), "a\n\n#pagebreak()\n\n|b"},
		{"insert a page break at the end", "a|", block("#pagebreak()"), "a\n\n#pagebreak()\n|"},
		{"insert instead of text", "a«b\n\nc»", block("#table([])"), "a\n\n#table([|])\n"},
		{"paragraph after a table", "#table([a|])", addParagraph(true), "#table([a])\n|"},
		{"paragraph before a table", "#table([a|])", addParagraph(false), "|\n\n#table([a])"},
		{"paragraph between tables", "#table([a|])\n#table([b])", addParagraph(true), "#table([a])\n\n|\n\n#table([b])"},

		{"start a code block", "a\n\n|", func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) {
			e, _ := typed("```go")(d, start, end)
			return e.Doc.Enter(e.Caret)
		}, "a\n\n```go\n|\n```"},
		{"type in a code block", "```go\n|\n```\n", typed("a #b\"\""), "```go\na #b\"\"|\n```\n"},
		{"line in a code block", "```\na|\n```\n", enter, "```\na\n|\n```\n"},
		{"leave a code block", "```\na\n|\n```\n\nb", enter, "```\na\n```\n\n|\n\nb"},
		{"remove an empty code block", "a\n\n```\n|\n```\n", backspace, "a\n\n|\n"},
		{"the end of a code block", "```\n``|\n```\n", typed("`"), refused + "```\n``|\n```\n"},
		{"quote", "a *b|*\n\nc", toggleQuote, "#quote(block: true)[a *b|*]\n\nc"},
		{"no quote", "#quote(block: true)[|a]\n\nc", backspace, "|a\n\nc"},
		{"leave a quote", "#quote(block: true)[a|]\n\nc", enter, "#quote(block: true)[a]\n\n|\n\nc"},

		{"add a footnote", "a| b", func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) {
			return d.ReplaceInline(start, end, "#footnote[c]")
		}, "a#footnote[c]| b"},
		{"a footnote with an open bracket", "a| b", func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) {
			return d.ReplaceInline(start, end, "#footnote[c]]")
		}, refused},
		{"paste a table", "a|\n\nb", paste("#table([x])"), "a\n\n#table([|x])\n\nb"},
		{"paste cells", "|", paste("a\tb*\n1\t\n"), "#table(\n  columns: 2,\n  [|a], [b\\*],\n  [1], [],\n)\n"},
		{"paste cells into a table", "#table(columns: 2, [a], [b], [c|], [d])", paste("1\t2\n3\t4"), "#table(columns: 2, [a], [b], [1], [2], [3], [4|])"},
		{"code while it is typed", "|", typed("#image(\"a"), "#image(\"a|\")"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, start, end := parse(tc.text)
			edit, ok := tc.edit(d, start, end)
			want := strings.TrimPrefix(tc.want, refused)
			if want == "" {
				if ok {
					t.Errorf("got %q", format(edit.Doc.Src, edit.Caret))
				}
				return
			}
			if !ok {
				t.Fatal("the edit is not possible")
			}
			if got := format(edit.Doc.Src, edit.Caret); got != want {
				t.Errorf("\n got %q\nwant %q", got, want)
			}
		})
	}
}

func TestElementSelection(t *testing.T) {
	for text, want := range map[string]string{
		"#table(columns: 2, [«a], [b], [*c*»], [d])": "#table(\n  columns: 1,\n  [a], [*c*],\n)",
		"x«y\n\n#table([a], [b»])\n":                 "y\n\n#table([a], [b])",
		"#table([a«b»c])":                            "b",
		"«#image(\"a\")»":                            "#image(\"a\")",
		"```\n«a\nb»\n```":                           "a\nb",
	} {
		d, start, end := parse(text)
		if got := d.Selection(d.PosAt(start), d.PosAt(end)); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

// TestShowSource edits the code of an element until the caret leaves it.
func TestShowSource(t *testing.T) {
	d, start, _ := parse("a\n\n#image(\"b\")|\n\nc")
	edit, ok := d.ShowSource(d.PosAt(start).Block)
	if !ok || edit.Doc.KeptSource() != 1 || edit.Changes() {
		t.Fatalf("got %+v", edit)
	}
	edit, ok = edit.Doc.Type(edit.Caret+8, edit.Caret+8, "x", 0, "")
	if !ok || edit.Doc.KeptSource() != 1 || string(edit.Doc.Src) != "a\n\n#image(\"xb\")\n\nc" {
		t.Errorf("got %q", string(edit.Doc.Src))
	}
	if d := richdoc.New(edit.Doc.Src); d.KeptSource() != -1 || d.Blocks[1].Kind != richdoc.Object {
		t.Error("the image is not displayed")
	}
}

// elementOps is the number of different edits.
const elementOps = 30

// randomElementEdit changes a document with elements.
func randomElementEdit(d *richdoc.Doc, op, a, b int) (richdoc.Edit, bool) {
	size := len(d.Src) + 1
	start, end := d.Offset(d.PosAt(a%size)), d.Offset(d.PosAt(b%size))
	at := d.PosAt(start).Block
	_, row, col, _ := d.TableAt(at)
	switch op % elementOps {
	case 0:
		return d.InsertRow(at, row, b%2 == 0)
	case 1:
		return d.InsertColumn(at, col, b%2 == 0)
	case 2:
		return d.DeleteRow(at, row)
	case 3:
		return d.DeleteColumn(at, col)
	case 4:
		return d.ToggleHeader(at)
	case 5:
		return d.SetAlign(at, col, []string{"left", "center", "auto"}[b%3])
	case 6:
		return d.NextCell(at, 1-b%2*2)
	case 7:
		return d.ToggleCaption(at)
	case 8:
		return d.InsertBlock(start, end, []string{richdoc.TableSource(2, 2, true), "```\nx\n```", "#image(\"a\")", "#pagebreak()"}[b%4])
	case 9:
		return d.AddParagraph(at, b%2 == 0)
	case 10:
		return d.ToggleQuote(start)
	case 11:
		return d.Enter(start)
	case 12:
		return d.Backspace(start, start, false)
	case 13:
		return d.Backspace(start, end, false)
	case 14:
		return d.DeleteForward(start, start, false)
	case 15:
		return d.SetStyle(start, end, 1<<(b%9), b%2 == 0, "https://x.y")
	case 16:
		return d.Paste(start, end, []string{"1\t2\n3\t4", "a *b*\n\nc", "#table([x], [y])"}[b%3])
	case 17:
		return d.SetWidth(at, []string{"", "50%"}[b%2])
	case 18:
		return d.SetKind(start, end, richdoc.Kind(b%4), 1)
	case 20:
		return d.MergeCells(start, end)
	case 21:
		return d.SplitCell(at)
	case 22:
		return d.MoveRow(at, row, 1-b%2*2)
	case 23:
		return d.MoveColumn(at, col, 1-b%2*2)
	case 24:
		return d.SetColumnWidth(at, col, []string{"auto", "20%", "1fr"}[b%3])
	case 25:
		return d.MoveBlocks(start, start, b%2 == 0)
	case 26:
		return d.Duplicate(start, start)
	case 27:
		if targets := d.Targets(); len(targets) > 0 {
			return d.InsertReference(start, start, targets[b%len(targets)])
		}
		return richdoc.Edit{}, false
	case 28:
		return d.ReplaceMatches(d.Find(string("abe"[b%3]), false), []string{"", "x", "*y"}[a%3])
	}
	style, url := d.StyleAt(start)
	return d.Type(start, end, string("ab *][,\"-"[b%9]), style, url)
}

const elementSample = "a\n\n#table(\n  columns: 2,\n  table.header([b], [c]),\n  $d$, [e *f*],\n  table.cell(colspan: 2)[n],\n) <g>\n\n#figure(image(\"h\"), caption: [i])\n\n#quote(block: true)[j]\n\n```k\nl\n```\n\n- m\n"

// TestElementStructure checks that random edits result in valid Typst code.
func TestElementStructure(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 8))
	const image = `#let image(path, width: auto) = [(image)]` + "\n"
	var sources []string
	used := make([]int, elementOps)
	for range 1200 {
		d := richdoc.New([]rune(elementSample))
		for range 4 + random.IntN(16) {
			op := random.IntN(elementOps)
			if op == 16 || op == 19 || op == 28 || op == 29 {
				// Random changes of code are not always valid.
				if slices.ContainsFunc(d.Blocks, func(b richdoc.Block) bool { return b.Kind == richdoc.Code && b.Part.Kind == markup.CellPart }) {
					continue
				}
			}
			if edit, ok := randomElementEdit(d, op, random.IntN(1000), random.IntN(1000)); ok {
				used[op]++
				d = edit.Doc
			}
		}
		for i := range d.Blocks {
			if d.Blocks[i].Kind == richdoc.Source {
				t.Errorf("%q: block %d is source code: %q", string(d.Src), i, d.Source(i))
				break
			}
		}
		sources = append(sources, image+string(d.Src))
	}
	for op, count := range used {
		if count < 10 {
			t.Errorf("edit %d was only possible %d times", op, count)
		}
	}
	failed := 0
	for i, got := range compileAll(t, sources) {
		if strings.HasPrefix(got, "(error") {
			if failed++; failed <= 10 {
				t.Errorf("%q: %s", sources[i], got)
			}
		}
	}
	t.Logf("%d of %d fail", failed, len(sources))
}
