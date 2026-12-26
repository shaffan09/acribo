package tests

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"acribo/keymap"
	"acribo/service/history"
	"acribo/ui/editors"
	"acribo/ui/search"
)

func TestReplaceInProject(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(map[string]string{
		"main.typ":  "= Colour\n\nThe colour and the colours.\n",
		"part.typ":  "A colour\r\nwith Colour.\r\n",
		"lib.typ":   "#let colour = red\n",
		"late.typ":  "colour\n",
		"other.typ": "Nothing\n",
	})
	path := func(name string) string { return filepath.Join(dir, name) }
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	a.openFile("main.typ")
	doc := a.Home().CurrentView().(*editors.TypstEditor)
	a.wait("the editor", doc.IsReady)
	original := doc.Text()

	a.shortcut(keymap.ReplaceInProject)
	v, ok := a.Home().CurrentView().(*search.ReplaceView)
	if !ok {
		t.Fatalf("the current tab is %T", a.Home().CurrentView())
	}
	a.frame()
	a.typeText("colour")
	a.wait("the matches", func() bool { places, ok := v.MatchesForTest(); return ok && len(places) == 7 })
	v.SetForTest("colour", "color")
	a.wait("the matches again", func() bool { _, ok := v.MatchesForTest(); return ok })
	places, _ := v.MatchesForTest()
	if want := []string{"late.typ:0:0:colour", "lib.typ:0:5:colour", "main.typ:0:2:Colour", "main.typ:2:4:colour", "main.typ:2:19:colour", "part.typ:0:2:colour", "part.typ:1:5:Colour"}; !slices.Equal(places, want) {
		t.Fatalf("got the matches %q", places)
	}

	v.ToggleForTest(1, -1) // the whole file lib.typ
	v.ToggleForTest(2, 0)  // the title
	a.frame()
	a.shot("replace")
	// A click shows the place, and the selection is kept.
	a.click(500, 350)
	a.wait("the place", func() bool { return a.currentID() == editors.TypstEditorViewID && doc.CaretLine() == 2 })
	a.shortcut(keymap.NextTab)
	a.wait("the view", func() bool {
		_, ok := v.MatchesForTest()
		return ok && a.currentID() == search.ReplaceViewID
	})
	// The file is changed by another program after the search.
	if err := os.WriteFile(path("late.typ"), []byte("my colour\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v.ReplaceForTest()
	a.wait("the replacement", func() bool { _, _, _, ok := v.ResultForTest(); return ok })
	if replaced, files, failed, _ := v.ResultForTest(); replaced != 4 || files != 2 || !slices.Equal(failed, []string{"late.typ"}) {
		t.Errorf("%d matches in %d files were replaced, and not in %q", replaced, files, failed)
	}
	a.shot("replaced")

	if got, want := doc.Text(), "= Colour\n\nThe color and the colors.\n"; got != want {
		t.Errorf("the open file contains %q", got)
	}
	for name, want := range map[string]string{"part.typ": "A color\r\nwith color.\r\n", "lib.typ": "#let colour = red\n", "late.typ": "my colour\n", "other.typ": "Nothing\n"} {
		if got := read(name); got != want {
			t.Errorf("%s contains %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{"main.typ": original, "part.typ": "A colour\r\nwith Colour.\r\n"} {
		versions, err := a.srv.History().List(path(name))
		kept := slices.ContainsFunc(versions, func(v history.Version) bool {
			content, err := a.srv.History().Content(path(name), v.ID)
			return err == nil && string(content) == want
		})
		if err != nil || !kept {
			t.Errorf("the old text of %s is not in the versions %+v, %v", name, versions, err)
		}
	}

	// One undo brings the open file back.
	a.shortcut(keymap.PrevTab)
	a.wait("the document", func() bool { return a.currentID() == editors.TypstEditorViewID })
	if !editors.SourceEditorForTest(doc).Undo() || doc.Text() != original {
		t.Errorf("the file contains %q after undo", doc.Text())
	}
}
