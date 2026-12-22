package ui

import (
	"gioui.org/widget"
	"github.com/coder/acp-go-sdk"

	"looz.ws/typstify/service"
	"looz.ws/typstify/ui/search"
)

// UIForTest runs the content of the window without a window. It exposes internals to the
// tests in the tests directory, and must not be used by other code.
type UIForTest struct{ *UI }

func NewUIForTest(srv *service.ServiceFacade) *UIForTest {
	ui := NewUI(srv, false)
	ui.registerViews()
	return &UIForTest{ui}
}

func (ui *UIForTest) Home() *HomeView { return ui.vm }

// LayoutForTest is like Layout, but does not hide a panic.
func (ui *UIForTest) LayoutForTest(gtx C) D {
	return ui.vm.Layout(gtx, ui.theme, &widget.Decorations{}, "")
}

func (ui *UIForTest) SidebarVisible() bool   { return ui.vm.sidebarVisible() }
func (ui *UIForTest) AssistantVisible() bool { return ui.vm.assistantVisible() }
func (ui *UIForTest) AssistantDocked() bool  { return ui.vm.assistantDocked() }
func (ui *UIForTest) AssistantRunning() bool { return ui.vm.assistant.Running() }
func (ui *UIForTest) ConsoleVisible() bool   { return ui.vm.consolePanel.ShowConsole }

// PaletteMode returns the mode of the search palette if it is visible.
func (ui *UIForTest) PaletteMode() (search.Mode, bool) {
	return ui.vm.palette.Mode(), ui.vm.palette.IsVisible()
}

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
