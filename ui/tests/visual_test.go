package tests

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/oligo/gvcode"
	protocol "looz.ws/typstify/lsp/protocol"

	"looz.ws/typstify/editor"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/typst/richdoc"
	"looz.ws/typstify/ui/editors"
	"looz.ws/typstify/ui/visual"
)

func (a *appUI) visual() *visual.View {
	a.t.Helper()
	v, visible := editors.VisualForTest(a.Home().CurrentView().(*editors.TypstEditor))
	if !visible {
		a.t.Fatal("the visual editor is not displayed")
	}
	return v
}

// openVisual opens a file with the caret at the marker |.
func (a *appUI) openVisual(text string) string {
	a.t.Helper()
	caret := len([]rune(text[:strings.Index(text, "|")]))
	dir := a.openProject(map[string]string{"main.typ": strings.Replace(text, "|", "", 1)})
	a.openFile("main")
	a.frame()
	a.shortcut(keymap.ToggleVisual)
	a.source().SetSelection(caret, caret)
	a.frame()
	return dir
}

// checkCaret compares the text with the caret marked by |.
func (a *appUI) checkCaret(want string) {
	a.t.Helper()
	src := []rune(a.source().Text())
	caret, _ := a.source().Selection()
	if got := string(src[:caret]) + "|" + string(src[caret:]); got != want {
		a.t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// clickAt clicks a position of the document.
func (a *appUI) clickAt(p richdoc.Pos) {
	a.t.Helper()
	at, ok := a.visual().PointForTest(p)
	if !ok {
		a.t.Fatalf("%v is not visible", p)
	}
	width, height := a.visual().SizeForTest()
	const statusBar = 26 // The document is above it, at the right side of the window.
	a.click(float32(a.size.X-width)+at.X/a.scale, float32(a.size.Y-statusBar-height)+at.Y/a.scale)
}

// The mode belongs to the document, so the shortcut doesn't depend on the focus.
func TestToggleVisualWithoutFocus(t *testing.T) {
	a := newAppUI(t)
	a.openProject(map[string]string{"main.typ": "= Title\n"})
	a.OpenPath(filepath.Join(a.Service().CurrentProjectDir(), "main.typ")) // like a click in the explorer
	a.wait("the document", func() bool {
		_, ok := a.Home().CurrentView().(*editors.TypstEditor)
		return ok
	})
	for _, want := range []bool{true, false, true} {
		a.shortcut(keymap.ToggleVisual)
		a.frame()
		if _, visible := editors.VisualForTest(a.Home().CurrentView().(*editors.TypstEditor)); visible != want {
			t.Fatalf("visual editor is displayed: %v, want %v", visible, want)
		}
	}
	a.typeKeys("x") // Switching moves the focus to the text.
	if got := a.source().Text(); got != "x= Title\n" && got != "= xTitle\n" {
		t.Errorf("typed text is missing: %q", got)
	}
}

func TestVisualTyping(t *testing.T) {
	a := newAppUI(t)
	dir := a.openVisual("#set text(red)\n\n= Title|\n\nSome *bold* text.\n")
	a.typeKeys(" 2")
	a.checkCaret("#set text(red)\n\n= Title 2|\n\nSome *bold* text.\n")
	a.press(key.NameReturn, 0)
	a.typeKeys("A $ and ")
	a.shortcut(keymap.Bold)
	if !a.SidebarVisible() {
		t.Error("the shortcut has hidden the explorer")
	}
	a.typeKeys("b c")
	a.shortcut(keymap.Bold)
	a.typeKeys(" d")
	a.checkCaret("#set text(red)\n\n= Title 2\n\nA \\$ and *b c* d|\n\nSome *bold* text.\n")
	a.press(key.NameReturn, 0)
	a.typeKeys("- one")
	a.press(key.NameReturn, 0)
	a.typeKeys("two")
	a.press(key.NameTab, 0)
	a.checkCaret("#set text(red)\n\n= Title 2\n\nA \\$ and *b c* d\n\n- one\n  - two|\n\nSome *bold* text.\n")
	a.press(key.NameTab, key.ModShift)
	a.press(key.NameReturn, 0)
	a.press(key.NameReturn, 0)
	a.checkCaret("#set text(red)\n\n= Title 2\n\nA \\$ and *b c* d\n\n- one\n- two\n\n|\n\nSome *bold* text.\n")

	a.shortcut(keymap.Save)
	a.wait("the file", func() bool {
		content, _ := os.ReadFile(filepath.Join(dir, "main.typ"))
		return string(content) == a.source().Text()
	})

	for range 100 {
		a.press("Z", key.ModShortcut)
	}
	a.checkText("#set text(red)\n\n= Title\n\nSome *bold* text.\n")
	for range 100 {
		a.press("Z", key.ModShortcut|key.ModShift)
	}
	if got := a.source().Text(); !strings.Contains(got, "- two") {
		t.Errorf("got %q after redo", got)
	}
}

// TestVisualComposition replaces the marked text like an input method.
func TestVisualComposition(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("= One\n\nSome *bold* te|xt.\n")
	compose := func(steps ...string) {
		t.Helper()
		start := a.router.EditorState().Selection.Range.Start
		length := 0
		for _, step := range steps {
			end := start + utf8.RuneCountInString(step)
			a.router.Queue(key.EditEvent{Range: key.Range{Start: start, End: start + length}, Text: step})
			a.router.Queue(key.CompositionEvent{Start: start, End: end})
			a.router.Queue(key.SelectionEvent{Start: end, End: end})
			a.frame()
			length = end - start
		}
		a.router.Queue(key.CompositionEvent{Start: -1, End: -1})
		a.frame()
	}
	compose("n", "に", "にh", "にほ", "にほn", "日本")
	a.checkCaret("= One\n\nSome *bold* te日本|xt.\n")
	compose("´", "é")
	a.checkCaret("= One\n\nSome *bold* te日本é|xt.\n")

	// The text is escaped, so its source is longer than the marked text.
	compose("#", "#a", "#")
	a.typeKeys("b")
	a.checkCaret("= One\n\nSome *bold* te日本é\\#b|xt.\n")

	// An abandoned composition leaves nothing.
	compose("n", "ni", "")
	a.checkCaret("= One\n\nSome *bold* te日本é\\#b|xt.\n")
}

func TestVisualSelection(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("|one two\n\n*three* four\n\n$ x $\n\nfive\n")
	a.press(key.NameRightArrow, key.ModShortcutAlt|key.ModShift)
	a.shortcut(keymap.Bold)
	a.checkText("*one* two\n\n*three* four\n\n$ x $\n\nfive\n")
	a.shortcut(keymap.Bold)
	a.checkText("one two\n\n*three* four\n\n$ x $\n\nfive\n")

	a.source().SetSelection(4, 4)
	a.frame()
	a.press(key.NameDownArrow, key.ModShift)
	a.press(key.NameDeleteBackward, 0)
	if got := a.source().Text(); !strings.HasPrefix(got, "one ") || strings.Contains(got, "two") {
		t.Errorf("got %q", got)
	}
	a.press("Z", key.ModShortcut)

	// The formula is one character.
	a.source().SetSelection(21, 21)
	a.frame()
	a.press(key.NameRightArrow, 0)
	a.press(key.NameRightArrow, key.ModShift)
	a.press(key.NameDeleteBackward, 0)
	a.checkText("one two\n\n*three* four\n\n\n\nfive\n")

	a.press("A", key.ModShortcut)
	a.typeKeys("x")
	a.checkCaret("x|\n")
}

// waitForModal waits until a dialog is open or closed, including its animation.
func (a *appUI) waitForModal(open bool) {
	a.t.Helper()
	a.wait("the dialog", func() bool {
		count := 0
		for range a.Home().ModalViews() {
			count++
		}
		return count > 0 == open
	})
	for range 20 {
		a.frame()
	}
}

func TestVisualToolbar(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("one| two\n")
	click := func(name string) {
		t.Helper()
		a.visual().ToolbarForTest(name)
		a.frame()
		a.frame()
	}
	a.source().SetSelection(0, 3)
	a.frame()
	click("bold")
	a.checkText("*one* two\n")
	click("undo")
	a.checkText("one two\n")
	click("numbered")
	a.checkText("+ one two\n")
	click("bullet")
	a.checkText("- one two\n")
	a.press("Z", key.ModShortcut)
	a.press("Z", key.ModShortcut)

	a.source().SetSelection(0, 3)
	a.frame()
	click("link")
	a.waitForModal(true)
	a.typeKeys("https://typst.app")
	a.shot("link-dialog")
	a.press(key.NameReturn, 0)
	a.wait("the link", func() bool { return strings.Contains(a.source().Text(), "link") })
	a.checkText("#link(\"https://typst.app\")[one] two\n")
	a.waitForModal(false)
	click("link")
	a.waitForModal(true)
	a.press("A", key.ModShortcut)
	a.press(key.NameDeleteBackward, 0)
	a.press(key.NameReturn, 0)
	a.wait("the link to be removed", func() bool { return !strings.Contains(a.source().Text(), "link") })
	a.checkText("one two\n")

	// The document has the focus again, so the shortcut is not the one of the sidebar.
	a.waitForModal(false)
	a.shortcut(keymap.Bold)
	a.checkText("*one* two\n")
	a.shortcut(keymap.ToggleVisual)
	a.shortcut(keymap.ToggleSidebar)
	if a.SidebarVisible() {
		t.Error("the shortcut does not hide the explorer in the source mode")
	}
}

func TestVisualFormula(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("Text $a$ and |\n\n$ b $\n")
	a.openFormula()
	a.typeKeys("x^2")
	a.press(key.NameReturn, key.ModShortcut)
	a.wait("the dialog to close", func() bool { _, ok := a.formulaDialog(); return !ok })
	a.checkCaret("Text $a$ and $x^2$|\n\n$ b $\n")
	a.typeKeys(".")
	a.checkCaret("Text $a$ and $x^2$.|\n\n$ b $\n")

	// Clicking a formula edits it.
	a.clickAt(richdoc.Pos{Block: 1, Index: 1})
	d, ok := a.formulaDialog()
	if !ok || d.Source() != "b" || !d.IsDisplay() {
		t.Fatalf("the dialog is open: %v", ok)
	}
	for range 20 {
		a.frame()
	}
	a.press(key.NameEnd, 0)
	a.typeKeys("/2")
	a.press(key.NameReturn, key.ModShortcut)
	a.checkText("Text $a$ and $x^2$.\n\n$ b/2 $\n")
}

func TestVisualChangesFromOutside(t *testing.T) {
	a := newAppUI(t)
	dir := a.openVisual("one|\n")
	if err := os.WriteFile(filepath.Join(dir, "main.typ"), []byte("= changed\n\none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.wait("the changed file", func() bool { return len(a.visual().DocForTest().Blocks) == 2 })
	a.typeKeys("X")
	if got := a.source().Text(); !strings.Contains(got, "X") || !strings.HasSuffix(got, "one\n") {
		t.Errorf("got %q", got)
	}

	// Nothing can be edited in the read-only mode.
	text := a.source().Text()
	editor.EditorForTest{TextEditor: a.source()}.State().WithOptions(gvcode.ReadOnlyMode(true))
	a.typeKeys("Y")
	a.press(key.NameDeleteBackward, 0)
	a.press(key.NameReturn, 0)
	a.shortcut(keymap.Bold)
	a.checkText(text)
}

func TestVisualModeIsRemembered(t *testing.T) {
	a := newAppUI(t)
	a.openProject(map[string]string{"a.typ": "a\n", "b.typ": "b\n"})
	a.openFile("a.typ")
	a.frame()
	a.shortcut(keymap.ToggleVisual)
	a.openFile("b.typ")
	a.visual()
	if mode := a.srv.Settings().Layout().EditorMode; mode != settings.VisualMode {
		t.Errorf("saved the mode %q", mode)
	}
	a.typeKeys("x")
	a.checkText("xb\n")

	// Find works in both modes.
	a.shortcut(keymap.Find)
	a.frame()
	a.visual()
	a.press(key.NameEscape, 0)
	a.Home().Run(keymap.ToggleSidebar)
	a.frame()
}

const visualSample = `#set page(paper: "a4")
#set text(size: 11pt)

= Introduction <intro>
In this *thesis* we are going to _measure_ light, see @newton. The energy of a photon is $E = h nu$, which is ` + "`6.6e-34`" + ` times its frequency, and this #link("https://typst.app")[link] explains it.

== Motivation
- Light is everywhere
- It has $lambda = c/nu$
  - in the vacuum
+ First
+ Second

$ integral_0^oo e^(-x^2) dif x = sqrt(pi)/2 $

$ op("foo", limits: #true)_x mat(1, 2; 3, 4) $

#figure(
  image("prism.png"),
  caption: [A prism],
)

=== Results
Text with *bold _and italic_* parts, 中文字符 and an emoji 🎉.

|
`

func TestVisualAppearance(t *testing.T) {
	a := newAppUI(t)
	a.openVisual(visualSample)
	for _, theme := range []string{"Default Light", "Default Dark"} {
		a.setTheme(theme)
		for range 100 { // The image of the formula is rendered in the background.
			a.frame()
		}
		a.source().SetSelection(60, 60)
		a.frame()
		a.shot("visual-" + theme + "-top")
		a.source().SetSelection(len([]rune(visualSample))-2, len([]rune(visualSample))-2)
		a.frame()
		a.shot("visual-" + theme + "-end")
	}
}

// The preview and the outline follow the caret, and jump to a position in the visual editor.
func TestVisualFollowsPositions(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("|= One\n\nText\n\n= Two\n\n" + strings.Repeat("More text\n\n", 200) + "= Last\n")
	te := a.Home().CurrentView().(*editors.TypstEditor)
	a.press(key.NameDownArrow, 0)
	a.press(key.NameDownArrow, 0)
	for range 20 {
		a.frame()
	}
	if got := te.CaretLine(); got != 4 {
		t.Errorf("the caret is in the line %d", got)
	}
	te.OnOutlineSymbolSelected(protocol.DocumentSymbol{SelectionRange: protocol.Range{Start: protocol.Position{Line: 406, Character: 2}}})
	for range 20 {
		a.frame()
	}
	if _, visible := a.visual().PointForTest(richdoc.Pos{Block: 203}); !visible {
		t.Error("the heading is not visible")
	}
	a.typeKeys("x")
	if got := a.source().Text(); !strings.HasSuffix(got, "= xLast\n") {
		t.Errorf("got %q", got[len(got)-20:])
	}
}

// writeImage writes an image with two colors next to the document.
func writeImage(t *testing.T, path string, width, height int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Set(x, y, color.RGBA{uint8(x * 255 / width), uint8(y * 255 / height), 160, 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}

func TestVisualTable(t *testing.T) {
	a := newAppUI(t)
	a.openVisual("Text|\n\nEnd\n")
	a.visual().InsertForTest(richdoc.TableSource(2, 2, true))
	a.frame()
	a.typeKeys("Name")
	a.press(key.NameTab, 0)
	a.shortcut(keymap.Bold)
	a.typeKeys("Size")
	a.press(key.NameTab, 0)
	a.typeKeys("a*")
	a.press(key.NameDownArrow, 0)
	a.checkCaret("Text\n\n#table(\n  columns: 2,\n  table.header([Name], [*Size*]),\n  [a\\*], [],\n)\n\nEnd|\n")
	a.press(key.NameUpArrow, 0)
	a.press(key.NameTab, 0)
	a.typeKeys("1")
	a.press(key.NameTab, 0)
	a.checkCaret("Text\n\n#table(\n  columns: 2,\n  table.header([Name], [*Size*]),\n  [a\\*], [1],\n  [|], [],\n)\n\nEnd\n")
	a.openFormula()
	a.typeKeys("x")
	a.press(key.NameReturn, key.ModShortcut)
	a.wait("the dialog to close", func() bool { _, ok := a.formulaDialog(); return !ok })
	a.press(key.NameUpArrow, 0)
	a.press(key.NameTab, key.ModShift)
	a.checkText("Text\n\n#table(\n  columns: 2,\n  table.header([Name], [*Size*]),\n  [a\\*], [1],\n  [$x$], [],\n)\n\nEnd\n")

	// The cells of a column are selected with the mouse, and changed together.
	a.clickAt(richdoc.Pos{Block: 4})
	if caret, _ := a.source().Selection(); a.visual().DocForTest().PosAt(caret).Block != 4 {
		t.Errorf("the caret is at %d", caret)
	}
	a.dragTo(richdoc.Pos{Block: 6})
	a.press(key.NameDeleteBackward, 0)
	a.checkText("Text\n\n#table(\n  columns: 2,\n  table.header([Name], [*Size*]),\n  [a\\*], [],\n  [$x$], [],\n)\n\nEnd\n")
	a.press("Z", key.ModShortcut)

	// The whole table is one step in the history.
	for range 50 {
		a.press("Z", key.ModShortcut)
	}
	a.checkText("Text\n\nEnd\n")
}

// dragTo moves the pointer from the last clicked position to another one.
func (a *appUI) dragTo(p richdoc.Pos) {
	a.t.Helper()
	caret, _ := a.source().Selection()
	from, _ := a.visual().PointForTest(a.visual().DocForTest().PosAt(caret))
	to, ok := a.visual().PointForTest(p)
	if !ok {
		a.t.Fatalf("%v is not visible", p)
	}
	width, height := a.visual().SizeForTest()
	at := func(f f32.Point) f32.Point {
		return f.Add(f32.Pt(float32(a.size.X)*a.scale-float32(width), (float32(a.size.Y)-26)*a.scale-float32(height)))
	}
	a.now = a.now.Add(time.Second) // It is no double click.
	event := pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at(from), Time: time.Duration(a.now.UnixNano())}
	a.router.Queue(event)
	a.frame()
	event.Kind, event.Position = pointer.Move, at(to)
	a.router.Queue(event)
	a.frame()
	event.Kind = pointer.Release
	a.router.Queue(event)
	a.frame()
}

func TestVisualElements(t *testing.T) {
	a := newAppUI(t)
	dir := a.openVisual("#figure(image(\"a.png\"), caption: [A|])\n\nEnd\n")
	writeImage(t, filepath.Join(dir, "a.png"), 300, 100)
	a.wait("the image", func() bool { return a.visual().ImageSizeForTest(0) != image.Point{} })
	// 300 pixels are 300 points, and the text of 11 points is displayed with 15 pixels.
	if size := a.visual().ImageSizeForTest(0); size != image.Pt(409, 136) {
		t.Errorf("the image is displayed with the size %v", size)
	}
	a.typeKeys(" b")
	a.press(key.NameReturn, 0)
	a.typeKeys("```py")
	a.press(key.NameReturn, 0)
	a.typeKeys("x = \"#a\"")
	a.press(key.NameReturn, 0)
	a.typeKeys("y")
	a.checkCaret("#figure(image(\"a.png\"), caption: [A b])\n\n```py\nx = \"#a\"\ny|\n```\n\nEnd\n")

	// The source code of an image is edited in place, until the caret leaves it.
	a.source().SetSelection(9, 9)
	a.frame()
	a.visual().ToolbarForTest("source")
	a.frame()
	a.frame()
	if kept := a.visual().DocForTest().KeptSource(); kept != 0 {
		t.Fatalf("the source code is not displayed: %d", kept)
	}
	a.press(key.NameRightArrow, key.ModShortcutAlt)
	a.press(key.NameDownArrow, 0)
	if kept := a.visual().DocForTest().KeptSource(); kept >= 0 {
		t.Error("the source code is still displayed")
	}

	// There is always a way to write after an element at the end.
	a.source().SetSelection(len([]rune(a.source().Text())), len([]rune(a.source().Text())))
	a.frame()
	a.visual().InsertForTest("#table([a])")
	a.frame()
	a.press(key.NameDownArrow, 0)
	a.typeKeys("z")
	if got := a.source().Text(); !strings.HasSuffix(got, "End\n\n#table([a])\n\nz\n") && !strings.HasSuffix(got, "End\n\n#table([a])\nz") {
		t.Errorf("got %q", got)
	}
}

func TestImportImage(t *testing.T) {
	project, other := t.TempDir(), t.TempDir()
	dir := filepath.Join(project, "chapters")
	if err := os.MkdirAll(filepath.Join(project, "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	inside, outside := filepath.Join(project, "images", "a.png"), filepath.Join(other, "b.png")
	writeImage(t, inside, 2, 2)
	writeImage(t, outside, 2, 2)
	for i, want := range []string{"../images/a.png", "b.png", "b-2.png"} {
		file := outside
		if i == 0 {
			file = inside
		}
		if got, err := editors.ImportImage(project, dir, file); err != nil || got != want {
			t.Errorf("got %q, %v, want %q", got, err, want)
		}
	}
	if _, err := editors.ImportImage(project, dir, filepath.Join(other, "c.txt")); err == nil {
		t.Error("a text is inserted as an image")
	}
}

const elementSample = `= Elements

#figure(
  table(
    columns: 4,
    align: (left, center, right, auto),
    table.header([*Planet*], [Symbol], [Radius], [Notes]),
    [Mercury], [$alpha^2/2$], [2440 km], [The smallest one, and it has a long description which needs several lines in this column of the table],
    [Venus], table.cell(colspan: 2)[two columns], [#text(red)[chip]],
    [Earth], [], [6371], $x + 1$,
  ),
  caption: [Some _planets_],
) <tab:planets>

#table(columns: (1fr, 2fr), [a], [b], [c], [|d])

#figure(image("a.png", width: 50%), caption: [A gradient])

#quote(block: true, attribution: [Someone])[To be, or not to be, that is #highlight[the question].]

` + "```rust\nfn main() {\n    println!(\"Hello\");\n}\n```" + `

#pagebreak()

H#sub[2]O and m#super[2], #underline[underlined] #strike[deleted]#footnote[A note.]

#image("missing.png")
`

func TestVisualElementAppearance(t *testing.T) {
	a := newAppUI(t)
	dir := a.openVisual(elementSample)
	writeImage(t, filepath.Join(dir, "a.png"), 600, 200)
	for _, theme := range []string{"Default Light", "Default Dark"} {
		a.setTheme(theme)
		for range 100 {
			a.frame()
		}
		a.source().SetSelection(60, 60)
		a.frame()
		a.shot("elements-" + theme + "-top")
		a.source().SetSelection(len([]rune(elementSample))-2, len([]rune(elementSample))-2)
		a.frame()
		a.shot("elements-" + theme + "-end")
	}
	at := strings.Index(elementSample, "[Earth")
	a.source().SetSelection(at+1, strings.Index(elementSample, "[chip")-10)
	a.frame()
	a.visual().ToolbarForTest("table")
	a.frame()
	a.shot("elements-picker")
}
