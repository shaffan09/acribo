package ui

import (
	"image"

	"gioui.org/widget"
	"github.com/coder/acp-go-sdk"
	"github.com/oligo/gioview/view"

	"acribo/service"
	"acribo/ui/changes"
	"acribo/ui/notes"
	"acribo/ui/problems"
	"acribo/ui/references"
	"acribo/ui/search"
	"acribo/ui/tour"
)

// UIForTest runs the content of the window without a window. It exposes internals to the
// tests in the tests directory, and must not be used by other code.
type UIForTest struct{ *UI }

func NewUIForTest(srv *service.ServiceFacade) *UIForTest {
	ui := NewUI(srv, false)
	ui.registerViews()
	return &UIForTest{ui}
}

// NewAppForTest calls run in a goroutine for each new window. The window is closed when run
// returns.
func NewAppForTest(services *service.Application, run func(ui *UIForTest)) *App {
	return newApp(services, func(ui *UI) {
		run(&UIForTest{ui})
		ui.close()
	})
}

func (ui *UIForTest) Service() *service.ServiceFacade { return ui.srv }

// OnShow sets a function which is called when the window should be brought to the front.
func (ui *UIForTest) OnShow(f func()) { ui.onShow = f }

func (ui *UIForTest) Home() *HomeView { return ui.vm }

// LayoutForTest is like Layout, but does not hide a panic.
func (ui *UIForTest) LayoutForTest(gtx C) D {
	frameMu.Lock()
	defer frameMu.Unlock()
	return ui.vm.Layout(gtx, ui.theme, &widget.Decorations{}, "")
}

func (ui *UIForTest) SidebarVisible() bool   { return ui.vm.sidebarVisible() }
func (ui *UIForTest) AssistantVisible() bool { return ui.vm.assistantVisible() }
func (ui *UIForTest) AssistantDocked() bool  { return ui.vm.assistantDocked() }
func (ui *UIForTest) AssistantRunning() bool { return ui.vm.assistant.Running() }
func (ui *UIForTest) ConsoleVisible() bool {
	return ui.vm.consolePanel.ShowConsole && !ui.vm.showProblems
}

func (ui *UIForTest) ProblemsVisible() bool {
	return ui.vm.consolePanel.ShowConsole && ui.vm.showProblems
}
func (ui *UIForTest) Problems() *problems.Panel { return ui.vm.problems }

// PaletteMode returns the mode of the search palette if it is visible.
func (ui *UIForTest) PaletteMode() (search.Mode, bool) {
	return ui.vm.palette.Mode(), ui.vm.palette.IsVisible()
}

// PaletteText returns the text in the search palette.
func (ui *UIForTest) PaletteText() string { return ui.vm.palette.TextForTest() }

func (ui *UIForTest) OpenPath(path string) { ui.vm.sidebar.Explorer().OpenPath(path) }

func (ui *UIForTest) HasChat() bool { return ui.vm.assistant.ChatForTest() != nil }

func (ui *UIForTest) HasPermission() bool {
	return ui.HasChat() && ui.vm.assistant.ChatForTest().HasPermissionForTest()
}

func (ui *UIForTest) AnswerPermission(id acp.PermissionOptionId) {
	ui.vm.assistant.ChatForTest().AnswerPermissionForTest(id)
}

// IsDark reports whether a dark theme is used.
func (ui *UIForTest) IsDark() bool { return ui.theme.Bg.R < 128 }

// StartOnboarding does what is done in the first window of the application.
func (ui *UIForTest) StartOnboarding() { ui.vm.startOnboarding() }

// Modal returns the topmost dialog, or nil.
func (ui *UIForTest) Modal() view.View {
	var top view.View
	for modal := range ui.vm.ModalViews() {
		top = modal.View
	}
	return top
}

// TourTarget returns the part of the window which is explained, and its area.
func (ui *UIForTest) TourTarget() (target tour.Target, area image.Rectangle, visible bool) {
	return ui.vm.tour.Target(), ui.vm.areas[ui.vm.tour.Target()], ui.vm.tour.IsVisible()
}

// TourCovers reports whether the card of the tour is above of the area.
func (ui *UIForTest) TourCovers(area image.Rectangle) bool { return ui.vm.tour.Covers(area) }

func (ui *UIForTest) PreviewVisible() bool {
	return ui.vm.previewer.IsVisible() && !ui.vm.hidesPreview()
}

// References returns the section of the sidebar with the references.
func (ui *UIForTest) References() *references.Panel { return ui.vm.sidebar.References() }

func (ui *UIForTest) Changes() *changes.Panel { return ui.vm.sidebar.Changes() }

func (ui *UIForTest) Notes() *notes.Panel { return ui.vm.sidebar.Notes() }
