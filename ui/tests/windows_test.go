package tests

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/io/key"

	"looz.ws/typstify/keymap"
	"looz.ws/typstify/lsp"
	"looz.ws/typstify/service"
	"looz.ws/typstify/ui"
	"looz.ws/typstify/ui/search"
	st "looz.ws/typstify/ui/settings"
)

// advance lets time pass for the window.
func (a *appUI) advance(d time.Duration) {
	a.now = a.now.Add(d)
	a.frame()
}

func TestCloseProject(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(thesis)
	a.openFile("methods")
	a.openFile("main.typ")
	a.typeText("Hello ")

	// The second key is not typed into the document.
	a.press("K", key.ModShortcut)
	a.router.Queue(key.Event{Name: "F", State: key.Press})
	a.typeText("f")
	if a.srv.CurrentProjectDir() != "" || len(a.Home().OpenedViews()) != 0 {
		t.Fatalf("the project %q is still open", a.srv.CurrentProjectDir())
	}
	a.advance(time.Second)
	if _, visible := a.PaletteMode(); visible {
		t.Fatal("the search is open")
	}
	content, err := os.ReadFile(filepath.Join(dir, "main.typ"))
	if err != nil || !strings.HasPrefix(string(content), "Hello #set") {
		t.Fatalf("got content %.20q, %v", content, err)
	}
	a.shot("closed-project")

	// The files are opened again with the project.
	a.OpenPath(dir)
	a.wait("the project", func() bool { return a.srv.CurrentProjectDir() == dir && len(a.Home().OpenedViews()) == 2 })
}

func TestSecondKeyFallback(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(thesis)
	a.openFile("main.typ")
	search1, search2 := keymap.Chord{Name: "P", Modifiers: key.ModShortcut}, keymap.Chord{Name: "K", Modifiers: key.ModShortcut}
	if err := a.srv.Keymap().Bind(keymap.SearchFiles, search1, search2); err != nil {
		t.Fatal(err)
	}
	a.frame()

	// Search opens if no second key is pressed.
	a.press("K", key.ModShortcut)
	if _, visible := a.PaletteMode(); visible {
		t.Fatal("the search does not wait for a second key")
	}
	a.advance(time.Second)
	a.paletteIs(search.Files)
	a.press(key.NameEscape, 0)

	// Text which is typed immediately is used for the search.
	a.press("K", key.ModShortcut)
	a.router.Queue(key.Event{Name: "M", State: key.Press})
	a.typeText("m")
	a.typeText("eth")
	a.paletteIs(search.Files)
	if got := a.PaletteText(); got != "meth" {
		t.Fatalf("got query %q", got)
	}
	a.press(key.NameEscape, 0)

	// Escape cancels, and the editor has the focus again.
	a.press("K", key.ModShortcut)
	a.press(key.NameEscape, 0)
	a.advance(time.Second)
	if _, visible := a.PaletteMode(); visible {
		t.Fatal("the search is open after Escape")
	}
	a.typeText("Back ")
	a.shortcut(keymap.Save)
	if content, _ := os.ReadFile(filepath.Join(dir, "main.typ")); !strings.HasPrefix(string(content), "Back #set") {
		t.Fatalf("got content %.20q", content)
	}
}

func TestRecordTwoKeys(t *testing.T) {
	a := newAppUI(t)
	a.Home().Run(keymap.OpenShortcuts)
	a.frame()
	page := st.ShortcutsForTest(a.Home().CurrentView())
	page.Record(keymap.ToggleConsole, 0)
	a.frame()
	a.press("K", key.ModShortcut)
	a.shot("shortcuts-second-key")
	a.press("J", 0)
	if got := a.srv.Keymap().Label(keymap.ToggleConsole); !strings.HasSuffix(got, "K J") {
		t.Fatalf("got shortcut %q", got)
	}
	a.press("K", key.ModShortcut)
	a.press("J", key.ModShortcut) // the modifier may still be pressed
	if !a.ConsoleVisible() {
		t.Fatal("the console is hidden")
	}
}

// testWindows runs an application with several windows.
type testWindows struct {
	t        *testing.T
	services *service.Application
	app      *ui.App
	opened   chan *appUI
	mu       sync.Mutex
	close    map[*appUI]chan struct{}
}

func newTestWindows(t *testing.T) *testWindows {
	services, err := service.NewApplicationForTest(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	grammar := services.Settings().Grammar()
	grammar.Enabled = "false"
	if err := grammar.Save(); err != nil {
		t.Fatal(err)
	}
	w := &testWindows{t: t, services: services, opened: make(chan *appUI, 10), close: make(map[*appUI]chan struct{})}
	w.app = ui.NewAppForTest(services, func(u *ui.UIForTest) {
		a := &appUI{UIForTest: u, t: t, srv: u.Service(), now: time.Now(), size: image.Pt(1280, 800), scale: 1}
		done := make(chan struct{})
		w.mu.Lock()
		w.close[a] = done
		w.mu.Unlock()
		w.opened <- a
		<-done
	})
	t.Cleanup(func() {
		for a := range w.close {
			w.closeWindow(a)
		}
		w.app.Wait()
		services.Close()
	})
	return w
}

func (w *testWindows) next() *appUI {
	w.t.Helper()
	select {
	case a := <-w.opened:
		a.frame()
		return a
	case <-time.After(5 * time.Second):
		w.t.Fatal("no window is opened")
		return nil
	}
}

func (w *testWindows) closeWindow(a *appUI) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if done := w.close[a]; done != nil {
		close(done)
		w.close[a] = nil
	}
}

func TestSeveralWindows(t *testing.T) {
	w := newTestWindows(t)
	w.app.Open("")
	first := w.next()
	dir1 := first.openProject(thesis)

	first.shortcut(keymap.NewWindow)
	second := w.next()
	if second.srv.CurrentProjectDir() != "" {
		t.Fatal("the new window has a project")
	}
	dir2 := second.openProject(thesis)
	first.openFile("main.typ")
	second.openFile("main.typ")

	// Each window has its own language server.
	settings := w.services.Settings()
	if lsp.GetLspClient(dir1, settings) == lsp.GetLspClient(dir2, settings) {
		t.Fatal("the windows share a language server")
	}
	for _, a := range []*appUI{first, second} {
		dir := a.srv.CurrentProjectDir()
		a.wait("the compiled document in "+dir, func() bool {
			status := lsp.GetLspClient(dir, settings).CompileStatus()
			return status != nil && status.PageCount > 0
		})
	}

	// A project is opened only once.
	shown := make(chan struct{}, 1)
	first.OnShow(func() { shown <- struct{}{} })
	second.OpenPath(dir1)
	second.frame()
	if len(shown) != 1 || second.srv.CurrentProjectDir() != dir2 {
		t.Fatalf("the project is open twice: %q, shown %d", second.srv.CurrentProjectDir(), len(shown))
	}
	<-shown
	first.srv.OpenWindow(filepath.Join(dir1, "main.typ"))
	if len(shown) != 1 || len(w.opened) != 0 {
		t.Fatal("a window is opened for an open project")
	}

	// Shortcuts and themes are changed in all windows, the visible panels are not.
	if err := first.srv.Keymap().Bind(keymap.ToggleConsole, keymap.Chord{Name: "U", Modifiers: key.ModShortcut}); err != nil {
		t.Fatal(err)
	}
	second.frame()
	second.press("U", key.ModShortcut)
	if !second.ConsoleVisible() || first.ConsoleVisible() {
		t.Fatal("the shortcut is not changed in the other window")
	}
	first.shortcut(keymap.ToggleSidebar)
	if first.SidebarVisible() || !second.SidebarVisible() {
		t.Fatal("the sidebar is hidden in the other window")
	}

	// The other window keeps working when one is closed, and can open its project.
	w.closeWindow(first)
	second.wait("the closed window", func() bool { return second.srv.ClaimProject(dir2) && !w.services.ShowProject(dir1) })
	second.typeText("Still here ")
	second.shortcut(keymap.Save)
	if content, _ := os.ReadFile(filepath.Join(dir2, "main.typ")); !strings.HasPrefix(string(content), "Still here ") {
		t.Fatalf("got content %.20q", content)
	}
	second.OpenPath(dir1)
	second.wait("the other project", func() bool { return second.srv.CurrentProjectDir() == dir1 })
}

// The windows are laid out at the same time.
func TestWindowsInParallel(t *testing.T) {
	w := newTestWindows(t)
	w.app.Open("")
	first := w.next()
	first.srv.OpenWindow("")
	second := w.next()

	var wg sync.WaitGroup
	for _, a := range []*appUI{first, second} {
		wg.Go(func() {
			for range 20 {
				a.Home().Invalidate()
				a.frame()
				a.shortcut(keymap.ToggleSidebar)
				a.shortcut(keymap.OpenSettings)
				a.shortcut(keymap.CloseTab)
			}
		})
	}
	wg.Wait()
}
