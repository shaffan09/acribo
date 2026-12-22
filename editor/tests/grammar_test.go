package tests

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font/gofont"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/x/component"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gvcode"
	"looz.ws/typstify/editor"
	"looz.ws/typstify/lsp"
	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/typst"
)

// fakeGrammar reports every "bad" as an issue.
type fakeGrammar struct {
	mu     sync.Mutex
	open   int
	result *lsp.GrammarResult
	ran    []lsp.GrammarActionKind
	status lsp.GrammarStatus

	// paused holds back the results, like a slow checker does.
	paused  bool
	version uint64
	text    string
}

func (f *fakeGrammar) set(version uint64, txt string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version, f.text = version, txt
	if !f.paused {
		f.check()
	}
}

func (f *fakeGrammar) pause(paused bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paused = paused
	if !paused {
		f.check()
	}
}

func (f *fakeGrammar) check() {
	f.result = &lsp.GrammarResult{Version: f.version}
	runes := []rune(f.text)
	line := 0
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\n' {
			line++
		}
		for _, word := range []string{"bad bad", "bad"} {
			if strings.HasPrefix(string(runes[i:]), word) {
				message := "Bad word."
				if word != "bad" {
					message = "Repeated."
				}
				end := i + len(word)
				f.result.Issues = append(f.result.Issues, lsp.GrammarIssue{Start: i, End: end, Line: line, Message: message, Text: word})
				i = end - 1
				break
			}
		}
	}
}

func (f *fakeGrammar) Open(_ string, version uint64, txt string) {
	f.open++
	f.set(version, txt)
}
func (f *fakeGrammar) Update(_ string, version uint64, txt string) { f.set(version, txt) }
func (f *fakeGrammar) Close(string)                                { f.open-- }
func (f *fakeGrammar) Result(string) *lsp.GrammarResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.result
}
func (f *fakeGrammar) Details(_ context.Context, _ string, version uint64, issue lsp.GrammarIssue, offset int) ([]lsp.GrammarIssue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.result == nil || f.version != f.result.Version || version != f.version {
		return nil, lsp.ErrGrammarStale
	}
	word := lsp.GrammarIssue{Start: issue.Start, End: issue.Start + 3, Message: "Bad word.", Text: "bad", Actions: []lsp.GrammarAction{
		{Kind: lsp.GrammarReplace, NewText: "good"},
		{Kind: lsp.GrammarReplace, NewText: "[fine]"},
		{Kind: lsp.GrammarIgnore},
	}}
	if issue.Text == "bad" {
		return []lsp.GrammarIssue{word}, nil
	}
	if offset > issue.Start+3 {
		word.Start, word.End = word.Start+4, word.End+4
	}
	issue.Actions = []lsp.GrammarAction{{Kind: lsp.GrammarReplace, NewText: "bad"}}
	return []lsp.GrammarIssue{issue, word}, nil
}
func (f *fakeGrammar) Run(_ string, action lsp.GrammarAction) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ran = append(f.ran, action.Kind)
}
func (f *fakeGrammar) Status() (lsp.GrammarStatus, error) { return f.status, nil }

// editorUI runs an editor without a window.
type editorUI struct {
	t       *testing.T
	ed      editor.EditorForTest
	grammar *fakeGrammar
	th      *theme.Theme
	conf    *settings.EditorSettings
	router  input.Router
	now     time.Time
	ops     op.Ops
}

func newEditorUI(t *testing.T, name, content string) *editorUI {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	conf := &settings.EditorSettings{TypeFace: "Go Mono", TextSize: 14, Weight: 400, LineHeightScale: 1.6, UseSoftTab: "true", TabSize: 4, AutoSaveInterval: 60}
	textEditor, err := editor.NewTextEditor(file, false, conf)
	if err != nil {
		t.Fatal(err)
	}
	ed := editor.EditorForTest{TextEditor: textEditor}

	typst.SetupCmdBuilder("") // the status bar shows its version
	th := theme.NewTheme("", nil, false)
	th.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))
	th.Register("codeColorScheme", "github")

	ui := &editorUI{t: t, ed: ed, grammar: &fakeGrammar{status: lsp.GrammarReady}, th: th, conf: conf, now: time.Now()}
	ed.SetupGrammar(ui.grammar, func() {})
	ui.frame()
	ui.router.Source().Execute(key.FocusCmd{Tag: ed.State()})
	ui.frame()
	return ui
}

func (ui *editorUI) context() layout.Context {
	return layout.Context{
		Ops:         &ui.ops,
		Now:         ui.now,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(800, 400)),
		Source:      ui.router.Source(),
	}
}

func (ui *editorUI) frame() {
	for range 2 {
		ui.now = ui.now.Add(20 * time.Millisecond)
		ui.ops.Reset()
		ui.ed.Layout(ui.context(), ui.th, ui.conf)
		ui.router.Frame(&ui.ops)
	}
}

func (ui *editorUI) press(name key.Name, mods key.Modifiers) {
	ui.router.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press})
	ui.frame()
	ui.router.Queue(key.Event{Name: name, Modifiers: mods, State: key.Release})
	ui.frame()
}

func (ui *editorUI) click(pos f32.Point, button pointer.Buttons) {
	for _, evt := range []pointer.Event{
		{Kind: pointer.Move, Source: pointer.Mouse, Position: pos},
		{Kind: pointer.Press, Source: pointer.Mouse, Buttons: button, Position: pos},
		{Kind: pointer.Release, Source: pointer.Mouse, Position: pos},
	} {
		ui.router.Queue(evt)
		ui.frame()
	}
}

func (ui *editorUI) wait(what string, cond func() bool) {
	ui.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for ui.frame(); !cond(); ui.frame() {
		if time.Now().After(deadline) {
			ui.t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (ui *editorUI) waitMenu(open bool) {
	ui.t.Helper()
	ui.wait("the menu", func() bool { return ui.ed.GrammarMenuActive() == open })
}

// posOf returns the position of the rune in the window.
func (ui *editorUI) posOf(offset int) f32.Point {
	pos := ui.ed.State().TextView().RuneCoords(offset)
	return pos.Add(f32.Pt(float32(ui.ed.State().GutterWidth())+2, float32(ui.ed.SearchBarHeight())-4))
}

func (ui *editorUI) hover(pos gvcode.Position) (string, f32.Point) {
	return ui.ed.GrammarHoverAt(pos)(pos)
}

func (ui *editorUI) checkText(want string) {
	ui.t.Helper()
	if got := ui.ed.State().Text(); got != want {
		ui.t.Fatalf("got text %q, want %q", got, want)
	}
}

func TestGrammarQuickFixByKeyboard(t *testing.T) {
	ui := newEditorUI(t, "a.typ", "a bad word\nbad")
	if len(ui.ed.GrammarIssues()) != 2 {
		t.Fatal("expected two issues to be shown")
	}

	ui.ed.State().SetCaret(3, 3)
	ui.press(";", key.ModShortcut)
	ui.waitMenu(true)
	ui.press(key.NameDownArrow, 0)
	ui.press(key.NameReturn, 0)
	ui.waitMenu(false)
	ui.checkText("a good word\nbad")

	// The heading is skipped when moving up from the first option as well.
	ui.press("Z", key.ModShortcut)
	ui.ed.State().SetCaret(3, 3)
	ui.press(";", key.ModShortcut)
	ui.waitMenu(true)
	for _, name := range []key.Name{key.NameDownArrow, key.NameUpArrow, key.NameUpArrow, key.NameReturn} {
		ui.press(name, 0)
	}
	ui.waitMenu(false)
	ui.checkText("a [fine] word\nbad")

	// The editor is focused again, and the fix can be reverted.
	ui.press("Z", key.ModShortcut)
	ui.checkText("a bad word\nbad")

	// Escape closes the menu, without changes.
	ui.ed.State().SetCaret(3, 3)
	ui.press(";", key.ModShortcut)
	ui.waitMenu(true)
	ui.press(key.NameEscape, 0)
	ui.waitMenu(false)
	ui.checkText("a bad word\nbad")
	if !ui.router.Source().Focused(ui.ed.State()) {
		t.Fatal("expected the editor to be focused")
	}

	// There is nothing to fix here, the only option does nothing.
	ui.ed.State().SetCaret(8, 8)
	ui.press(";", key.ModShortcut)
	ui.waitMenu(true)
	ui.press(key.NameDownArrow, 0)
	ui.press(key.NameReturn, 0)
	ui.waitMenu(false)
	ui.checkText("a bad word\nbad")
}

func TestGrammarQuickFixByRightClick(t *testing.T) {
	ui := newEditorUI(t, "a.md", "a bad word\nbad")
	ui.ed.SearchBar().Show(ui.context()) // moves the editor down
	ui.frame()
	ui.ed.State().SetCaret(2, 0)

	for _, offset := range []int{3, 12} {
		pos := ui.posOf(offset)
		ui.click(pos, pointer.ButtonSecondary)
		if got := ui.ed.ContextClickOffset(); got != offset {
			t.Fatalf("right click at offset %d, want %d", got, offset)
		}
		ui.click(f32.Pt(790, 390), pointer.ButtonPrimary) // dismiss the context menu
	}
	if start, end := ui.ed.State().Selection(); start != 2 || end != 0 {
		t.Fatalf("the selection is changed to %d, %d", start, end)
	}

	options := editor.EditorMenuOptions(ui.context(), ui.ed.TextEditor)[0]
	options[len(options)-1].OnClicked()
	ui.waitMenu(true)
	ui.press(key.NameDownArrow, 0)
	ui.press(key.NameReturn, 0)
	ui.waitMenu(false)
	ui.checkText("a bad word\ngood")
}

func TestGrammarHover(t *testing.T) {
	ui := newEditorUI(t, "a.txt", "a bad word")

	hover := func() string {
		content, _ := ui.hover(gvcode.Position{Line: 0, Column: 3, Runes: 3})
		return content
	}
	want := "Bad word.\n\nReplace with:\n\n- [“good”](command:harper?0)\n- [“\\[fine\\]”](command:harper?1)\n\n[Ignore](command:harper?2)"
	if got := hover(); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if got, _ := ui.hover(gvcode.Position{Column: 8, Runes: 8}); got != "" {
		t.Fatalf("got %q, want nothing", got)
	}

	// Hover for real, and click the link in the tip.
	ui.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: ui.posOf(3)})
	ui.wait("the tip", func() bool { return ui.ed.HoverTips().Visible() && len(ui.ed.HoverTips().SpanStyles()) > 1 })
	ui.now = ui.now.Add(time.Second)
	ui.frame()
	tip := ui.ed.HoverTips()
	var content strings.Builder
	for _, span := range tip.SpanStyles() {
		content.WriteString(span.Content)
	}
	if !strings.Contains(content.String(), "\n\nReplace with:\n • “good”\n • “[fine]”\n") {
		t.Fatalf("unexpected content of the tip: %q", content.String())
	}
	for _, span := range tip.SpanStyles() {
		if span.Interactive && strings.Contains(span.Content, "\n") {
			t.Fatalf("unexpected line break in the link %q", span.Content)
		}
	}
	origin := f32.Pt(float32(tip.Pos().X+ui.ed.State().GutterWidth()), float32(tip.Pos().Y))
	for y := float32(16); y < float32(tip.Bounds().Dy()) && ui.ed.State().Text() == "a bad word"; y += 8 {
		ui.click(origin.Add(f32.Pt(30, y)), pointer.ButtonPrimary)
	}
	ui.checkText("a good word")

	// An outdated action must not change the text.
	ui.ed.OnGrammarLink(ui.context(), "command:harper?0")
	ui.checkText("a good word")
}

// squiggles returns the ranges of the displayed issues.
func (ui *editorUI) squiggles() string {
	var sb strings.Builder
	for _, issue := range ui.ed.GrammarIssues() {
		fmt.Fprintf(&sb, "%d-%d ", issue[0], issue[1])
	}
	return strings.TrimSpace(sb.String())
}

func (ui *editorUI) checkSquiggles(want string) {
	ui.t.Helper()
	if got := ui.squiggles(); got != want {
		ui.t.Fatalf("got issues %q, want %q", got, want)
	}
}

// rest moves the mouse to the rune, and leaves it there.
func (ui *editorUI) rest(offset int) {
	ui.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: ui.posOf(offset)})
	ui.frame()
}

func (ui *editorUI) waitTip() {
	ui.t.Helper()
	ui.wait("the tip", func() bool { return ui.ed.HoverTips().Shows(editor.GrammarLinkPrefixForTest) })
}

// clickTip clicks the first link of the displayed tip.
func (ui *editorUI) clickTip() {
	ui.t.Helper()
	tip, before := ui.ed.HoverTips(), ui.ed.State().Text()
	ui.frame()
	origin := f32.Pt(float32(tip.Pos().X+ui.ed.State().GutterWidth()), float32(tip.Pos().Y))
	for y := float32(16); y < 200 && ui.ed.State().Text() == before; y += 8 {
		ui.click(origin.Add(f32.Pt(30, y)), pointer.ButtonPrimary)
	}
}

func TestGrammarFixSeveral(t *testing.T) {
	ui := newEditorUI(t, "a.typ", "a bad word and bad text, bad end")
	ui.checkSquiggles("2-5 15-18 25-28")

	// The checker does not answer anymore, so all of this must work without it.
	ui.rest(3)
	ui.waitTip()
	ui.grammar.pause(true)
	ui.clickTip()
	ui.checkText("a good word and bad text, bad end")
	ui.checkSquiggles("16-19 26-29") // the resolved one disappears at once
	if ui.ed.HoverTips().Visible() {
		t.Fatal("the tip must be closed")
	}

	// The mouse rests on the next issue while the text is being checked. The tip has to
	// appear as soon as possible, without moving the mouse again.
	ui.rest(17)
	for range 30 {
		ui.frame()
		time.Sleep(5 * time.Millisecond)
	}
	if ui.ed.HoverTips().Visible() {
		t.Fatal("unexpected tip")
	}
	ui.grammar.pause(false)
	ui.waitTip()
	ui.clickTip()
	ui.checkText("a good word and good text, bad end")
	ui.checkSquiggles("27-30")

	// Issues can be fixed while typing somewhere else.
	ui.rest(28)
	ui.waitTip()
	fix := ui.ed.GrammarHoverFix()
	ui.ed.State().SetCaret(0, 0)
	ui.ed.State().Insert("So ")
	ui.frame()
	ui.checkSquiggles("30-33")
	issue, action, _ := fix.Action(0)
	if !ui.ed.ApplyGrammarAction(fix, issue, action) {
		t.Fatal("expected the action to be applied")
	}
	ui.checkText("So a good word and good text, good end")
	ui.checkSquiggles("")
	if ui.ed.ApplyGrammarAction(fix, issue, action) {
		t.Fatal("the action must not be applied twice")
	}
}

func TestGrammarQuickFixWhileChecking(t *testing.T) {
	ui := newEditorUI(t, "a.typ", "a word")
	ui.grammar.pause(true)
	ui.ed.State().SetCaret(6, 6)
	ui.ed.State().Insert(" bad")
	ui.frame()
	ui.press(";", key.ModShortcut)
	if ui.ed.GrammarMenuActive() {
		t.Fatal("unexpected menu")
	}
	ui.grammar.pause(false)
	ui.waitMenu(true)
	ui.press(key.NameDownArrow, 0)
	ui.press(key.NameReturn, 0)
	ui.waitMenu(false)
	ui.checkText("a word good")
}

func TestGrammarOverlappingIssues(t *testing.T) {
	ui := newEditorUI(t, "a.typ", "a bad bad word")
	ui.checkSquiggles("2-9")
	content, _ := ui.hover(gvcode.Position{Column: 7, Runes: 7})
	want := "Repeated.\n\n[Remove duplicate word](command:harper?0)\n\n\uE000Bad word.\n\nReplace with:\n\n- [“good”](command:harper?1)\n- [“\\[fine\\]”](command:harper?2)\n\n[Ignore](command:harper?3)"
	if content != want {
		t.Fatalf("got  %q\nwant %q", content, want)
	}

	ui.rest(7)
	ui.waitTip()
	var tip strings.Builder
	for _, span := range ui.ed.HoverTips().SpanStyles() {
		tip.WriteString(span.Content)
	}
	want = "Repeated.\nRemove duplicate word\n\nBad word.\nReplace with:\n • “good”\n • “[fine]”\nIgnore"
	if got := tip.String(); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	// The word under the mouse is replaced.
	fix := ui.ed.GrammarHoverFix()
	issue, action, _ := fix.Action(1)
	ui.ed.ApplyGrammarAction(fix, issue, action)
	ui.checkText("a bad good word")
	ui.frame()
	ui.checkSquiggles("2-5")

	// The menu has the same actions. Move past the headings to the second issue.
	ui.ed.State().SetCaret(9, 9)
	ui.press("Z", key.ModShortcut)
	ui.checkText("a bad bad word")
	ui.wait("the text to be checked", func() bool { return ui.squiggles() == "2-9" })
	ui.ed.State().SetCaret(3, 3)
	ui.press(";", key.ModShortcut)
	ui.waitMenu(true)
	ui.press(key.NameDownArrow, 0)
	ui.press(key.NameDownArrow, 0)
	ui.press(key.NameReturn, 0)
	ui.waitMenu(false)
	ui.checkText("a good bad word")
}

func TestGrammarTipStaysUsable(t *testing.T) {
	ui := newEditorUI(t, "a.txt", "a bad word, then bad")
	tip := ui.ed.HoverTips()
	ui.rest(3)
	ui.waitTip()

	// Moving to another issue while the tip fades out shows the new tip.
	ui.rest(12)
	if tip.State() != component.Disappearing {
		t.Fatalf("got state %v, want the tip to fade out", tip.State())
	}
	first := tip.Pos()
	ui.rest(18)
	ui.wait("the other tip", func() bool { return tip.Pos() != first && tip.Shows(editor.GrammarLinkPrefixForTest) })
	ui.now = ui.now.Add(time.Second)
	ui.frame()
	if !tip.Shows(editor.GrammarLinkPrefixForTest) {
		t.Fatal("the new tip has disappeared")
	}

	// The tip stays if the mouse enters it while it fades out.
	ui.rest(12)
	if tip.State() != component.Disappearing {
		t.Fatalf("got state %v, want the tip to fade out", tip.State())
	}
	inside := f32.Pt(float32(tip.Pos().X+ui.ed.State().GutterWidth())+20, float32(tip.Pos().Y)+20)
	ui.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: inside})
	ui.frame()
	ui.now = ui.now.Add(time.Second)
	ui.frame()
	if !tip.Shows(editor.GrammarLinkPrefixForTest) {
		t.Fatal("the tip has disappeared under the mouse")
	}
	ui.clickTip()
	ui.checkText("a bad word, then good")

	// The tip must not move to a place without an issue.
	ui.rest(3)
	ui.waitTip()
	ui.rest(12)
	for range 60 {
		ui.frame()
		time.Sleep(5 * time.Millisecond)
	}
	if tip.Visible() {
		t.Fatal("an outdated tip is displayed")
	}
}

func TestGrammarTipRequestsFrame(t *testing.T) {
	ui := newEditorUI(t, "a.txt", "a bad word")
	refreshed := make(chan struct{}, 100)
	ui.ed.HoverTips().SetRefresh(func() { refreshed <- struct{}{} })
	ui.ed.OnHover(ui.context(), gvcode.HoverEvent{Pos: gvcode.Position{Column: 3, Runes: 3}})
	select {
	case <-refreshed:
	case <-time.After(5 * time.Second):
		t.Fatal("no frame is requested to show the tip")
	}
}

func TestGrammarFollowsText(t *testing.T) {
	ui := newEditorUI(t, "a.typ", "a bad word")

	ui.ed.State().SetCaret(0, 0)
	ui.ed.State().Insert("bad ")
	ui.frame()
	ui.checkSquiggles("6-9")
	ui.wait("the text to be checked", func() bool { return ui.squiggles() == "0-3 6-9" })
	ui.checkText("bad a bad word")

	// An issue disappears when its word is changed, but not when text is added next to it.
	ui.ed.State().SetCaret(3, 3)
	ui.ed.State().Insert(",")
	ui.frame()
	ui.checkSquiggles("0-3 7-10")
	ui.ed.State().SetCaret(10, 10)
	ui.ed.State().Insert("ly")
	ui.frame()
	ui.checkSquiggles("0-3")
	ui.press("Z", key.ModShortcut)
	ui.press("Z", key.ModShortcut)
	ui.wait("the text to be checked", func() bool { return ui.squiggles() == "0-3 6-9" })

	result := ui.ed.GrammarResult()
	first := result.Issues[0]
	fix := editor.NewQuickFixForTest(result.Version, first)

	// A locked document can not be changed.
	ui.ed.State().WithOptions(gvcode.ReadOnlyMode(true))
	if ui.ed.ApplyGrammarAction(fix, first, lsp.GrammarAction{Kind: lsp.GrammarReplace, NewText: "x"}) {
		t.Fatal("a read only document is changed")
	}
	ui.checkText("bad a bad word")
	ui.ed.State().WithOptions(gvcode.ReadOnlyMode(false))

	// Go to the next issue, and start over at the end.
	for _, want := range []int{6, 0, 6} {
		ui.ed.GotoNextIssue(ui.context())
		if caret, _ := ui.ed.State().Selection(); caret != want {
			t.Fatalf("caret at %d, want %d", caret, want)
		}
	}

	// Ignored issues, and all occurrences of accepted words, disappear at once.
	if !ui.ed.ApplyGrammarAction(fix, first, lsp.GrammarAction{Kind: lsp.GrammarIgnore}) || len(ui.grammar.ran) != 1 {
		t.Fatal("expected the command to be run")
	}
	ui.checkSquiggles("6-9")
	ui.ed.ApplyGrammarAction(fix, first, lsp.GrammarAction{Kind: lsp.GrammarAddToUserDict})
	ui.checkSquiggles("")

	// The issues disappear when the checker is stopped.
	ui.grammar.pause(false)
	ui.frame()
	ui.checkSquiggles("0-3 6-9")
	ui.grammar.mu.Lock()
	ui.grammar.result = nil
	ui.grammar.mu.Unlock()
	ui.frame()
	ui.checkSquiggles("")

	ui.ed.Close()
	if ui.grammar.open != 0 {
		t.Fatal("expected the document to be closed")
	}
}

func TestGrammarTracker(t *testing.T) {
	for _, tt := range []struct {
		before, after string
		start, end    int
		want          string // empty if the issue is modified
	}{
		{"a teh b", "new a teh b", 2, 5, "teh"},
		{"a teh b", "a teh b new", 2, 5, "teh"},
		{"😀 中 teh b", "😀😀 é中 teh b", 4, 7, "teh"},
		{"a teh b", "a teh, b", 2, 5, "teh"},
		{"a teh b", "a (teh b", 2, 5, "teh"},
		{"a teh b", "a the b", 2, 5, ""},
		{"a teh b", "a tehm b", 2, 5, ""},
		{"a teh b", "a teh", 2, 5, "teh"},
		{"a teh b", "ateh b", 2, 5, ""}, // joined with another word
		{"a teh b", "a tehb", 2, 5, ""},
		{"a teh b", "", 2, 5, ""},
		{"a teh b", "a  b", 2, 5, ""},
		{"a é b", "a è b", 2, 3, ""}, // only a part of the bytes is different
		{"a b", "a b", 2, 3, "b"},
	} {
		tracker := editor.NewGrammarTrackerForTest(tt.before, 1)
		if changed := tracker.Update(tt.after); changed != (tt.before != tt.after) {
			t.Errorf("%q to %q: changed is %v", tt.before, tt.after, changed)
		}
		got := ""
		if start, end, ok := tracker.Rebase(1, tt.start, tt.end); ok {
			got = string([]rune(tt.after)[start:end])
		}
		if got != tt.want {
			t.Errorf("%q to %q: got %q, want %q", tt.before, tt.after, got, tt.want)
		}
	}

	// Versions which are too old are unknown.
	tracker := editor.NewGrammarTrackerForTest("", 0)
	for i := range editor.MaxGrammarEditsForTest + 10 {
		tracker.Update(strings.Repeat("x ", i+1))
	}
	if _, ok := tracker.Since(0); ok || tracker.Edits() != editor.MaxGrammarEditsForTest {
		t.Fatal("expected old edits to be dropped")
	}
	if edits, ok := tracker.Since(tracker.Base()); !ok || edits != editor.MaxGrammarEditsForTest {
		t.Fatal("the oldest version must be known")
	}
}

func TestGrammarUnsupportedFile(t *testing.T) {
	ui := newEditorUI(t, "refs.bib", "bad")
	if ui.ed.HasGrammar() || ui.grammar.open != 0 {
		t.Fatal("grammar checking must not be enabled")
	}
	base := editor.CommonMenuOptionsForTest(ui.context(), ui.ed.TextEditor)
	if got := editor.EditorMenuOptions(ui.context(), ui.ed.TextEditor); len(got[0]) != len(base[0]) {
		t.Fatal("the menu must not be changed")
	}
	ui.press(";", key.ModShortcut)
	ui.ed.Close()
}

func TestGrammarTipRemovals(t *testing.T) {
	replace := func(text string) lsp.GrammarAction {
		return lsp.GrammarAction{Kind: lsp.GrammarReplace, NewText: text}
	}
	ignore := lsp.GrammarAction{Kind: lsp.GrammarIgnore}

	for _, test := range []struct {
		text    string
		actions []lsp.GrammarAction
		want    string
	}{
		{"The the", []lsp.GrammarAction{replace("The"), ignore}, "[Remove duplicate word](command:harper?0)\n\n[Ignore](command:harper?1)"},
		{"to\nto", []lsp.GrammarAction{replace("to"), replace("to do")}, "[Remove duplicate word](command:harper?0)\n\nReplace with:\n\n- [“to do”](command:harper?1)"},
		{"very", []lsp.GrammarAction{replace("")}, "[Remove “very”](command:harper?0)"},
		{"the a", []lsp.GrammarAction{replace("the")}, "Replace with:\n\n- [“the”](command:harper?0)"},
		{"The", []lsp.GrammarAction{replace("the")}, "Replace with:\n\n- [“the”](command:harper?0)"},
	} {
		fix := editor.NewQuickFixForTest(0, lsp.GrammarIssue{Message: "Issue.", Text: test.text, Actions: test.actions})
		if got := fix.Tip(false); got != "Issue.\n\n"+test.want {
			t.Errorf("%q: got %q, want %q", test.text, got, test.want)
		}
	}
}
