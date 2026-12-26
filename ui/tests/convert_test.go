package tests

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"acribo/keymap"
	"acribo/toolchain"
	"acribo/ui/dialog"
)

func (a *appUI) convertDialog(id keymap.ID) dialog.ConvertForTest {
	a.t.Helper()
	a.Home().Run(id)
	a.wait("the dialog", func() bool { return a.Modal() != nil })
	return dialog.NewConvertForTest(a.Modal())
}

func (a *appUI) waitForError(d dialog.ConvertForTest, part string) {
	a.t.Helper()
	a.wait("the error with "+part, func() bool {
		progress, err, _ := d.State()
		return progress == "" && err != nil && strings.Contains(err.Error(), part)
	})
}

func TestInstallPandoc(t *testing.T) {
	// Only Pandoc is missing.
	found := hideTools(t)
	for id, path := range found {
		if id != toolchain.Pandoc {
			if err := os.Symlink(path, filepath.Join(os.Getenv("PATH"), toolchain.Get(id).ExeName())); err != nil {
				t.Skip(err)
			}
		}
	}
	a := newAppUI(t)
	a.srv.Installer().SetInstallForTest(func(ctx context.Context, id toolchain.ID, onProgress func(float32)) error {
		onProgress(0.4)
		path := toolchain.Get(id).InstalledPath()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, nil, 0o755)
	})
	dir := a.openProject(map[string]string{"main.typ": "Text", "notes.md": "Text"})
	if _, available := toolchain.Get(toolchain.Pandoc).Asset(); !available {
		t.Skip("there is no download")
	}

	d := a.convertDialog(keymap.Import)
	d.Confirm()
	a.waitForError(d, "Word")
	d.SetSource(filepath.Join(dir, "main.typ"))
	d.Confirm()
	a.waitForError(d, "Word")
	d.SetSource(filepath.Join(dir, "notes.md"))
	d.Confirm()
	a.waitForError(d, "Pandoc")
	if ok, _ := d.Pandoc(); ok {
		t.Skip("Pandoc is found without PATH")
	}
	a.shot("import-install")
	d.InstallPandoc()
	a.wait("Pandoc", func() bool { ok, running := d.Pandoc(); return ok && !running })
	if _, _, closed := d.State(); closed {
		t.Error("the dialog was closed")
	}
}

func TestConvertDocuments(t *testing.T) {
	if toolchain.Get(toolchain.Pandoc).Find("") == "" {
		t.Skip("Pandoc is not installed")
	}
	a := newAppUI(t)
	dir := a.openProject(map[string]string{"main.typ": "= Title\nText with *bold*.", "broken.typ": "#unknown", "source/notes.md": "# Notes\n\nImported *text*."})
	a.openFile("main.typ")

	d := a.convertDialog(keymap.Export)
	d.SetFormat("docx")
	a.frame()
	a.shot("export-word")
	d.Confirm()
	word := filepath.Join(dir, "output", "main.docx")
	a.wait("the Word file", func() bool { _, err := os.Stat(word); return err == nil && a.Modal() == nil })

	for range 2 {
		d = a.convertDialog(keymap.Import)
		if d.Folder() != dir {
			t.Errorf("got the folder %q", d.Folder())
		}
		d.SetSource(filepath.Join(dir, "source", "notes.md"))
		a.frame()
		a.shot("import")
		d.Confirm()
		a.wait("the closed dialog", func() bool { return a.Modal() == nil })
	}
	a.wait("the new file", func() bool { vw := a.Home().CurrentView(); return vw != nil && vw.Title() == "notes 2.typ" })
	for _, name := range []string{"notes.typ", "notes 2.typ"} {
		if text, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(text) != "= Notes\nImported #emph[text].\n" {
			t.Errorf("%s: got %q, %v", name, text, err)
		}
	}

	// Errors of Typst are displayed in the dialog.
	a.openFile("broken.typ")
	d = a.convertDialog(keymap.Export)
	d.SetFormat("md")
	d.Confirm()
	a.waitForError(d, "unknown variable")
	a.shot("export-error")
}
