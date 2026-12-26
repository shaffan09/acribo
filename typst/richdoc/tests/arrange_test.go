package tests

import (
	"slices"
	"strings"
	"testing"

	"acribo/typst/richdoc"
)

func moveRow(delta int) editFunc {
	return inCell(func(d *richdoc.Doc, block, row, _ int) (richdoc.Edit, bool) { return d.MoveRow(block, row, delta) })
}
func moveColumn(delta int) editFunc {
	return inCell(func(d *richdoc.Doc, block, _, col int) (richdoc.Edit, bool) { return d.MoveColumn(block, col, delta) })
}
func columnWidth(width string) editFunc {
	return inCell(func(d *richdoc.Doc, block, _, col int) (richdoc.Edit, bool) {
		return d.SetColumnWidth(block, col, width)
	})
}
func moveBlocks(down bool) editFunc {
	return func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) { return d.MoveBlocks(start, end, down) }
}
func label(name string) editFunc {
	return inBlock(func(d *richdoc.Doc, block int) (richdoc.Edit, bool) { return d.SetLabel(block, name) })
}

// reference inserts a reference to a target with a title.
func reference(title string) editFunc {
	return func(d *richdoc.Doc, start, end int) (richdoc.Edit, bool) {
		for _, t := range d.Targets() {
			if t.Title == title {
				return d.InsertReference(start, end, t)
			}
		}
		return richdoc.Edit{}, false
	}
}
func replaceAll(old, text string) editFunc {
	return func(d *richdoc.Doc, _, _ int) (richdoc.Edit, bool) {
		return d.ReplaceMatches(d.Find(old, false), text)
	}
}

func TestArrange(t *testing.T) {
	merge, duplicate := (*richdoc.Doc).MergeCells, (*richdoc.Doc).Duplicate
	split := inBlock((*richdoc.Doc).SplitCell)
	const table = "#table(\n  columns: 3,\n  [a], [b], [c],\n  [d], [e], [f],\n)\n"
	at := func(cell string) string { return strings.Replace(table, "["+cell, "["+cell+"|", 1) }
	between := func(from, to string) string {
		return strings.Replace(strings.Replace(table, "["+from, "[«"+from, 1), to+"]", to+"»]", 1)
	}
	for _, tc := range []struct {
		name string
		text string
		edit editFunc
		want string
	}{
		{"merge two columns", between("a", "b"), merge, "#table(\n  columns: 3,\n  table.cell(colspan: 2)[|a \\ b], [c],\n  [d], [e], [f],\n)\n"},
		{"merge two rows", between("c", "f"), merge, "#table(\n  columns: 3,\n  [a], [b], table.cell(rowspan: 2)[|c \\ f],\n  [d], [e],\n)\n"},
		{"merge a rectangle", between("b", "f"), merge, "#table(\n  columns: 3,\n  [a], table.cell(colspan: 2, rowspan: 2)[|b \\ c \\ e \\ f],\n  [d],\n)\n"},
		{"merge everything", between("a", "f"), merge, "#table(\n  columns: 3,\n  table.cell(colspan: 3, rowspan: 2)[|a \\ b \\ c \\ d \\ e \\ f],\n)\n"},
		{"merge with empty cells", "#table(columns: 2, [«], [b»])", merge, "#table(columns: 2, table.cell(colspan: 2)[|b])"},
		{"merge expressions", "#table(columns: 3, [«a], $x$, image(\"b\")»)", merge, "#table(columns: 3, table.cell(colspan: 3)[|a \\ $x$ \\ #image(\"b\")])"},
		{"merge a merged cell", "#table(columns: 3, table.cell(colspan: 2, fill: red)[«a], [b»], [c], [d], [e])", merge, "#table(columns: 3, table.cell(fill: red, colspan: 3)[|a \\ b], [c], [d], [e])"},
		{"merge around a merged cell", "#table(columns: 2, [«a], table.cell(rowspan: 2)[b»], [c])", merge, "#table(columns: 2, table.cell(colspan: 2, rowspan: 2)[|a \\ b \\ c])"},
		{"merge a header with a row", "#table(columns: 1, table.header([«a]), [b»])", merge, refused},
		{"merge in a header", "#table(columns: 2, table.header([«a], [b»]), [c])", merge, "#table(columns: 2, table.header(table.cell(colspan: 2)[|a \\ b]), [c])"},
		{"merge one cell", at("a"), merge, refused},
		{"split columns", "#table(columns: 3, table.cell(colspan: 2)[a|], [b])", split, "#table(columns: 3, [|a], [], [b])"},
		{"split rows", "#table(\n  columns: 2,\n  table.cell(rowspan: 2, align: center)[a|], [b],\n  [c],\n)", split, "#table(\n  columns: 2,\n  table.cell(align: center)[|a], [b],\n  [], [c],\n)"},
		{"split at the end of a row", "#table(columns: 2, [a], table.cell(rowspan: 2)[b|], [c], [d], [e])", split, "#table(columns: 2, [a], [|b], [c], [], [d], [e])"},
		{"split everything", "#table(\n  columns: 2,\n  table.cell(colspan: 2, rowspan: 2)[a|],\n)", split, "#table(\n  columns: 2,\n  [|a], [],\n  [], [],\n)"},
		{"split an ordinary cell", at("a"), split, refused},

		{"row down", at("b"), moveRow(1), "#table(\n  columns: 3,\n  [d], [e], [f],\n  [a], [|b], [c],\n)\n"},
		{"row up", at("e"), moveRow(-1), "#table(\n  columns: 3,\n  [d], [|e], [f],\n  [a], [b], [c],\n)\n"},
		{"first row up", at("a"), moveRow(-1), refused},
		{"row into the header", "#table(columns: 2, table.header([a], [b]), [c|], [d])", moveRow(-1), "#table(columns: 2, table.header([|c], [d]), [a], [b])"},
		{"incomplete row", "#table(columns: 2, [a|], [b], [c])", moveRow(1), "#table(columns: 2, [c], [], [|a], [b])"},
		{"row with a cell in two rows", "#table(columns: 2, table.cell(rowspan: 2)[a], [b|], [c])", moveRow(1), refused},
		{"column right", at("d"), moveColumn(1), "#table(\n  columns: 3,\n  [b], [a], [c],\n  [e], [|d], [f],\n)\n"},
		{"column with a width", "#table(columns: (1fr, 2cm), align: (left, right), [a], [b|])", moveColumn(-1), "#table(columns: (2cm, 1fr), align: (right, left), [|b], [a])"},
		{"last column right", at("c"), moveColumn(1), refused},
		{"column next to a cell in two rows", "#table(columns: 2, table.cell(rowspan: 2)[a|], [b], [c])", moveColumn(1), "#table(columns: 2, [b], table.cell(rowspan: 2)[|a], [c])"},
		{"column in a merged cell", "#table(columns: 3, table.cell(colspan: 2)[a], [b], [c|], [d], [e])", moveColumn(1), "#table(columns: 3, table.cell(colspan: 2)[a], [b], [d], [|c], [e])"},
		{"column across a merged cell", "#table(columns: 3, table.cell(colspan: 2)[a], [b], [c], [d|], [e])", moveColumn(1), refused},
		{"column in an incomplete row", "#table(columns: 2, [a|], [b], [c])", moveColumn(1), "#table(columns: 2, [b], [|a], [], [c])"},
		{"width", at("b"), columnWidth("20%"), strings.Replace(strings.Replace(table, "[b", "[|b", 1), "3", "(auto, 20%, auto)", 1)},
		{"width of the only column", "#table([a|])", columnWidth("20%"), "#table(columns: (20%,), [|a])"},
		{"automatic width", "#table(columns: (auto, 20%), [a], [b|])", columnWidth("auto"), "#table(columns: 2, [a], [|b])"},

		{"delete a column with rows of one cell", "#table(columns: 2, table.cell(rowspan: 3)[a], [b|], [c], [d])", inCell(deleteColumn), "#table(columns: 1, table.cell(rowspan: 3)[|a])"},

		{"paragraph up", "a\n\nb|c\n", moveBlocks(false), "b|c\n\na\n"},
		{"paragraph down", "a|\nb\n\n= c\n\nd", moveBlocks(true), "= c\n\na|\nb\n\nd"},
		{"first paragraph up", "a|\n\nb", moveBlocks(false), refused},
		{"last paragraph down", "a\n\nb|\n", moveBlocks(true), refused},
		{"over a table", "a|\n\n#table([b]) <c>\n\nd", moveBlocks(true), "#table([b]) <c>\n\na|\n\nd"},
		{"table up", "a\n\n#figure(\n  image(\"b\"),\n  caption: [c|],\n)\n\nd", moveBlocks(false), "#figure(\n  image(\"b\"),\n  caption: [c|],\n)\n\na\n\nd"},
		{"item down", "- a|\n- b\n- c", moveBlocks(true), "- b\n- a|\n- c"},
		{"item with nested ones", "- a|\n  - b\n- c\n  - d\n- e", moveBlocks(true), "- c\n  - d\n- a|\n  - b\n- e"},
		{"item over nested ones", "- a\n  - b\n- c|", moveBlocks(false), "- c|\n- a\n  - b"},
		{"nested item out of its list", "- a\n  - b|", moveBlocks(false), refused},
		{"numbers", "1. a\n2. b|", moveBlocks(false), "1. b|\n2. a"},
		{"paragraph over an item", "- a\n- b\n\nc|", moveBlocks(false), "- a\n\nc|\n\n- b"},
		{"several paragraphs", "a\n\n«b\n\nc»\n\nd", moveBlocks(false), "b\n\nc|\n\na\n\nd"},
		{"duplicate a paragraph", "a|b\n\nc", duplicate, "ab\n\na|b\n\nc"},
		{"duplicate an item", "- a\n  - b|\n- c", duplicate, "- a\n  - b\n  - b|\n- c"},
		{"duplicate a heading with a label", "= a| <b>\n\nc", duplicate, "= a <b>\n\n= a|\n\nc"},
		{"duplicate a row", at("e"), duplicate, "#table(\n  columns: 3,\n  [a], [b], [c],\n  [d], [e], [f],\n  [d], [|e], [f],\n)\n"},
		{"duplicate an image", "#image(\"a\")|\n\nb", duplicate, "#image(\"a\")\n\n#image(\"a\")|\n\nb"},

		{"label a heading", "= a|\n\nb", label("c"), "= a| <c>\n\nb"},
		{"rename a label", "= a <b>|\n\n@b and #link(<b>)[c].", label("d"), "= a| <d>\n\n@d and #link(<d>)[c]."},
		{"remove a label", "= a <b>|\n\nc", label(""), "= a|\n\nc"},
		{"used label", "= a|\n\n= b <c>", label("c"), refused},
		{"invalid label", "= a|", label("c d"), refused},
		{"label a figure", "#figure(image(\"a\")|)\n\nb", label("c"), "#figure(|image(\"a\")) <c>\n\nb"},
		{"label a formula", "$ x $|\n\nb", label("c"), "|$ x $ <c>\n\nb"},
		{"rename the label of a formula", "$ x $| <b>\n\n@b", label("c"), "|$ x $ <c>\n\n@c"},

		{"reference a figure", "see |\n\n#figure(image(\"a\"), caption: [My *Cat*!])\n", reference("My Cat!"), "see @fig:my-cat|\n\n#figure(image(\"a\"), caption: [My *Cat*!]) <fig:my-cat>\n"},
		{"reference a table before", "#figure(table([a]), caption: [B]) <c>\n\nsee «x»", reference("B"), "#figure(table([a]), caption: [B]) <c>\n\nsee @c|"},
		{"reference a numbered heading", "#set heading(numbering: \"1.\")\n\n= A b\n\nsee |.", reference("A b"), "#set heading(numbering: \"1.\")\n\n= A b <sec:a-b>\n\nsee @sec:a-b|."},
		{"link to a heading", "= A b\n\nsee |.", reference("A b"), "= A b <sec:a-b>\n\nsee #link(<sec:a-b>)[A b]|."},
		{"reference before a letter", "= A <a>\n\n@a |b", reference("A"), "= A <a>\n\n@a #ref(<a>)|b"},
		{"reference with a used name", "= A\n\n= A! <sec:a>\n\n|", reference("A"), "= A <sec:a-2>\n\n= A! <sec:a>\n\n#link(<sec:a-2>)[A]|"},
		{"reference in a cell", "= A <a>\n\n@a\n\n#table([b |])", reference("A"), "= A <a>\n\n@a\n\n#table([b @a|])"},

		{"type after a reference", "see @fig|, b", typed("s"), "see #ref(<fig>)s|, b"},

		{"replace one", "a b c|", replaceAll("B", "x*"), "a x\\*| c"},
		{"replace with styles", "a *ba* a|\n\n#table([aa], $a$)\n\n$ a $\n\na", replaceAll("a", "x"), "|x *bx* x\n\n#table([xx], $x$)\n\n$ a $\n\nx"},
		{"replace with nothing", "a b *b* c|", replaceAll("b ", ""), "|a c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, start, end := parse(tc.text)
			edit, ok := tc.edit(d, start, end)
			if tc.want == refused {
				if ok {
					t.Errorf("got %q", format(edit.Doc.Src, edit.Caret))
				}
				return
			}
			if !ok {
				t.Fatal("the edit is not possible")
			}
			if got := format(edit.Doc.Src, edit.Caret); got != tc.want {
				t.Errorf("\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestTargets(t *testing.T) {
	d := richdoc.New([]rune("= One\n\n== Two <two>\n\n@two\n\n$ x + 1 $\n\n$ y $ <y>\n\n#figure(table([a]), caption: [Tab])\n\n#table([b])\n\n=\n"))
	var got []string
	for _, target := range d.Targets() {
		link := ""
		if target.IsLink {
			link = " link"
		}
		got = append(got, target.Title+"/"+target.Label+link)
	}
	want := []string{"One/ link", "Two/two", "y/y", "Tab/"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func match(block, from, to int) richdoc.Match { return richdoc.Match{Block: block, From: from, To: to} }

func TestFind(t *testing.T) {
	d := richdoc.New([]rune("Ab #emph[a]b\n\n#table([xAB])\n\n$ a b $\n\n#set ab\n"))
	if got, want := d.Find("ab", false), []richdoc.Match{match(0, 0, 2), match(0, 3, 5), match(1, 1, 3), match(3, 5, 7)}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got, want := d.Find("AB", true), []richdoc.Match{match(1, 1, 3)}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := d.Find("", false); got != nil {
		t.Errorf("got %v", got)
	}
}

func TestWords(t *testing.T) {
	for text, want := range map[string]int{
		"":                                     0,
		"One two, #strong[thr]ee don't re-do.": 5,
		"= A\n\n#set text(red)\n\n- 日本 b 3.":   5,
		"#table([a b], [$x$ c])":               3,
	} {
		if got := richdoc.New([]rune(text)).Words(); got != want {
			t.Errorf("%q has %d words, want %d", text, got, want)
		}
	}
}

func TestWordsIn(t *testing.T) {
	src := "Before it.\n\n= First one\n\nSome *bold* text.\n\n== Inner\n\nMore\n\n= Second\n\nEnd here"
	d := richdoc.New([]rune(src))
	for text, want := range map[string]int{
		"Before it.":        2,
		"efore i":           2,
		"*bold*":            1,
		"\n\n":              0,
		"text.\n\n== Inner": 2,
		src:                 12,
	} {
		start := strings.Index(src, text)
		if got := d.WordsIn(start, start+len(text)); got != want {
			t.Errorf("%q has %d words, want %d", text, got, want)
		}
	}
	for at, want := range map[string][2]string{
		"Some":     {"First one", "= First one\n\nSome *bold* text.\n\n== Inner\n\nMore\n\n"},
		"More":     {"Inner", "== Inner\n\nMore\n\n"},
		"= Second": {"Second", "= Second\n\nEnd here"},
		"here":     {"Second", "= Second\n\nEnd here"},
	} {
		title, start, end, ok := d.Section(strings.Index(src, at))
		if got := [2]string{title, src[start:end]}; !ok || got != want {
			t.Errorf("the section at %q is %q, want %q", at, got, want)
		}
	}
	if title, _, _, ok := d.Section(3); ok {
		t.Errorf("there is the section %q before the first heading", title)
	}
}
