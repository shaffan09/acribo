package tests

import (
	"context"
	"errors"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"

	"acribo/keymap"
	"acribo/lsp"
	"acribo/service/settings"
	"acribo/toolchain"
	"acribo/ui/dialog"
	"acribo/ui/editors"
	"acribo/ui/tour"
)

// settleTime is longer than the animation of a dialog.
const settleTime = time.Second

// hideTools simulates a computer without any of the components. It returns the paths of the
// real ones.
func hideTools(t *testing.T) map[toolchain.ID]string {
	t.Helper()
	found := map[toolchain.ID]string{}
	for _, c := range toolchain.Components() {
		if path, err := exec.LookPath(c.ExeName()); err == nil {
			found[c.ID] = path
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("AppData", home)
	t.Setenv("PATH", t.TempDir())
	return found
}

func (a *appUI) setTour(state string) {
	a.t.Helper()
	onboarding := a.srv.Settings().Onboarding()
	onboarding.Tour = state
	if err := onboarding.Save(); err != nil {
		a.t.Fatal(err)
	}
}

func (a *appUI) tourIs(want tour.Target) image.Rectangle {
	a.t.Helper()
	target, area, visible := a.TourTarget()
	if !visible || target != want {
		a.t.Fatalf("the tour explains %v, visible %v, want %v", target, visible, want)
	}
	if want != tour.Window && (area.Empty() || !area.In(image.Rectangle{Max: a.size})) {
		a.t.Fatalf("the area %v of %v is not in the window", area, want)
	}
	return area
}

func (a *appUI) setup() dialog.SetupForTest {
	a.t.Helper()
	modal := a.Modal()
	if modal == nil || modal.ID() != dialog.SetupDialogViewID {
		a.t.Fatal("the dialog to install components is not open")
	}
	return dialog.NewSetupForTest(modal)
}

func TestSetupDialog(t *testing.T) {
	hideTools(t)
	a := newAppUI(t)
	a.setTour(settings.TourPending)

	started := make(chan struct{}, 10)
	results := map[toolchain.ID]chan error{toolchain.Typst: make(chan error), toolchain.Tinymist: make(chan error)}
	a.srv.Installer().SetInstallForTest(func(ctx context.Context, id toolchain.ID, onProgress func(float32)) error {
		onProgress(0.4)
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-results[id]:
			if err != nil {
				return err
			}
		}
		path := toolchain.Get(id).InstalledPath()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, nil, 0o755)
	})

	a.StartOnboarding()
	a.frame()
	a.advance(settleTime)
	setup := a.setup()
	if _, _, visible := a.TourTarget(); visible {
		t.Fatal("the tour is shown together with the dialog")
	}
	for _, c := range toolchain.Components() {
		if c.OnDemand {
			continue
		}
		if _, available := c.Asset(); setup.Found(c.ID) || setup.Selected(c.ID) != available {
			t.Errorf("%s: found %v, selected %v", c.Name, setup.Found(c.ID), setup.Selected(c.ID))
		}
	}
	a.shot("setup")

	setup.Select(toolchain.Harper, false)
	setup.Install()
	a.wait("the downloads", func() bool { return len(started) == 2 })
	if setup.Running(toolchain.Harper) || !setup.Running(toolchain.Typst) || !setup.Running(toolchain.Tinymist) {
		t.Fatal("the wrong components are installed")
	}
	a.shot("setup-running")

	results[toolchain.Typst] <- nil
	results[toolchain.Tinymist] <- errors.New("download: no connection")
	a.wait("the results", func() bool { return !setup.Running(toolchain.Typst) && !setup.Running(toolchain.Tinymist) })
	if !setup.Found(toolchain.Typst) || setup.Found(toolchain.Tinymist) {
		t.Fatal("the state of the components is wrong")
	}
	a.shot("setup-failed")

	// Try again, and cancel.
	setup.Install()
	a.wait("the download", func() bool { return len(started) == 3 && setup.Running(toolchain.Tinymist) })
	setup.Cancel(toolchain.Tinymist)
	a.wait("the cancellation", func() bool { return !setup.Running(toolchain.Tinymist) })
	if err := a.srv.Installer().State(toolchain.Tinymist).Err; err != nil {
		t.Fatalf("got error %v after canceling", err)
	}

	// The tour follows after the dialog.
	setup.Close()
	a.wait("the tour", func() bool { _, _, visible := a.TourTarget(); return visible && a.Modal() == nil })
}

func TestNeedsSetup(t *testing.T) {
	hideTools(t)
	a := newAppUI(t)
	install := func(id toolchain.ID) {
		path := toolchain.Get(id).InstalledPath()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	install(toolchain.Typst)
	if !dialog.NeedsSetup(a.srv) {
		t.Error("a required component is missing")
	}
	install(toolchain.Tinymist)
	if _, available := toolchain.Get(toolchain.Harper).Asset(); dialog.NeedsSetup(a.srv) != available {
		t.Error("the grammar checker is not offered")
	}

	// It is offered only once.
	a.Home().Run(keymap.InstallComponents)
	a.frame()
	a.setup()
	if dialog.NeedsSetup(a.srv) {
		t.Error("the grammar checker is offered again")
	}
	if err := os.Remove(toolchain.Get(toolchain.Typst).InstalledPath()); err != nil {
		t.Fatal(err)
	}
	if !dialog.NeedsSetup(a.srv) {
		t.Error("a missing required component is not offered again")
	}
}

// A project can be opened without the language server, which is used once it is installed.
func TestInstallTinymistWithOpenProject(t *testing.T) {
	real := hideTools(t)
	a := newAppUI(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "main.typ")
	if err := os.WriteFile(file, []byte("= Title\n#pagebreak()\nEnd"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.OpenPath(file)
	a.wait("the editor", func() bool { return a.currentID() == editors.TypstEditorViewID })
	a.typeText("Hello ")
	a.shot("without-tinymist")
	client := lsp.GetLspClient(dir, a.srv.Settings())
	if client == nil || client.IsReady() {
		t.Fatalf("got client %v", client)
	}

	if real[toolchain.Tinymist] == "" || runtime.GOOS == "windows" {
		t.Skip("tinymist is not installed")
	}
	a.srv.Installer().SetInstallForTest(func(_ context.Context, id toolchain.ID, _ func(float32)) error {
		path := toolchain.Get(id).InstalledPath()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.Symlink(real[id], path)
	})
	a.srv.Installer().Install(toolchain.Tinymist)
	a.wait("the compiled document", func() bool {
		status := client.CompileStatus()
		return status != nil && status.PageCount == 2
	})
	a.wait("the preview server", func() bool { return a.srv.PreviewService().Address() != "" })
	if lsp.GetLspClient(dir, a.srv.Settings()) != client {
		t.Error("the client is replaced")
	}
}

func TestTour(t *testing.T) {
	if _, err := exec.LookPath("tinymist"); err != nil {
		t.Skip("tinymist is not installed")
	}
	a := newAppUI(t)
	a.setTour(settings.TourPending)
	onboarding := a.srv.Settings().Onboarding()
	onboarding.HarperOffered = "true"
	if err := onboarding.Save(); err != nil {
		t.Fatal(err)
	}
	if dialog.NeedsSetup(a.srv) {
		t.Skip("typst is not installed")
	}

	a.StartOnboarding()
	a.wait("the sample", func() bool { return a.currentID() == editors.TypstEditorViewID })
	a.tourIs(tour.Window)
	sample := filepath.Join(a.srv.CurrentProjectDir(), "welcome.typ")
	before, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}

	preview := tour.Preview
	if runtime.GOOS == "linux" {
		preview = tour.PreviewButton
	}
	targets := []tour.Target{tour.Window, tour.Sidebar, tour.Editor, tour.EditorHeader, preview, tour.SearchButton, tour.Actions, tour.SettingsButton}
	names := []string{"window", "sidebar", "editor", "header", "preview", "search", "actions", "settings"}
	for i, target := range targets {
		area := a.tourIs(target)
		if got := a.PreviewVisible(); got != (target == tour.Preview) {
			t.Errorf("step %d: the preview is visible: %v", i, got)
		}
		if target != tour.Editor && a.TourCovers(area) {
			t.Errorf("step %d: the card covers the target", i)
		}
		a.shot("tour-" + names[i])

		// Nothing below the overlay is usable.
		a.shortcut(keymap.SearchFiles)
		a.typeText("x")
		a.click(float32(area.Min.X+area.Max.X)/2, float32(area.Min.Y+area.Max.Y)/2)
		if _, visible := a.PaletteMode(); visible || a.Modal() != nil {
			t.Fatalf("step %d: a shortcut was executed", i)
		}
		a.tourIs(target)

		if i == len(targets)-1 {
			break
		}
		a.press(key.NameReturn, 0)
		a.tourIs(targets[i+1])
		a.press(key.NameLeftArrow, 0)
		a.tourIs(target)
		a.press(key.NameRightArrow, 0)
	}
	if got := a.srv.Settings().Onboarding().Tour; got != settings.TourPending {
		t.Errorf("the tour is %q before it is finished", got)
	}
	a.press(key.NameReturn, 0)
	if _, _, visible := a.TourTarget(); visible || a.srv.Settings().Onboarding().Tour != settings.TourDone {
		t.Fatal("the tour is not finished")
	}

	// The sample can be edited now, and is not reset by another tour.
	if after, _ := os.ReadFile(sample); string(after) != string(before) {
		t.Fatal("the sample was changed in the tour")
	}
	a.typeText("Mine ")
	a.shortcut(keymap.Save)
	a.shortcut(keymap.CloseProject)
	a.press("F", 0)
	a.wait("the closed project", func() bool { return a.srv.CurrentProjectDir() == "" })
	a.Home().Run(keymap.ShowTour)
	a.wait("the sample", func() bool { return a.currentID() == editors.TypstEditorViewID })
	if content, _ := os.ReadFile(sample); !strings.Contains(string(content), "Mine ") {
		t.Fatal("the changes of the sample are lost")
	}
	a.press(key.NameEscape, 0)
	if _, _, visible := a.TourTarget(); visible {
		t.Fatal("Escape did not end the tour")
	}

	// It is not shown again at the next start.
	a.StartOnboarding()
	a.frame()
	if _, _, visible := a.TourTarget(); visible || a.Modal() != nil {
		t.Fatal("the tour is shown twice")
	}
}

// Without an editor, the steps about it are left out. The areas follow the explorer.
func TestTourInOpenProject(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(thesis)
	a.Home().Run(keymap.MoveExplorer)
	a.Home().Run(keymap.ShowTour)
	a.frame()
	if a.srv.CurrentProjectDir() != dir {
		t.Fatal("the project is replaced by the sample")
	}
	a.press(key.NameReturn, 0)
	if area := a.tourIs(tour.Sidebar); area.Max.X != a.size.X || area.Min.X == 0 {
		t.Errorf("got area %v for the explorer at the right", area)
	}
	a.shot("tour-right")
	a.press(key.NameReturn, 0)
	if target, _, _ := a.TourTarget(); target != tour.Preview && target != tour.PreviewButton {
		t.Fatalf("got target %v without an editor", target)
	}
	a.press(key.NameEscape, 0)
	a.openFile("main.typ")
	a.setTheme("Default Dark")
	a.Home().Run(keymap.ShowTour)
	for range 4 {
		a.press(key.NameReturn, 0)
	}
	a.shot("tour-dark")
}

// Without the language server, the button is explained instead of an empty preview.
func TestTourWithoutTools(t *testing.T) {
	hideTools(t)
	a := newAppUI(t)
	a.Home().Run(keymap.ShowTour)
	a.wait("the sample", func() bool { return a.currentID() == editors.TypstEditorViewID })
	for range 4 {
		a.press(key.NameReturn, 0)
	}
	a.tourIs(tour.PreviewButton)
	a.shot("tour-preview-button")
}
