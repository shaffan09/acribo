package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"github.com/oligo/gioview/view"

	"looz.ws/typstify/keymap"
	"looz.ws/typstify/lsp"
	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/ui/assistant"
	"looz.ws/typstify/ui/editors"
	"looz.ws/typstify/ui/search"
	st "looz.ws/typstify/ui/settings"
)

var thesis = map[string]string{
	"main.typ":              "#set page(paper: \"a4\")\n#set text(size: 11pt)\n\n= Introduction\nIn this thesis we are going to measure light.\n\n== Motivation\nLight is *everywhere*, see @newton.\n\n#include \"chapters/methods.typ\"\n\n#bibliography(\"refs.bib\")\n",
	"chapters/methods.typ":  "= Methods\nWe use a prism and a detector.\n",
	"chapters/results.typ":  "= Results\nThe spectrum has seven colors.\n",
	"refs.bib":              "@book{newton, title={Opticks}, author={Isaac Newton}, year={1704}}\n",
	"figures/spectrum.csv":  "wavelength,intensity\n400,1\n",
	"template/template.typ": "#let project(body) = body\n",
}

func (a *appUI) currentID() view.ViewID {
	if cv := a.Home().CurrentView(); cv != nil {
		return cv.ID()
	}
	return view.ViewID{}
}

func (a *appUI) paletteIs(mode search.Mode) {
	a.t.Helper()
	if got, visible := a.PaletteMode(); !visible || got != mode {
		a.t.Fatalf("the palette has mode %q, visible %v, want mode %q", got, visible, mode)
	}
}

func (a *appUI) openFile(query string) {
	a.t.Helper()
	a.shortcut(keymap.SearchFiles)
	a.paletteIs(search.Files)
	a.typeText(query)
	count := len(a.Home().OpenedViews())
	a.wait("the file "+query, func() bool {
		if _, visible := a.PaletteMode(); visible {
			a.press(key.NameReturn, 0)
		}
		return len(a.Home().OpenedViews()) > count
	})
}

func TestShortcutsOpenPanels(t *testing.T) {
	a := newAppUI(t)
	if !a.SidebarVisible() {
		t.Fatal("the explorer is hidden at the first start")
	}
	for _, id := range []keymap.ID{keymap.ToggleExplorer, keymap.ToggleSidebar} {
		a.shortcut(id)
		if a.SidebarVisible() {
			t.Fatalf("%s did not hide the explorer", id)
		}
		a.shortcut(id)
		if !a.SidebarVisible() {
			t.Fatalf("%s did not show the explorer", id)
		}
	}

	// The same shortcut opens and closes the search.
	a.press("P", key.ModShortcut)
	a.paletteIs(search.Files)
	a.press("P", key.ModShortcut)
	if _, visible := a.PaletteMode(); visible {
		t.Fatal("Mod+P did not close the search")
	}
	// Mod+K is only the first key of other shortcuts.
	a.press("K", key.ModShortcut)
	a.advance(5 * time.Second)
	if _, visible := a.PaletteMode(); visible {
		t.Fatal("Mod+K opened the search")
	}
	a.shortcut(keymap.CommandPalette)
	a.paletteIs(search.Commands)
	a.shortcut(keymap.SearchText)
	a.paletteIs(search.Text)
	a.press(key.NameEscape, 0)
	if _, visible := a.PaletteMode(); visible {
		t.Fatal("Escape did not close the search")
	}

	a.shortcut(keymap.ToggleConsole)
	if !a.ConsoleVisible() {
		t.Fatal("the console is hidden")
	}
}

func TestAssistantPlaces(t *testing.T) {
	a := newAppUI(t)
	a.shortcut(keymap.ToggleAssistant)
	if !a.AssistantDocked() || a.srv.Settings().Layout().AssistantPlace != settings.PlaceRight {
		t.Fatal("the assistant is not docked at the right side")
	}
	a.Home().Run(keymap.AssistantLeft)
	a.frame()
	if !a.AssistantDocked() || a.srv.Settings().Layout().AssistantPlace != settings.PlaceLeft {
		t.Fatal("the assistant did not move to the left side")
	}
	a.Home().Run(keymap.AssistantTab)
	a.frame()
	if a.AssistantDocked() || a.currentID() != assistant.AgentChatViewID {
		t.Fatal("the assistant is not opened in a tab")
	}
	a.shortcut(keymap.ToggleAssistant)
	if a.AssistantVisible() || len(a.Home().OpenedViews()) != 0 {
		t.Fatal("the tab of the assistant is not closed")
	}
	a.shortcut(keymap.ToggleAssistant)
	a.Home().Run(keymap.AssistantRight)
	a.frame()
	if !a.AssistantDocked() || len(a.Home().OpenedViews()) != 0 {
		t.Fatal("the assistant did not move from the tab to the side")
	}
}

func TestMoveExplorer(t *testing.T) {
	a := newAppUI(t)
	a.shot("welcome")
	a.Home().Run(keymap.MoveExplorer)
	a.frame()
	if got := a.srv.Settings().Layout().ExplorerSide; got != settings.PlaceRight {
		t.Fatalf("the explorer is at %q", got)
	}
	a.shot("welcome-right")
	a.Home().Run(keymap.MoveExplorer)
	if got := a.srv.Settings().Layout().ExplorerSide; got != settings.PlaceLeft {
		t.Fatalf("the explorer is at %q", got)
	}
}

func TestRecordShortcut(t *testing.T) {
	a := newAppUI(t)
	km := a.srv.Keymap()
	a.Home().Run(keymap.OpenShortcuts)
	a.frame()
	if a.currentID() != st.SettingViewID {
		t.Fatal("the settings are not open")
	}
	a.shot("shortcuts")

	page := st.ShortcutsForTest(a.Home().CurrentView())
	page.Record(keymap.ToggleConsole, 0)
	a.frame()
	a.press("U", key.ModShortcut)
	a.advance(2 * time.Second) // no second key
	if got := km.Bindings(keymap.ToggleConsole); got[0].Name != "U" || a.ConsoleVisible() {
		t.Fatalf("got shortcuts %v", got)
	}
	a.press("U", key.ModShortcut)
	if !a.ConsoleVisible() {
		t.Fatal("the new shortcut has no effect")
	}

	// A used shortcut is recorded instead of executed, and has to be confirmed.
	page.Record(keymap.ToggleConsole, 0)
	a.frame()
	a.press("B", key.ModShortcut)
	a.press(key.NameReturn, 0)
	if !a.SidebarVisible() || len(page.Conflicts()) != 1 {
		t.Fatalf("got conflicts %v", page.Conflicts())
	}
	a.press(key.NameReturn, 0)
	if got := km.Bindings(keymap.ToggleConsole); got[0].Name != "B" {
		t.Fatalf("got shortcuts %v", got)
	}
	a.press("B", key.ModShortcut)
	if a.ConsoleVisible() || !a.SidebarVisible() {
		t.Fatal("the replaced shortcut is still used by the sidebar")
	}

	// Escape keeps the shortcut.
	page.Record(keymap.Export, 0)
	a.frame()
	a.shot("shortcuts-record")
	a.press("B", key.ModShortcut)
	a.advance(2 * time.Second)
	a.shot("shortcuts-conflict")
	a.press(key.NameEscape, 0)
	if got := km.Bindings(keymap.Export); got[0].Name != "E" {
		t.Fatalf("got shortcuts %v", got)
	}
}

func TestOpenAndSwitchFiles(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(thesis)
	a.openFile("methods")
	a.openFile("main.typ")
	if a.currentID() != editors.TypstEditorViewID {
		t.Fatalf("got view %v", a.currentID())
	}
	a.shot("editor")
	a.press("P", key.ModShortcut)
	a.shot("search")
	a.press("P", key.ModShortcut)

	a.shortcut(keymap.PrevTab)
	if got := a.Home().CurrentViewIndex(); got != 0 {
		t.Fatalf("got tab %d", got)
	}
	a.shortcut(keymap.NextTab)
	if got := a.Home().CurrentViewIndex(); got != 1 {
		t.Fatalf("got tab %d", got)
	}

	// The editor has the focus after the search is closed.
	a.typeText("Hello ")
	a.shortcut(keymap.Save)
	a.wait("the saved file", func() bool {
		content, _ := os.ReadFile(filepath.Join(dir, "main.typ"))
		return strings.Contains(string(content), "Hello ")
	})

	a.shortcut(keymap.SearchText)
	a.typeText("seven colors")
	a.wait("the found text", func() bool {
		if _, visible := a.PaletteMode(); visible {
			a.press(key.NameReturn, 0)
		}
		return len(a.Home().OpenedViews()) == 3
	})

	a.shortcut(keymap.CloseTab)
	if got := len(a.Home().OpenedViews()); got != 2 {
		t.Fatalf("got %d tabs", got)
	}
}

// A file opened together with its folder is known before the language server is ready.
func TestCompileFileOpenedFirst(t *testing.T) {
	a := newAppUI(t)
	if _, err := exec.LookPath("tinymist"); err != nil {
		t.Skip("tinymist is not installed")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "main.typ")
	if err := os.WriteFile(file, []byte("= Title\n#pagebreak()\nEnd"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.OpenPath(file)
	a.wait("the editor", func() bool { return a.currentID() == editors.TypstEditorViewID })
	client := lsp.GetLspClient(dir, a.srv.Settings())
	a.wait("the compiled document", func() bool {
		status := client.CompileStatus()
		return status != nil && status.PageCount == 2
	})
}

func TestChat(t *testing.T) {
	a := newAppUI(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	conf := a.srv.Settings().AcpAgent()
	conf.AgentName, conf.Cmd, conf.Env = "Fake Agent", exe, fakeAgentEnv+"=1"
	if err := conf.Save(); err != nil {
		t.Fatal(err)
	}
	a.openProject(thesis)
	a.openFile("main.typ")
	a.shortcut(keymap.ToggleAssistant)
	a.wait("the agent", a.HasChat)
	a.shot("chat-empty")

	a.typeText("Please ask before you shorten the introduction")
	a.press(key.NameReturn, 0)
	a.wait("the permission request", a.HasPermission)
	a.shot("chat-permission")
	a.AnswerPermission("allow")
	a.wait("the answer", func() bool { return !a.AssistantRunning() })
	a.shot("chat")

	for _, theme := range []string{"Default Dark"} {
		general := a.srv.Settings().General()
		general.Theme = theme
		if err := general.Save(); err != nil {
			t.Fatal(err)
		}
		a.wait("the theme", func() bool { return a.IsDark() })
		a.shot("chat-dark")
		a.shortcut(keymap.CommandPalette)
		a.shot("commands-dark")
		a.press(key.NameEscape, 0)
		a.Home().Run(keymap.OpenSettings)
		a.frame()
		a.shot("settings-dark")
	}
	a.Home().Run(keymap.AssistantTab)
	a.frame()
	if !a.HasChat() {
		t.Fatal("the conversation is lost after moving the assistant")
	}
	a.shot("chat-tab-dark")
}
