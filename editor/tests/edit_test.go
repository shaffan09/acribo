package tests

import (
	"testing"

	"gioui.org/io/key"
	"github.com/oligo/gvcode"

	"looz.ws/typstify/editor"
)

func TestApplyEdit(t *testing.T) {
	ui := newEditorUI(t, "main.typ", "Hällo world\n")
	defer ui.ed.Close()
	changes, carets := 0, 0
	ui.ed.ApplyOptions(editor.WithListeners(editor.EditorListeners{
		OnTextChange:   func() { changes++ },
		OnSelectChange: func(gvcode.Position) { carets++ },
	}))

	check := func(text string, start, end int) {
		t.Helper()
		ui.frame()
		if got := ui.ed.Text(); got != text {
			t.Errorf("text %q, want %q", got, text)
		}
		if s, e := ui.ed.Selection(); s != start || e != end {
			t.Errorf("selection %d-%d, want %d-%d", s, e, start, end)
		}
	}

	revision := ui.ed.Revision()
	if !ui.ed.ApplyEdit(6, 11, "$x$", 8) {
		t.Fatal("not applied")
	}
	check("Hällo $x$\n", 8, 8)
	if changes != 1 || ui.ed.Revision() != revision+1 {
		t.Errorf("reported %d changes, revision %d after %d", changes, ui.ed.Revision(), revision)
	}
	if carets == 0 {
		t.Error("the caret was not reported")
	}

	// Typed characters are undone together.
	for i, r := range "abc" {
		ui.ed.ApplyEdit(5+i, 5+i, string(r), 6+i)
	}
	check("Hälloabc $x$\n", 8, 8)
	ui.ed.Undo()
	if got := ui.ed.Text(); got != "Hällo $x$\n" {
		t.Errorf("got %q after undo", got)
	}
	ui.ed.Undo()
	if got := ui.ed.Text(); got != "Hällo world\n" {
		t.Errorf("got %q after undoing the replacement", got)
	}
	if ui.ed.Undo() {
		t.Error("there is nothing left to undo")
	}
	ui.ed.Redo()
	ui.ed.Redo()
	if got := ui.ed.Text(); got != "Hälloabc $x$\n" {
		t.Errorf("got %q after redo", got)
	}

	for _, r := range [][2]int{{-1, 0}, {3, 2}, {0, 1000}, {2, 2}} {
		if ui.ed.ApplyEdit(r[0], r[1], "", 0) {
			t.Errorf("invalid range %v was edited", r)
		}
	}
	ui.ed.State().WithOptions(gvcode.ReadOnlyMode(true))
	if ui.ed.ApplyEdit(0, 1, "x", 1) || ui.ed.Undo() {
		t.Error("read-only text was changed")
	}
}

func TestEditFormulaCommand(t *testing.T) {
	ui := newEditorUI(t, "main.typ", "a $x$\n")
	defer ui.ed.Close()
	offset := -1
	ui.ed.ApplyOptions(editor.WithListeners(editor.EditorListeners{OnEditFormula: func(at int) { offset = at }}))
	ui.ed.SetSelection(3, 3)
	ui.press("M", key.ModShortcut|key.ModShift)
	if offset != 3 {
		t.Errorf("got the offset %d", offset)
	}
}

func TestPrepareWithoutShowing(t *testing.T) {
	ui := newEditorUI(t, "main.typ", "text\n")
	defer ui.ed.Close()
	ui.ed.Prepare(ui.context(), ui.th, ui.conf)
	if !ui.ed.ApplyEdit(4, 4, "s", 5) || ui.ed.Text() != "texts\n" {
		t.Errorf("got %q", ui.ed.Text())
	}
}
