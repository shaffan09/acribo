package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"gioui.org/io/key"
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

	// Find is only available for the source code.
	a.shortcut(keymap.Find)
	a.frame()
	if _, visible := editors.VisualForTest(a.Home().CurrentView().(*editors.TypstEditor)); visible {
		t.Error("the search is not displayed")
	}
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
