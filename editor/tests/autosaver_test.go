package tests

import (
	"errors"
	"os"
	"testing"
	"time"

	"gioui.org/io/key"

	"looz.ws/typstify/editor"
)

func TestAutoSaverSavesAfterInterval(t *testing.T) {
	saved := make(chan string, 10)
	as := editor.NewAutoSaver(20*time.Millisecond, func(content string) error {
		saved <- content
		return nil
	})
	as.Update("a")
	as.Update("ab")
	if got := <-saved; got != "ab" {
		t.Fatalf("got %q", got)
	}
	as.Stop()
	if len(saved) != 0 || as.HasPendingChanges() {
		t.Fatalf("saved %d times more, pending: %v", len(saved), as.HasPendingChanges())
	}
}

// Text typed while the file is written is saved, too.
func TestAutoSaverUpdateDuringSave(t *testing.T) {
	started, resume := make(chan string), make(chan struct{})
	as := editor.NewAutoSaver(10*time.Millisecond, func(content string) error {
		started <- content
		<-resume
		return nil
	})
	as.Update("first")
	if got := <-started; got != "first" {
		t.Fatalf("got %q", got)
	}
	as.Update("second")
	resume <- struct{}{}
	select {
	case got := <-started:
		if got != "second" {
			t.Fatalf("got %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the second update is not saved")
	}
	if !as.HasPendingChanges() {
		t.Fatal("no pending changes before the end of the save")
	}
	resume <- struct{}{}
	as.Stop()
	if as.HasPendingChanges() {
		t.Fatal("pending changes after the save")
	}
}

func TestAutoSaverKeepsContentAfterError(t *testing.T) {
	var got string
	fail := errors.New("disk full")
	err := fail
	as := editor.NewAutoSaver(time.Hour, func(content string) error {
		if err == nil {
			got = content
		}
		return err
	})
	as.Update("text")
	if as.Save() != fail || !as.HasPendingChanges() {
		t.Fatal("the content is not pending after an error")
	}
	err = nil
	if as.Stop() != nil || got != "text" {
		t.Fatalf("got %q", got)
	}
	as.Update("late")
	if as.HasPendingChanges() {
		t.Fatal("updated after Stop")
	}
}

func TestSaveShortcutAndClose(t *testing.T) {
	ui := newEditorUI(t, "main.typ", "one\r\ntwo\r\n") // saves automatically after 10s
	check := func(want string) {
		t.Helper()
		got, err := os.ReadFile(ui.ed.File())
		if err != nil || string(got) != want {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
	insert := func(text string) {
		ui.router.Queue(key.EditEvent{Range: ui.router.EditorState().Selection.Range, Text: text})
		ui.frame()
	}

	insert("A")
	check("one\r\ntwo\r\n")
	ui.press("S", key.ModShortcut)
	check("Aone\r\ntwo\r\n")

	insert("B")
	ui.ed.Close()
	check("ABone\r\ntwo\r\n")
}

// The file is not overwritten if another program has changed it.
func TestSaveKeepsExternalChanges(t *testing.T) {
	ui := newEditorUI(t, "main.typ", "text")
	if err := os.WriteFile(ui.ed.File(), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	ui.press("S", key.ModShortcut)
	if got, _ := os.ReadFile(ui.ed.File()); string(got) != "other" {
		t.Fatalf("got %q", got)
	}
}
