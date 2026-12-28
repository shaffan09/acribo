package ui

import (
	"errors"
	"log"
	"slices"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/service/bus"
	"acribo/service/settings"
	"acribo/typst/markup"
	"acribo/ui/assistant"
	"acribo/ui/dialog"
	"acribo/ui/editors"
	"acribo/ui/history"
	"acribo/ui/navpanel"
	"acribo/ui/pkgmgmt"
	"acribo/ui/references"
	"acribo/ui/search"
	st "acribo/ui/settings"
	"acribo/ui/statusbar"
	"acribo/utils"
	"gioui.org/io/system"
	"github.com/oligo/gioview/view"
)

// Run executes a command of the global scope.
func (hv *HomeView) Run(id keymap.ID) {
	switch id {
	case keymap.SearchFiles:
		hv.togglePalette(search.Files)
	case keymap.SearchText:
		hv.togglePalette(search.Text)
	case keymap.ReplaceInProject:
		hv.request(view.Intent{Target: search.ReplaceViewID})
	case keymap.CommandPalette:
		hv.togglePalette(search.Commands)

	case keymap.OpenPath:
		hv.choosePath(func(path string) { hv.sidebar.Explorer().OpenPath(path) })
	case keymap.OpenPathInNewWindow:
		hv.choosePath(hv.srv.OpenWindow)
	case keymap.NewWindow:
		hv.srv.OpenWindow("")
	case keymap.CloseWindow:
		// This waits for the main thread, which may be waiting for this frame.
		go hv.window.Perform(system.ActionClose)
	case keymap.CloseProject:
		hv.closeProject()
	case keymap.NewFile:
		if hv.srv.CurrentProjectDir() == "" {
			// A file belongs to a project.
			hv.Run(keymap.OpenPath)
			return
		}
		hv.showSidebar(navpanel.ExplorerSection)
		hv.sidebar.Explorer().NewFile()
	case keymap.NewProject:
		hv.request(view.Intent{Target: dialog.CreateProjectDialogViewID, ShowAsModal: true})
	case keymap.CloseTab:
		if len(hv.OpenedViews()) > 0 {
			navpanel.CloseTab(hv, hv.CurrentViewIndex())
			hv.focusEditor = true
		}
	case keymap.NextTab:
		hv.cycleTab(1)
	case keymap.PrevTab:
		hv.cycleTab(-1)
	case keymap.Export:
		if hv.srv.CurrentProjectDir() != "" {
			hv.request(view.Intent{Target: dialog.ExportDialogViewID, ShowAsModal: true})
		}
	case keymap.Import:
		hv.request(view.Intent{Target: dialog.ImportDialogViewID, ShowAsModal: true})

	case keymap.ShowHistory:
		if nav, ok := hv.CurrentView().(sourceNavigator); ok {
			hv.request(history.Intent(nav.File()))
		}

	case keymap.ToggleExplorer:
		hv.toggleSection(navpanel.ExplorerSection)
	case keymap.ToggleOutline:
		hv.toggleSection(navpanel.OutlineSection)
	case keymap.ToggleReferences:
		hv.toggleSection(navpanel.ReferencesSection)
	case keymap.ToggleChanges:
		hv.toggleSection(navpanel.ChangesSection)
	case keymap.ToggleComments:
		hv.toggleSection(navpanel.NotesSection)
	case keymap.AddComment:
		if editor := hv.document(); editor != nil {
			editor.AddNote()
		}
	case keymap.InsertCitation:
		if editor := hv.document(); editor != nil {
			editor.Cite()
		}
	case keymap.AddReference:
		hv.addReference("")
	case keymap.ToggleSidebar:
		hv.setSidebarVisible(!hv.sidebarVisible())
	case keymap.ToggleAssistant:
		hv.toggleAssistant()
	case keymap.TogglePreview:
		if hv.srv.CurrentProjectDir() != "" {
			hv.previewer.Toggle()
		}
	case keymap.ToggleVisual:
		if vw, ok := hv.CurrentView().(visualToggler); ok {
			vw.ToggleVisual()
		}
	case keymap.ToggleConsole:
		hv.toggleBottomPanel(false)
	case keymap.ToggleProblems:
		hv.toggleBottomPanel(true)
	case keymap.ShowWords:
		if editor := hv.document(); editor != nil {
			editor.ShowWords()
		}
	case keymap.OpenPackages:
		hv.request(view.Intent{Target: pkgmgmt.PkgListViewID})
	case keymap.OpenSettings:
		hv.request(st.Intent(st.GeneralTab))
	case keymap.OpenShortcuts:
		hv.request(st.Intent(st.ShortcutsTab))

	case keymap.MoveExplorer:
		hv.saveLayout(func(l *settings.LayoutSettings) {
			if l.ExplorerSide == settings.PlaceRight {
				l.ExplorerSide = settings.PlaceLeft
			} else {
				l.ExplorerSide = settings.PlaceRight
			}
		})
	case keymap.AssistantLeft:
		hv.moveAssistant(settings.PlaceLeft)
	case keymap.AssistantRight:
		hv.moveAssistant(settings.PlaceRight)
	case keymap.AssistantTab:
		hv.moveAssistant(settings.PlaceTab)
	case keymap.NewChat:
		hv.showAssistant()
		hv.assistant.NewChat()

	case keymap.ShowTour:
		hv.startTour()
	case keymap.InstallComponents:
		hv.showSetup()
	}
	hv.Invalidate()
}

func (hv *HomeView) request(intent view.Intent) {
	if err := hv.RequestSwitch(intent); err != nil {
		log.Printf("open view %v failed: %v", intent.Target, err)
	}
}

func (hv *HomeView) togglePalette(mode search.Mode) {
	if hv.palette.IsVisible() && hv.palette.Mode() == mode {
		hv.closePalette()
		return
	}
	hv.palette.Open(mode)
}

func (hv *HomeView) closePalette() {
	hv.palette.Close()
	hv.focusEditor = true
}

// closeProject closes the project with all its files, and shows the welcome page.
func (hv *HomeView) closeProject() {
	hv.previewer.Hide()
	hv.sidebar.Explorer().CloseProject()
}

// choosePath asks for a file or a folder and opens it.
func (hv *HomeView) choosePath(open func(path string)) {
	if !dialog.StartChoosing(&hv.choosing) {
		return
	}
	dir := hv.srv.CurrentProjectDir()
	go func() {
		defer hv.choosing.Store(false)
		path, err := dialog.ChooseOpenPath(hv.srv, dir)
		if err != nil {
			log.Println("failed to choose a path: ", err)
			return
		}
		if path != "" {
			hv.queue.Post(func() { open(path) })
		}
	}()
}

func (hv *HomeView) cycleTab(delta int) {
	if count := len(hv.OpenedViews()); count > 1 {
		hv.SwitchTab((hv.CurrentViewIndex() + delta + count) % count)
		hv.focusEditor = true
	}
}

func (hv *HomeView) layoutSettings() *settings.LayoutSettings { return hv.srv.Settings().Layout() }

func (hv *HomeView) saveLayout(change func(l *settings.LayoutSettings)) {
	l := hv.layoutSettings()
	change(l)
	if err := l.Save(); err != nil {
		log.Println("save layout failed: ", err)
	}
}

func (hv *HomeView) sidebarVisible() bool { return !hv.hideSidebar }

func (hv *HomeView) setSidebarVisible(visible bool) {
	if visible == hv.sidebarVisible() {
		return
	}
	hv.hideSidebar = !visible
	hv.saveLayout(func(l *settings.LayoutSettings) {
		l.HideSidebar = "true"
		if visible {
			l.HideSidebar = "false"
		}
	})
	if !visible {
		hv.focusEditor = true
	}
}

func (hv *HomeView) showSidebar(section navpanel.Section) {
	hv.sidebar.Show(section)
	hv.setSidebarVisible(true)
}

func (hv *HomeView) toggleSection(section navpanel.Section) {
	if hv.sidebarVisible() && hv.sidebar.Current() == section {
		hv.setSidebarVisible(false)
		return
	}
	hv.showSidebar(section)
	if section == navpanel.ExplorerSection {
		hv.sidebar.Explorer().Focus()
	} else if section == navpanel.ReferencesSection {
		hv.sidebar.References().Focus()
	} else if section == navpanel.ChangesSection {
		hv.sidebar.Changes().Focus()
	}
}

// document shows the Typst document which is edited, or was edited last, and returns its
// editor. It returns nil if there is none.
func (hv *HomeView) document() *editors.TypstEditor {
	if editor, ok := hv.CurrentView().(*editors.TypstEditor); ok {
		return editor
	}
	if file := hv.srv.References().ActiveDocument(); file != "" {
		editor, _ := hv.navigateTo(file).(*editors.TypstEditor)
		return editor
	}
	return nil
}

// addReference opens the dialog for a new reference.
func (hv *HomeView) addReference(key string) {
	if hv.srv.CurrentProjectDir() == "" && hv.srv.References().ActiveDocument() == "" {
		return // There is no place for the bibliography.
	}
	hv.request(references.AddIntent(references.AddOptions{Key: key}))
}

// cite inserts a citation at the caret of the document.
func (hv *HomeView) cite(key string) {
	err := errors.New(i18n.Translate("Open a Typst document first."))
	if editor := hv.document(); editor != nil {
		err = editor.InsertCitations([]markup.Citation{{Key: key}})
	}
	if err != nil {
		hv.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: err.Error(), Level: 2})
	}
}

// openReference shows an offset of a bibliography or a document.
func (hv *HomeView) openReference(file string, offset int) {
	hv.focusEditor = true
	if nav := hv.navigateTo(file); nav != nil {
		nav.GoTo(func(text string) (line, col int) { return utils.LineAt([]rune(text), offset) })
	}
}

// assistantTab returns the index of the tab of the assistant, or -1.
func (hv *HomeView) assistantTab() int {
	return slices.IndexFunc(hv.OpenedViews(), func(v view.View) bool {
		return v != nil && v.ID() == assistant.AgentChatViewID
	})
}

// assistantDocked reports whether the assistant is visible at a side.
func (hv *HomeView) assistantDocked() bool {
	return hv.assistantOpen && hv.layoutSettings().AssistantPlace != settings.PlaceTab
}

func (hv *HomeView) assistantVisible() bool {
	if hv.layoutSettings().AssistantPlace == settings.PlaceTab {
		tab := hv.assistantTab()
		return tab >= 0 && tab == hv.CurrentViewIndex()
	}
	return hv.assistantOpen
}

func (hv *HomeView) showAssistant() {
	if hv.layoutSettings().AssistantPlace == settings.PlaceTab {
		hv.request(view.Intent{Target: assistant.AgentChatViewID, RequireNew: true})
	} else {
		hv.assistantOpen = true
	}
	hv.assistant.Focus()
}

func (hv *HomeView) toggleAssistant() {
	if !hv.assistantVisible() {
		hv.showAssistant()
		return
	}
	hv.assistantOpen = false
	if tab := hv.assistantTab(); tab >= 0 {
		navpanel.CloseTab(hv, tab)
	}
	hv.focusEditor = true
}

// moveAssistant shows the assistant at another place.
func (hv *HomeView) moveAssistant(place string) {
	if place != hv.layoutSettings().AssistantPlace {
		hv.saveLayout(func(l *settings.LayoutSettings) { l.AssistantPlace = place })
	}
	if tab := hv.assistantTab(); tab >= 0 && place != settings.PlaceTab {
		navpanel.CloseTab(hv, tab)
	}
	hv.assistantOpen = place != settings.PlaceTab
	hv.showAssistant()
}
