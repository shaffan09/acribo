package tests

import (
	"strings"
	"testing"

	"acribo/keymap"
	"acribo/service/bus"
	"acribo/typst/markup"
	"acribo/ui/editors"
)

func TestProblems(t *testing.T) {
	a := newAppUI(t)
	a.openProject(map[string]string{"main.typ": "= Title\n\nSome text\n\nπ😀 #missing\n", "refs.bib": ""})
	a.openFile("main.typ")
	a.wait("the error", func() bool { errors, _ := a.Problems().Counts(); return errors == 1 })
	if problem := a.Problems().Problems()[0]; problem.Name != "main.typ" || !strings.Contains(problem.Message, "missing") {
		t.Fatalf("got the problem %+v", problem)
	}

	a.shortcut(keymap.ToggleProblems)
	if !a.ProblemsVisible() || a.ConsoleVisible() {
		t.Fatal("the problems are not shown")
	}
	a.frame()
	a.shot("problems")
	a.shortcut(keymap.ToggleConsole)
	if a.ProblemsVisible() || !a.ConsoleVisible() {
		t.Fatal("the console is not shown instead")
	}
	a.shortcut(keymap.ToggleConsole)
	if a.ProblemsVisible() || a.ConsoleVisible() {
		t.Fatal("the panel is not hidden")
	}
	a.srv.EventBus().Emit(bus.TopicShowProblems, nil)
	a.wait("the problems", a.ProblemsVisible)

	// The position is found again from another file. An emoji has two UTF-16 units.
	a.openFile("refs.bib")
	a.Problems().Open(a.Problems().Problems()[0])
	a.wait("the document", func() bool { return a.currentID() == editors.TypstEditorViewID })
	doc := a.Home().CurrentView().(*editors.TypstEditor)
	a.wait("the caret", func() bool { return doc.CaretLine() == 4 })
	caret, _ := editors.SourceEditorForTest(doc).Selection()
	if rest := string([]rune(doc.Text())[caret:]); !strings.HasPrefix(rest, "missing") {
		t.Fatalf("the caret is before %q", rest)
	}

	at := len([]rune(doc.Text()[:strings.Index(doc.Text(), "#")]))
	if !doc.ApplyChange(markup.Change{Start: at, End: at + len("#missing")}) {
		t.Fatal("the text was not changed")
	}
	a.wait("no problems", func() bool {
		errors, _ := a.Problems().Counts()
		return errors == 0 && len(a.Problems().Problems()) == 0
	})
}
