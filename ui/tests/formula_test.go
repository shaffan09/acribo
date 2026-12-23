package tests

import (
	"os"
	"path/filepath"
	"testing"

	"gioui.org/io/key"

	"looz.ws/typstify/editor"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/ui/editors"
	"looz.ws/typstify/ui/formula"
)

func (a *appUI) source() *editor.TextEditor {
	a.t.Helper()
	te, ok := a.Home().CurrentView().(*editors.TypstEditor)
	if !ok {
		a.t.Fatal("no Typst file is open")
	}
	return editors.SourceEditorForTest(te)
}

func (a *appUI) formulaDialog() (formula.DialogForTest, bool) {
	for modal := range a.Home().ModalViews() {
		if d, ok := modal.View.(*formula.Dialog); ok {
			return formula.DialogForTest{Dialog: d}, true
		}
	}
	return formula.DialogForTest{}, false
}

func (a *appUI) openFormula() formula.DialogForTest {
	a.t.Helper()
	a.shortcut(keymap.InsertFormula)
	a.wait("the formula dialog", func() bool { _, ok := a.formulaDialog(); return ok })
	for range 20 { // the animation
		a.frame()
	}
	d, _ := a.formulaDialog()
	return d
}

func (a *appUI) checkText(want string) {
	a.t.Helper()
	if got := a.source().Text(); got != want {
		a.t.Errorf("got the text %q, want %q", got, want)
	}
}

func (a *appUI) setTheme(name string) {
	general := a.srv.Settings().General()
	general.Theme = name
	if err := general.Save(); err != nil {
		a.t.Fatal(err)
	}
	a.frame()
}

func (a *appUI) typeKeys(text string) {
	for _, r := range text {
		a.typeText(string(r))
	}
}

func TestInsertFormula(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(map[string]string{"main.typ": "Light has  energy.\n"})
	a.openFile("main")
	a.frame()
	a.source().SetSelection(10, 10)

	d := a.openFormula()
	a.typeKeys("E=h/lambda ")
	if got := d.Source(); got != "E=h/lambda" || d.Code() != got {
		t.Errorf("got the source %q, the code %q", got, d.Code())
	}
	a.press(key.NameReturn, key.ModShortcut)
	a.wait("the dialog to close", func() bool { _, ok := a.formulaDialog(); return !ok })
	a.checkText("Light has $E=h/lambda$ energy.\n")

	// The editor has the focus again.
	a.typeText("!")
	a.checkText("Light has $E=h/lambda$! energy.\n")
	a.press("Z", key.ModShortcut)
	a.press("Z", key.ModShortcut)
	a.checkText("Light has  energy.\n")
	a.shortcut(keymap.Save)
	a.wait("the file", func() bool {
		content, _ := os.ReadFile(filepath.Join(dir, "main.typ"))
		return string(content) == "Light has  energy.\n"
	})
}

func TestEditFormula(t *testing.T) {
	const text = "Text $x+1$.\n\n$\n  a  b\n$ <eq>\n\nNew \n"
	a := newAppUI(t)
	a.openProject(map[string]string{"main.typ": text})
	a.openFile("main")
	a.frame()

	// Nothing is changed by confirming the same formula.
	a.source().SetSelection(7, 7)
	d := a.openFormula()
	if d.Source() != "x+1" || d.IsDisplay() {
		t.Errorf("got %q, own line %v", d.Source(), d.IsDisplay())
	}
	a.press(key.NameReturn, key.ModShortcut)
	a.checkText(text)

	a.openFormula()
	a.typeKeys("^2 ")
	a.press(key.NameEscape, 0)
	a.wait("the dialog to close", func() bool { _, ok := a.formulaDialog(); return !ok })
	a.checkText(text)

	// The line breaks around it are kept.
	a.source().SetSelection(17, 17)
	d = a.openFormula()
	if d.Source() != "a  b" || !d.IsDisplay() {
		t.Errorf("got %q, own line %v", d.Source(), d.IsDisplay())
	}
	a.typeKeys("+c")
	a.press(key.NameReturn, key.ModShortcut)
	a.checkText("Text $x+1$.\n\n$\n  a b+c\n$ <eq>\n\nNew \n")

	// A formula with a syntax error is edited as code.
	end := len([]rune(a.source().Text())) - 1
	a.source().SetSelection(end, end)
	d = a.openFormula()
	d.SetCode("sqrt(x")
	a.frame()
	if d.ParseErr() == nil {
		t.Error("the error was not found")
	}
	d.SetCode("sqrt(x)")
	d.SetDisplay(true)
	a.frame()
	if d.ParseErr() != nil {
		t.Error(d.ParseErr())
	}
	a.press(key.NameReturn, key.ModShortcut)
	a.checkText("Text $x+1$.\n\n$\n  a b+c\n$ <eq>\n\nNew $ sqrt(x) $\n")
}

func TestFormulaDialogAppearance(t *testing.T) {
	a := newAppUI(t)
	a.openProject(map[string]string{"main.typ": "$ x = (-b plus.minus sqrt(b^2 - 4 a c))/(2a) $\n\n$ mat(1, 2; 3, 4) $\n\n$ foo(x $\n"})
	a.openFile("main")
	a.frame()
	for _, theme := range []string{"Default Light", "Default Dark"} {
		a.setTheme(theme)
		for i, caret := range []int{5, 60, 78} {
			a.source().SetSelection(caret, caret)
			a.openFormula()
			d, _ := a.formulaDialog()
			if i == 1 {
				a.press(key.NameLeftArrow, 0)
			}
			a.wait("Typst", func() bool { done, _ := d.Rendering(); return done })
			if _, err := d.Rendering(); (err != nil) != (i == 2) {
				t.Errorf("formula %d: got the error %v", i, err)
			}
			a.shot("formula-" + theme + "-" + string(rune('1'+i)))
			a.press(key.NameEscape, 0)
			a.wait("the dialog to close", func() bool { _, ok := a.formulaDialog(); return !ok })
		}
	}
}
