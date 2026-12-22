package preview

/*
#cgo darwin CFLAGS: -x objective-c
#cgo darwin LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

static void focusContentView() {
	for (NSWindow *window in [NSApp windows]) {
		NSView *content = window.contentView;
		NSResponder *current = window.firstResponder;
		// Only take the focus from a view inside of the content view, i.e. the webview.
		if (current != content && [current isKindOfClass:[NSView class]] && [(NSView *)current isDescendantOf:content]) {
			[window makeFirstResponder:content];
		}
	}
}
*/
import "C"

// FocusWindow moves the keyboard focus from the webview back to the window. It must be
// called from the thread of the window.
func FocusWindow() {
	C.focusContentView()
}
