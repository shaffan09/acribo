package editor

import (
	"image"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/x/component"
	"gioui.org/x/richtext"
	"github.com/oligo/gioview/menu"
	"github.com/oligo/gvcode"
	"github.com/oligo/gvcode/gutter/providers"

	"looz.ws/typstify/lsp"
)

// This file exposes internals to the tests in the tests directory, which can access only
// exported names. The names end with ForTest, and must not be used by other code.

const (
	GrammarLinkPrefixForTest = grammarLinkPrefix
	MaxGrammarEditsForTest   = maxGrammarEdits
)

func ParseDiffOutputForTest(output []byte) []*providers.DiffHunk { return parseDiffOutput(output) }

func FinalizeHunkTypeForTest(hunk *providers.DiffHunk) { finalizeHunkType(hunk) }

// LanguageOptionsForTest returns the options registered for the type of the file.
func LanguageOptionsForTest(path string) []TextEditorOption { return langExtRegistry.optionsFor(path) }

// CommonMenuOptionsForTest returns the menu options without the ones for grammar checking.
func CommonMenuOptionsForTest(gtx C, editor *TextEditor) [][]menu.MenuOption {
	return editorMenuOptions(gtx, editor)
}

// EditorForTest gives access to the internals of an editor.
type EditorForTest struct{ *TextEditor }

func (e EditorForTest) State() *gvcode.Editor       { return e.state }
func (e EditorForTest) HoverTips() HoverTipsForTest { return HoverTipsForTest{e.hoverTips} }
func (e EditorForTest) SearchBar() *TextSearchBar   { return e.searchbar }
func (e EditorForTest) SearchBarHeight() int        { return e.searchbarHeight }

// ContextClickOffset returns the offset of the character of the last right click.
func (e EditorForTest) ContextClickOffset() int { return e.offsetAt(e.contextClickPos) }

func (e EditorForTest) HasGrammar() bool                           { return e.grammar != nil }
func (e EditorForTest) GrammarMenuActive() bool                    { return e.grammar.menuActive }
func (e EditorForTest) GrammarResult() *lsp.GrammarResult          { return e.grammar.result }
func (e EditorForTest) GrammarHoverAt(p gvcode.Position) OnHoverAt { return e.grammarHoverAt(p) }
func (e EditorForTest) OnGrammarLink(gtx C, link string)           { e.onGrammarLink(gtx, link) }
func (e EditorForTest) OnHover(gtx C, evt gvcode.HoverEvent)       { e.onHover(gtx, evt) }
func (e EditorForTest) GotoNextIssue(gtx C)                        { e.gotoNextIssue(gtx) }

// GrammarIssues returns the start and end of the displayed issues.
func (e EditorForTest) GrammarIssues() [][2]int {
	var ranges [][2]int
	for _, issue := range e.grammar.issues {
		ranges = append(ranges, [2]int{issue.start, issue.end})
	}
	return ranges
}

// GrammarHoverFix returns the fix shown by the hover tip.
func (e EditorForTest) GrammarHoverFix() QuickFixForTest {
	return QuickFixForTest{e.grammar.hoverFix.Load()}
}

func (e EditorForTest) ApplyGrammarAction(fix QuickFixForTest, issue lsp.GrammarIssue, action lsp.GrammarAction) bool {
	return e.applyGrammarAction(fix.fix, issue, action)
}

// HoverTipsForTest gives access to the internals of the hover tips.
type HoverTipsForTest struct{ *HoverTips }

func (h HoverTipsForTest) Visible() bool                             { return h.anim.Visible() }
func (h HoverTipsForTest) State() component.VisibilityAnimationState { return h.anim.State }
func (h HoverTipsForTest) SpanStyles() []richtext.SpanStyle          { return h.spanStyles }
func (h HoverTipsForTest) Bounds() image.Rectangle                   { return h.tipBounds }
func (h HoverTipsForTest) SetRefresh(refresh func())                 { h.refresh = refresh }

// QuickFixForTest gives access to the fixes of grammar issues.
type QuickFixForTest struct{ fix *quickFix }

func NewQuickFixForTest(version uint64, issues ...lsp.GrammarIssue) QuickFixForTest {
	return QuickFixForTest{&quickFix{version: version, issues: issues}}
}

func (q QuickFixForTest) Action(index int) (lsp.GrammarIssue, lsp.GrammarAction, bool) {
	return q.fix.action(index)
}

// Tip returns the content of the hover tip.
func (q QuickFixForTest) Tip(readOnly bool) string { return grammarTip(q.fix, readOnly) }

// GrammarTrackerForTest gives access to the tracking of text changes.
type GrammarTrackerForTest struct{ tracker grammarTracker }

func NewGrammarTrackerForTest(text string, version uint64) *GrammarTrackerForTest {
	return &GrammarTrackerForTest{newGrammarTracker(text, version)}
}

func (t *GrammarTrackerForTest) Update(text string) bool { return t.tracker.update(text) }
func (t *GrammarTrackerForTest) Base() uint64            { return t.tracker.base }
func (t *GrammarTrackerForTest) Edits() int              { return len(t.tracker.edits) }

// Since returns the number of edits since version, and false if it is too old.
func (t *GrammarTrackerForTest) Since(version uint64) (int, bool) {
	edits, ok := t.tracker.since(version)
	return len(edits), ok
}

// Rebase returns the range in the current text, and false if it has been modified since version.
func (t *GrammarTrackerForTest) Rebase(version uint64, start, end int) (int, int, bool) {
	edits, _ := t.tracker.since(version)
	return rebase(edits, start, end)
}

// MathDelimitersForTest gives access to the pairing of $ in Typst files.
type MathDelimitersForTest struct {
	State      *gvcode.Editor
	delimiters *mathDelimiters
}

func NewMathDelimitersForTest(state *gvcode.Editor) *MathDelimitersForTest {
	return &MathDelimitersForTest{State: state, delimiters: &mathDelimiters{state: state}}
}

func (m *MathDelimitersForTest) OnTextInput(ke key.EditEvent) bool {
	return m.delimiters.onTextInput(m.State, ke)
}

func (m *MathDelimitersForTest) OnDeleteBackward(gtx layout.Context, evt key.Event) gvcode.EditorEvent {
	return m.delimiters.onDeleteBackward(gtx, evt)
}
