package preview

import "golang.org/x/sys/windows"

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	getActiveWindow = user32.NewProc("GetActiveWindow")
	setFocus        = user32.NewProc("SetFocus")
)

// FocusWindow moves the keyboard focus from the webview back to the window. It must be
// called from the thread of the window.
func FocusWindow() {
	if hwnd, _, _ := getActiveWindow.Call(); hwnd != 0 {
		setFocus.Call(hwnd)
	}
}
