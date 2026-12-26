package tests

import (
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/io/key"

	"acribo/keymap"
	"acribo/typst/markup"
	"acribo/ui/editors"
)

func TestWordCount(t *testing.T) {
	for _, visual := range []bool{false, true} {
		t.Run(map[bool]string{false: "source", true: "visual"}[visual], func(t *testing.T) {
			a := newAppUI(t)
			dir := a.openProject(map[string]string{
				"main.typ":    "One two.\n\n= Part\n\nThree *four* $x$ five\n\n#include \"parts/a.typ\"\n",
				"parts/a.typ": "Six seven\n\n#include \"/main.typ\"\n#include \"missing.typ\"\n",
			})
			a.openFile("main.typ")
			doc := a.Home().CurrentView().(*editors.TypstEditor)
			if _, on := editors.VisualForTest(doc); on != visual {
				a.shortcut(keymap.ToggleVisual)
			}
			a.wait("the words", func() bool { return doc.Words().File == 6 })
			if words := doc.Words(); words.Selection != 0 || words.HasSection || words.HasDocument || words.Goal != 0 {
				t.Errorf("got %+v at the start", words)
			}

			at := strings.Index(doc.Text(), "Three")
			editors.SourceEditorForTest(doc).SetSelection(at, at+len("Three *four*"))
			a.wait("the selection", func() bool { return doc.Words().Selection == 2 })
			if words := doc.Words(); words.Section != 4 || words.SectionTitle != "Part" {
				t.Errorf("got %+v with a selection", words)
			}

			a.Home().Run(keymap.ShowWords)
			a.wait("the whole document", func() bool { return doc.Words().HasDocument })
			if words := doc.Words(); words.Document != 8 {
				t.Errorf("the document has %d words", words.Document)
			}
			a.typeText("12a")
			if goal := doc.Words().Goal; goal != 12 {
				t.Errorf("the goal is %d", goal)
			}
			if saved := a.srv.Workspace().WordGoal(filepath.Join(dir, "main.typ")); saved != 12 {
				t.Errorf("the saved goal is %d", saved)
			}
			a.shot("words-" + map[bool]string{false: "source", true: "visual"}[visual])
			a.press(key.NameEscape, 0)

			if !doc.ApplyChange(markup.Change{Text: "New words. "}) {
				t.Fatal("the text was not changed")
			}
			a.wait("the new words", func() bool { return doc.Words().File == 8 })
		})
	}
}
