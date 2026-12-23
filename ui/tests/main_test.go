package tests

import (
	"context"
	"image"
	"image/png"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"looz.ws/typstify/keymap"
	"looz.ws/typstify/service"
	"looz.ws/typstify/ui"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeAgentEnv) != "" {
		runFakeAgent()
		return
	}
	log.SetOutput(io.Discard)
	os.Exit(m.Run())
}

// appUI runs the application without a window.
type appUI struct {
	*ui.UIForTest
	t      *testing.T
	srv    *service.ServiceFacade
	router input.Router
	ops    op.Ops
	now    time.Time
	size   image.Point
	scale  float32
}

func newAppUI(t *testing.T) *appUI {
	t.Helper()
	srv, err := service.NewServiceForTest(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	grammar := srv.Settings().Grammar()
	grammar.Enabled = "false" // the checker may be downloaded
	if err := grammar.Save(); err != nil {
		t.Fatal(err)
	}
	a := &appUI{UIForTest: ui.NewUIForTest(srv), t: t, srv: srv, now: time.Now(), size: image.Pt(1280, 800), scale: 1}
	t.Cleanup(func() {
		a.Home().OnClose()
		srv.Close(context.Background())
	})
	a.frame()
	return a
}

// newProject writes the files and opens their folder.
func (a *appUI) openProject(files map[string]string) string {
	a.t.Helper()
	if _, err := exec.LookPath("tinymist"); err != nil {
		a.t.Skip("tinymist is not installed")
	}
	dir := filepath.Join(a.t.TempDir(), "thesis")
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			a.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			a.t.Fatal(err)
		}
	}
	a.OpenPath(dir)
	a.wait("the project", func() bool { return a.srv.CurrentProjectDir() == dir })
	return dir
}

func (a *appUI) frame() {
	for range 2 {
		a.now = a.now.Add(20 * time.Millisecond)
		a.ops.Reset()
		px := func(v int) int { return int(float32(v) * a.scale) }
		a.LayoutForTest(layout.Context{
			Ops:         &a.ops,
			Now:         a.now,
			Metric:      unit.Metric{PxPerDp: a.scale, PxPerSp: a.scale},
			Constraints: layout.Exact(image.Pt(px(a.size.X), px(a.size.Y))),
			Source:      a.router.Source(),
		})
		a.router.Frame(&a.ops)
	}
}

func (a *appUI) wait(what string, cond func() bool) {
	a.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for a.frame(); !cond(); a.frame() {
		if time.Now().After(deadline) {
			a.t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (a *appUI) press(name key.Name, mods key.Modifiers) {
	a.router.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press})
	a.frame()
	a.router.Queue(key.Event{Name: name, Modifiers: mods, State: key.Release})
	a.frame()
}

// shortcut presses the first shortcut of a command.
func (a *appUI) shortcut(id keymap.ID) {
	a.t.Helper()
	chords := a.srv.Keymap().Bindings(id)
	if len(chords) == 0 {
		a.t.Fatalf("%s has no shortcut", id)
	}
	a.press(chords[0].Name, chords[0].Modifiers)
}

func (a *appUI) typeText(text string) {
	// The window moves the caret behind the inserted text too.
	at := a.router.EditorState().Selection.Range
	caret := at.Start + utf8.RuneCountInString(text)
	a.router.Queue(key.EditEvent{Range: at, Text: text})
	a.router.Queue(key.SelectionEvent{Start: caret, End: caret})
	a.frame()
}

func (a *appUI) click(x, y float32) {
	pos := f32.Pt(x, y).Mul(a.scale)
	for _, evt := range []pointer.Event{
		{Kind: pointer.Move, Source: pointer.Mouse, Position: pos},
		{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pos},
		{Kind: pointer.Release, Source: pointer.Mouse, Position: pos},
	} {
		a.router.Queue(evt)
		a.frame()
	}
}

// shot saves a screenshot if TYPSTIFY_SCREENSHOTS is the path of a directory.
func (a *appUI) shot(name string) {
	a.t.Helper()
	dir := os.Getenv("TYPSTIFY_SCREENSHOTS")
	if dir == "" {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	scale := a.scale
	a.scale = 1.5
	defer func() { a.scale = scale; a.frame() }()
	a.frame()

	size := image.Pt(int(float32(a.size.X)*a.scale), int(float32(a.size.Y)*a.scale))
	w, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		a.t.Logf("no GPU: %v", err)
		return
	}
	defer w.Release()
	if err := w.Frame(&a.ops); err != nil {
		a.t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	if err := w.Screenshot(img); err != nil {
		a.t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		a.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		a.t.Fatal(err)
	}
}
