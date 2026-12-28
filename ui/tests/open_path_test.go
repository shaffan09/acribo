package tests

import (
	"runtime"
	"testing"

	"github.com/oligo/gioview/explorer"

	"acribo/keymap"
)

func TestOpenPathAfterCancel(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the panel of the system is used")
	}
	a := newAppUI(t)
	a.srv.InitFileChooser(func() *explorer.FileChooser {
		chooser, err := explorer.NewFileChooser(a.Home().ViewManager)
		if err != nil {
			t.Error(err)
		}
		return chooser
	})

	for range 3 {
		a.shortcut(keymap.OpenPath)
		a.wait("the file chooser", func() bool { return a.Modal() != nil })
		a.shortcut(keymap.OpenPath) // is ignored while the dialog is open
		count := 0
		for range a.Home().ModalViews() {
			count++
		}
		if count != 1 {
			t.Fatalf("%d dialogs are open", count)
		}
		a.Modal().OnFinish() // like the button Cancel
		a.wait("the closed file chooser", func() bool { return a.Modal() == nil })
	}
}
