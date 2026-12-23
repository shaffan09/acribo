package tests

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"looz.ws/typstify/typst/markup"
)

// elements are elements with their parts, or an empty string for source code.
var elements = map[string]string{
	"#table(columns: 2, [a], [*b*], [], [c\n])":                           "table 2x2 cell0,0:a cell0,1:*b* cell1,0: cell1,1:c",
	"#table(\n  columns: (1fr, auto),\n  // names\n  [a], $x$, \"s\",\n)": `table 2x2 cell0,0:a code0,1:$x$ code1,0:"s"`,
	"#table(columns: (auto,) * 3, table.header([a], [b], [c]), [d])":      "table 2x3 cell0,0:a cell0,1:b cell0,2:c cell1,0:d",
	"#table(columns: 2, table.cell(colspan: 2)[a], table.hline(), [b])":   "table 2x2 cell0,0+2:a cell1,0:b",
	"#table(columns: 2, table.cell(rowspan: 2, [a]), [b], [c], [d])":      "table 3x2 cell0,0:a cell0,1:b cell1,1:c cell2,0:d",
	"#table([- a], [b\n\nc], [#image(\"a.png\", width: 50%)])":            "table 3x1 code0,0:[- a] code1,0:[b\n\nc] object2,0:image(\"a.png\", width: 50%)",
	"#figure(table([a]), caption: [The _b_]) <tab:x>":                     "table 1x1 cell0,0:a caption:The _b_",
	"#figure(\n  caption: [b],\n  image(\"a b.png\"),\n)":                 `image caption:b object:image("a b.png")`,
	"#image(\"a.png\")":                            `image object:image("a.png")`,
	"#quote(block: true, attribution: [A])[b `c`]": "quote attribution:A quote:b `c`",
	"```go\nfunc a() {}\n\nb\n```":                 "code(go) code:func a() {}\n\nb",
	"````\n```\n\n````":                            "code() code:```\n",
	"#figure(```c\na\n```, caption: [])":           "code(c) code:a caption:",
	"#pagebreak()":                                 "divider(pagebreak) object:#pagebreak()",
	"#grid(columns: 2, image(\"a.png\"), [b])":     `table 1x2 object0,0:image("a.png") cell0,1:b`,
	"#table()":                                      "",
	"#table(columns: n, [a])":                       "",
	"#table(columns: 2, ..data)":                    "",
	"#table(columns: 2, table.cell(x: 1)[a])":       "",
	"#table(columns: 1, table.cell(colspan: 2)[a])": "",
	"#figure([a], caption: [b])":                    "",
	"#quote[a]":                                     "",
	"#image(path)":                                  "",
	"```a```":                                       "",
	"```\n```":                                      "",
	"#table([a) #b":                                 "",
}

func describeElement(doc *markup.Document, e *markup.Element) string {
	var out strings.Builder
	switch e.Kind {
	case markup.TableElement:
		fmt.Fprintf(&out, "table %dx%d", e.Table.Rows, e.Table.Columns)
	case markup.ImageElement:
		out.WriteString("image")
	case markup.QuoteElement:
		out.WriteString("quote")
	case markup.CodeElement:
		fmt.Fprintf(&out, "code(%s)", e.Name)
	case markup.DividerElement:
		fmt.Fprintf(&out, "divider(%s)", e.Name)
	}
	for _, p := range e.Parts {
		out.WriteString(" " + map[markup.PartKind]string{
			markup.CellPart: "cell", markup.CaptionPart: "caption", markup.QuotePart: "quote", markup.AttributionPart: "attribution", markup.CodePart: "code", markup.ObjectPart: "object",
		}[p.Kind])
		if p.RowSpan > 0 {
			fmt.Fprintf(&out, "%d,%d", p.Row, p.Col)
		}
		if p.ColSpan > 1 {
			fmt.Fprintf(&out, "+%d", p.ColSpan)
		}
		out.WriteString(":" + string(doc.Src[p.Start:p.End]))
	}
	return out.String()
}

func TestElements(t *testing.T) {
	for src, want := range elements {
		doc := markup.Parse([]rune("a\n\n" + src + "\n\nb"))
		got := ""
		if len(doc.Blocks) == 5 && doc.Blocks[2].Element != nil {
			e := doc.Blocks[2].Element
			got = describeElement(doc, e)
			for _, p := range e.Parts {
				if p.IsCode && p.Kind == markup.CellPart {
					got = strings.Replace(got, fmt.Sprintf("cell%d,%d:", p.Row, p.Col), fmt.Sprintf("code%d,%d:", p.Row, p.Col), 1)
				}
			}
			if string(doc.Src[e.Start:e.End]) != src {
				t.Errorf("%q: the element is %q", src, string(doc.Src[e.Start:e.End]))
			}
		}
		if got != want {
			t.Errorf("%q:\n got %q\nwant %q", src, got, want)
		}
		if kept := markup.ParseKeep(doc.Src, 3); kept.Blocks[2].Element != nil {
			t.Errorf("%q is not kept as source code", src)
		}
		checkLossless(t, src)
	}
}

// TestCellPositions compares the positions of cells with Typst.
func TestCellPositions(t *testing.T) {
	typst, err := exec.LookPath("typst")
	if err != nil {
		t.Skip("typst is not installed")
	}
	random := rand.New(rand.NewPCG(5, 6))
	var tables []string
	var want [][]int
	for range 300 {
		columns := 1 + random.IntN(4)
		cells := func(count int) string {
			var out strings.Builder
			for range count {
				if colspan := 1 + random.IntN(columns); random.IntN(4) == 0 {
					fmt.Fprintf(&out, "table.cell(colspan: %d, rowspan: %d)[a], ", colspan, 1+random.IntN(2))
				} else {
					out.WriteString("[a], ")
				}
			}
			return out.String()
		}
		src := fmt.Sprintf("table(columns: %d, ", columns)
		if random.IntN(2) == 0 {
			src += "table.header(" + strings.Repeat("[h], ", 1+random.IntN(columns*2)) + "), "
		}
		src += cells(1+random.IntN(8)) + ")"
		doc := markup.Parse([]rune("#" + src))
		e := doc.Blocks[0].Element
		if e == nil {
			continue // A cell does not fit.
		}
		var positions []int
		for _, p := range e.Parts {
			if p.RowSpan == 1 { // Typst does not always report the other ones.
				positions = append(positions, p.Row, p.Col)
			}
		}
		tables, want = append(tables, src), append(want, positions)
	}

	if len(tables) < 100 {
		t.Fatalf("only %d tables are valid", len(tables))
	}
	var program strings.Builder
	program.WriteString("#set page(height: auto)\n")
	for i, table := range tables {
		fmt.Fprintf(&program, "#[#show table.cell: it => [#metadata((%d, it.y, it.x))<cell>]\n#%s]\n", i, table)
	}
	cmd := exec.Command(typst, "query", "-", "<cell>", "--field", "value")
	cmd.Stdin = strings.NewReader(program.String())
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(stderr.String())
	}
	var cells [][3]int
	if err := json.Unmarshal(out, &cells); err != nil {
		t.Fatal(err)
	}
	got := make([]map[[2]int]bool, len(tables))
	for _, c := range cells {
		if got[c[0]] == nil {
			got[c[0]] = map[[2]int]bool{}
		}
		got[c[0]][[2]int{c[1], c[2]}] = true
	}
	for i := range tables {
		missing := false
		for pair := range slices.Chunk(want[i], 2) {
			missing = missing || !got[i][[2]int{pair[0], pair[1]}]
		}
		if missing {
			t.Errorf("%s:\n got %v\nwant %v", tables[i], want[i], got[i])
		}
	}
}
