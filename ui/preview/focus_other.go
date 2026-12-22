//go:build !darwin && !windows

package preview

// FocusWindow is not needed, as there is no webview.
func FocusWindow() {}
