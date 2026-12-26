package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/io/key"

	"acribo/keymap"
	"acribo/service"
	"acribo/typst/markup"
	"acribo/ui/dialog"
	"acribo/ui/editors"
	"acribo/ui/history"
)

func (a *appUI) currentDocument() service.OpenDocument {
	a.t.Helper()
	doc, ok := a.Home().CurrentView().(service.OpenDocument)
	if !ok {
		a.t.Fatalf("the current tab is %T", a.Home().CurrentView())
	}
	return doc
}

func (a *appUI) openHistory() *history.View {
	a.t.Helper()
	a.shortcut(keymap.ShowHistory)
	v, ok := a.Home().CurrentView().(*history.View)
	if !ok {
		a.t.Fatalf("the current tab is %T", a.Home().CurrentView())
	}
	return v
}

func TestVersionHistory(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(thesis)
	path := filepath.Join(dir, "main.typ")
	a.openFile("main.typ")
	doc := a.currentDocument()
	a.wait("the editor", doc.IsReady)

	original := doc.Text()
	at := strings.Index(original, "In this thesis")
	if !doc.ApplyChange(markup.Change{Start: at, End: at + len("In this thesis"), Text: "Here"}) {
		t.Fatal("the text was not changed")
	}
	edited := doc.Text()

	v := a.openHistory()
	a.wait("the changes", func() bool { added, removed, ok := v.ChangesForTest(); return ok && added == 1 && removed == 1 })
	if versions := v.VersionsForTest(); len(versions) != 1 {
		t.Fatalf("got the versions %v", versions)
	}
	a.shot("history")

	// Keep the current text with a name.
	v.SaveVersionForTest()
	a.wait("the dialog", func() bool { return a.Modal() != nil && a.Modal().ID() == dialog.LinkDialogViewID })
	a.typeText("Sent to my supervisor")
	a.press(key.NameReturn, 0)
	a.wait("the named version", func() bool {
		versions := v.VersionsForTest()
		return len(versions) == 2 && versions[0].Name == "Sent to my supervisor"
	})
	a.wait("no changes", func() bool { added, removed, ok := v.ChangesForTest(); return ok && added+removed == 0 })
	v.ShowPreviousForTest(true)
	a.wait("the changes of the version", func() bool { added, _, ok := v.ChangesForTest(); return ok && added == 1 })
	a.shot("history-named")

	// Restore the first one, and undo that.
	v.SelectForTest(v.VersionsForTest()[1].ID)
	v.RestoreForTest()
	a.wait("the restored text", func() bool { return doc.Text() == original })
	a.wait("the restored file", func() bool { return a.currentID() == editors.TypstEditorViewID })
	a.press("Z", key.ModShortcut)
	a.wait("the edited text", func() bool { return doc.Text() == edited })

	// The versions are still there after the file is renamed outside of an editor.
	if err := a.srv.History().Rename(path, filepath.Join(dir, "thesis.typ")); err != nil {
		t.Fatal(err)
	}
	if versions, _ := a.srv.History().List(filepath.Join(dir, "thesis.typ")); len(versions) < 2 {
		t.Fatalf("got the versions %v", versions)
	}
}

func TestRestoreClosedFile(t *testing.T) {
	a := newAppUI(t)
	const old, current = "= Old\r\ntext\r\n", "= New\r\ntext\r\n"
	dir := a.openProject(map[string]string{"main.typ": "", "windows.typ": current})
	path := filepath.Join(dir, "windows.typ")
	if err := a.srv.History().Add(path, []byte(old), ""); err != nil {
		t.Fatal(err)
	}
	if err := a.Home().RequestSwitch(history.Intent(path)); err != nil {
		t.Fatal(err)
	}
	v := a.Home().CurrentView().(*history.View)
	a.wait("the version", func() bool { return len(v.VersionsForTest()) == 1 })
	v.RestoreForTest()
	a.wait("the restored file", func() bool { data, _ := os.ReadFile(path); return string(data) == old })
	versions, err := a.srv.History().List(path)
	if err != nil {
		t.Fatal(err)
	}
	if content, _ := a.srv.History().Content(path, versions[len(versions)-2].ID); string(content) != current {
		t.Fatalf("the replaced text is lost, got %q", content)
	}
}
