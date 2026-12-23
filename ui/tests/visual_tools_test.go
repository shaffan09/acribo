package tests

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"looz.ws/typstify/keymap"
	"looz.ws/typstify/typst/richdoc"
	"looz.ws/typstify/ui/editors"
	"looz.ws/typstify/ui/visual"
)

// inWindow returns the position of a point of the document.
func (a *appUI) inWindow(p f32.Point) f32.Point {
	width, height := a.visual().SizeForTest()
	return p.Add(f32.Pt(float32(a.size.X)*a.scale-float32(width), (float32(a.size.Y)-26)*a.scale-float32(height)))
}

func (a *appUI) pointer(kind pointer.Kind, buttons pointer.Buttons, at f32.Point) {
	a.router.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Buttons: buttons, Position: a.inWindow(at), Time: time.Duration(a.now.UnixNano())})
	a.frame()
}

func TestVisualArrange(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("One|\n\nTwo\n\n#table(\n  columns: 2,\n  [a], [b],\n  [c], [d],\n)\n\nEnd\n")
	a.shortcut(keymap.MoveDown)
	a.checkCaret("Two\n\nOne|\n\n#table(\n  columns: 2,\n  [a], [b],\n  [c], [d],\n)\n\nEnd\n")
	a.shortcut(keymap.Duplicate)
	a.shortcut(keymap.MoveUp)
	a.shortcut(keymap.MoveUp)
	a.checkCaret("One|\n\nTwo\n\nOne\n\n#table(\n  columns: 2,\n  [a], [b],\n  [c], [d],\n)\n\nEnd\n")
	for range 4 {
		a.press("Z", key.ModShortcut)
	}

	a.clickAt(richdoc.Pos{Block: 2})
	a.shortcut(keymap.MoveDown)
	a.shortcut(keymap.MoveRight)
	a.checkCaret("One\n\nTwo\n\n#table(\n  columns: 2,\n  [d], [c],\n  [b], [|a],\n)\n\nEnd\n")

	a.dragTo(richdoc.Pos{Block: 2})
	a.visual().ToolbarForTest("merge")
	a.frame()
	a.frame()
	a.checkCaret("One\n\nTwo\n\n#table(\n  columns: 2,\n  table.cell(colspan: 2, rowspan: 2)[|d \\ c \\ b \\ a],\n)\n\nEnd\n")
	a.visual().ToolbarForTest("split")
	a.frame()
	a.frame()
	a.checkCaret("One\n\nTwo\n\n#table(\n  columns: 2,\n  [|d \\ c \\ b \\ a], [],\n  [], [],\n)\n\nEnd\n")
}

func TestVisualResize(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("One|\n\n#table(columns: 2, [a], [b])\n\nEnd\n")
	border := a.visual().BorderForTest(1)
	a.pointer(pointer.Move, 0, border)
	a.pointer(pointer.Press, pointer.ButtonPrimary, border)
	a.pointer(pointer.Move, pointer.ButtonPrimary, border.Add(f32.Pt(50, 3)))
	a.pointer(pointer.Move, pointer.ButtonPrimary, border.Add(f32.Pt(100, 3)))
	a.pointer(pointer.Release, 0, border.Add(f32.Pt(100, 3)))
	text := a.source().Text()
	if !strings.HasPrefix(text, "One\n\n#table(columns: (") || !strings.HasSuffix(text, "%, auto), [a], [b])\n\nEnd\n") {
		t.Fatalf("got %q", text)
	}
	if moved := a.visual().BorderForTest(1).X - border.X; moved < 90 || moved > 110 {
		t.Errorf("the border is moved by %v", moved)
	}

	// A double click fits the width to the content.
	border = a.visual().BorderForTest(1)
	for range 2 {
		a.pointer(pointer.Press, pointer.ButtonPrimary, border)
		a.pointer(pointer.Release, 0, border)
	}
	a.checkText("One\n\n#table(columns: 2, [a], [b])\n\nEnd\n")
}

func TestVisualSuggestions(t *testing.T) {
	a := newAppUI(t)
	dir := a.openVisual("= Intro\n\n|\n\n#figure(image(\"a.png\"), caption: [A cat])\n\n#bibliography(\"refs.bib\")\n")
	if err := os.WriteFile(filepath.Join(dir, "refs.bib"), []byte("@book{newton,\n  title = {The {Principia}},\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const rest = "\n\n#figure(image(\"a.png\"), caption: [A cat])\n\n#bibliography(\"refs.bib\")\n"
	a.typeKeys("/")
	if got := a.visual().SuggestionsForTest(); len(got) < 10 {
		t.Fatalf("got %q", got)
	}
	a.shot("suggest-elements")
	a.typeKeys("tab")
	if got := a.visual().SuggestionsForTest(); len(got) != 2 || got[0] != "Table" {
		t.Errorf("got %q", got)
	}
	a.press(key.NameEscape, 0)
	a.press(key.NameReturn, 0) // It is an ordinary key again.
	a.typeKeys("/head")
	a.press(key.NameDownArrow, 0)
	a.press(key.NameTab, 0)
	a.typeKeys("Two")
	if got := a.source().Text(); !strings.Contains(got, "/tab\n\n== Two\n\n#figure") {
		t.Errorf("got %q", got)
	}
	for range 40 {
		a.press("Z", key.ModShortcut)
	}
	a.checkText("= Intro\n\n" + rest)

	// A reference adds the missing label.
	a.source().SetSelection(9, 9)
	a.frame()
	a.typeKeys("see @ca")
	a.wait("the bibliography", func() bool { return len(a.visual().SuggestionsForTest()) == 1 })
	a.press(key.NameReturn, 0)
	a.checkCaret("= Intro\n\nsee @fig:a-cat|\n\n#figure(image(\"a.png\"), caption: [A cat]) <fig:a-cat>\n\n#bibliography(\"refs.bib\")\n")
	a.typeKeys(", ")
	a.typeKeys("@")
	a.wait("the bibliography", func() bool { return slices.Contains(a.visual().SuggestionsForTest(), "The Principia") })
	a.shot("suggest-references")
	// A complete name does not have to be selected.
	a.typeKeys("newton")
	a.typeKeys(" ")
	a.typeKeys("or a/b me@x")
	a.checkCaret("= Intro\n\nsee @fig:a-cat, @newton or a/b me\\@x|\n\n#figure(image(\"a.png\"), caption: [A cat]) <fig:a-cat>\n\n#bibliography(\"refs.bib\")\n")
	if got := a.visual().SuggestionsForTest(); got != nil {
		t.Errorf("got %q", got)
	}
}

func TestVisualFind(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("|One *two* one\n\n#table([one])\n\nEnd\n")
	a.shortcut(keymap.Find)
	a.frame()
	a.typeText("one")
	a.frame()
	if got := a.visual().FindForTest("1*"); got != 3 {
		t.Fatalf("got %d matches", got)
	}
	if start, end := a.source().Selection(); min(start, end) != 0 || max(start, end) != 3 {
		t.Errorf("%d to %d is selected", start, end)
	}
	a.shot("find")
	a.press(key.NameReturn, 0)
	a.visual().ToolbarForTest("replace")
	a.frame()
	a.frame()
	a.checkText("One *two* 1\\*\n\n#table([one])\n\nEnd\n")
	a.visual().ToolbarForTest("replaceAll")
	a.frame()
	a.frame()
	a.checkText("1\\* *two* 1\\*\n\n#table([1\\*])\n\nEnd\n")
	a.press(key.NameEscape, 0)
	a.frame()
	a.typeKeys("x")
	if got := a.source().Text(); !strings.Contains(got, "x") {
		t.Errorf("the document has no focus: %q", got)
	}
}

func TestVisualContextMenu(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("|One\n\n#table(columns: 2, [a], [b])\n\nEnd\n")
	at, _ := a.visual().PointForTest(richdoc.Pos{Block: 2})
	a.pointer(pointer.Move, 0, at)
	a.pointer(pointer.Press, pointer.ButtonSecondary, at)
	a.pointer(pointer.Release, 0, at)
	got := a.visual().ContextMenuForTest()
	if !slices.Contains(got, "Delete Column") || slices.Contains(got, "Merge Cells") {
		t.Errorf("got %q", got)
	}
	a.shot("context-menu")
	for range 3 { // Paste, and the third entry after it.
		a.press(key.NameDownArrow, 0)
	}
	a.press(key.NameReturn, 0)
	a.frame()
	a.frame()
	a.typeKeys("x")
	a.checkCaret("One\n\n#table(columns: 3, [a], [b], [x|])\n\nEnd\n")
}

// TestVisualFollowsReferences clicks references with the shortcut key.
func TestVisualFollowsReferences(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("|See @b and #link(<a>)[here].\n\n= A <a>\n\n#figure(image(\"b.png\"), caption: [B]) <b>\n")
	for index, want := range map[int]int{4: 2, 11: 1} {
		at, _ := a.visual().PointForTest(richdoc.Pos{Block: 0, Index: index})
		a.now = a.now.Add(time.Second)
		event := pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Modifiers: key.ModShortcut, Position: a.inWindow(at.Add(f32.Pt(6, 0))), Time: time.Duration(a.now.UnixNano())}
		a.router.Queue(event)
		a.frame()
		event.Kind, event.Buttons = pointer.Release, 0
		a.router.Queue(event)
		a.frame()
		caret, _ := a.source().Selection()
		if got := a.visual().DocForTest().PosAt(caret).Block; got != want {
			t.Errorf("the caret is in the block %d, want %d", got, want)
		}
	}
}

func TestParseCitations(t *testing.T) {
	bib := "@comment{x,}\n@string{a = \"b\"}\n@Article{one:1,\n  author = {A},\n  title = {{Big} Title},\n}\n\n@book{ two, year = 2000 }\n"
	if got, want := editors.ParseCitations(bib, true), []visual.Citation{{Key: "one:1", Title: "Big Title"}, {Key: "two"}}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	yml := "# comment\nharry:\n    type: Book\n    title: Harry Potter\n\"other\":\n    type: Web\n"
	if got, want := editors.ParseCitations(yml, false), []visual.Citation{{Key: "harry", Title: "Harry Potter"}, {Key: "other"}}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
