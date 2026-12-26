package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"

	"acribo/keymap"
	"acribo/typst/markup"
	"acribo/typst/richdoc"
	"acribo/ui/editors"
)

func TestComments(t *testing.T) {
	a := newAppUI(t)
	const main = "= Title\r\n\r\nSome *important* words in a paragraph, see https://a.b.\r\n\r\n- one\r\n- two\r\n"
	const part = "Text // TODO: check this\nmore /* no note */\n"
	dir := a.openProject(map[string]string{"main.typ": main, "part.typ": part})
	general := a.Service().Settings().General()
	general.Author = "Ada"
	if err := general.Save(); err != nil {
		t.Fatal(err)
	}
	a.openFile("main.typ")
	doc := a.Home().CurrentView().(*editors.TypstEditor)
	a.wait("the editor", doc.IsReady)
	original := doc.Text()

	a.shortcut(keymap.ToggleComments)
	panel := a.Notes()
	count := func(n int) func() bool { return func() bool { return len(panel.NotesForTest()) == n } }
	a.wait("the to-do", count(1))

	// add adds a comment to a text with the dialog.
	add := func(selected, text string) {
		t.Helper()
		start := len([]rune(doc.Text()[:strings.Index(doc.Text(), selected)]))
		editors.SourceEditorForTest(doc).SetSelection(start+len([]rune(selected)), start)
		a.frame()
		a.shortcut(keymap.AddComment)
		a.wait("the dialog", func() bool { return a.Modal() != nil })
		a.frame()
		a.typeText(text)
		a.press(key.NameReturn, 0)
		a.wait("the end of the dialog", func() bool { return a.Modal() == nil })
	}
	today := time.Now().Format(time.DateOnly)
	note := func(text string) string { return "/* @note(Ada, " + today + "): " + text + " */" }

	add("important", "Why? */ Really")
	a.wait("the comment", count(2))
	if want := strings.Replace(original, "*important*", "*important"+note(`Why? *\/ Really`)+"*", 1); doc.Text() != want {
		t.Fatalf("got %q\nwant %q", doc.Text(), want)
	}

	// The paragraph is still text in the visual editor, where another one is added.
	a.shortcut(keymap.ToggleVisual)
	visual, _ := editors.VisualForTest(doc)
	a.frame()
	add("two", "And three?")
	a.wait("the second comment", count(3))
	if !strings.Contains(doc.Text(), "- two"+note("And three?")+"\n") {
		t.Fatalf("got %q", doc.Text())
	}
	if strings.Contains(strings.Join(visibleKinds(visual.Doc()), " "), "source") {
		t.Errorf("a comment turned text into source code: %v", visibleKinds(visual.Doc()))
	}
	a.shot("comments")
	if notes := panel.NotesForTest(); notes[0].Text != "Why? */ Really" || notes[1].Text != "And three?" || notes[2].Keyword != "TODO" {
		t.Errorf("got the comments %+v", notes)
	}

	// Change it, and go to one in another file.
	panel.EditForTest(1)
	a.wait("the dialog", func() bool { return a.Modal() != nil })
	a.frame()
	a.typeText("Only two?") // It replaces the text.
	a.press(key.NameReturn, 0)
	a.wait("the changed comment", func() bool { return strings.Contains(doc.Text(), note("Only two?")) })
	a.wait("the changed list", func() bool { return panel.NotesForTest()[1].Text == "Only two?" })

	// A file which is not open is changed too, and an open one keeps its line breaks.
	panel.ResolveForTest(2)
	a.wait("the resolved to-do", count(2))
	if data, err := os.ReadFile(filepath.Join(dir, "part.typ")); err != nil || string(data) != "Text\nmore /* no note */\n" {
		t.Errorf("the other file contains %q, %v", data, err)
	}
	panel.ResolveForTest(0)
	a.wait("one comment", count(1))
	panel.ResolveForTest(0)
	a.wait("no comments", count(0))
	a.shot("comments-empty")
	if doc.Text() != original {
		t.Errorf("the text is %q", doc.Text())
	}
	if err := doc.Save(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "main.typ")); err != nil || string(data) != main {
		t.Errorf("the file contains %q, %v", data, err)
	}

	// There is no place for a comment in a formula or in code.
	if !doc.ApplyChange(insertAtEnd(doc.Text(), "\n`raw text`\n")) {
		t.Fatal("the text was not changed")
	}
	at := strings.Index(doc.Text(), "raw text")
	editors.SourceEditorForTest(doc).SetSelection(at+3, at+3)
	a.frame()
	a.shortcut(keymap.AddComment)
	a.frame()
	if a.Modal() != nil {
		t.Error("a comment can be added to raw text")
	}
}

func insertAtEnd(text, added string) markup.Change {
	end := len([]rune(text))
	return markup.Change{Start: end, End: end, Text: added}
}

func visibleKinds(d *richdoc.Doc) []string {
	var kinds []string
	for _, b := range d.Blocks {
		if b.Kind.IsCode() {
			kinds = append(kinds, "source")
		} else {
			kinds = append(kinds, "text")
		}
	}
	return kinds
}
