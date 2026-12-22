package dialog

/*
#cgo darwin CFLAGS: -x objective-c
#cgo darwin LDFLAGS: -framework Cocoa
#include <stdlib.h>
#include <string.h>
#import <Cocoa/Cocoa.h>

// chooseOpenPath shows the open panel of the system and waits until it is closed. It must
// not be called from the main thread.
static char *chooseOpenPath(const char *dir) {
	__block char *result = NULL;
	NSString *start = [[NSString alloc] initWithUTF8String:dir];
	dispatch_semaphore_t done = dispatch_semaphore_create(0);

	dispatch_async(dispatch_get_main_queue(), ^{
		NSOpenPanel *panel = [NSOpenPanel openPanel];
		panel.canChooseFiles = YES;
		panel.canChooseDirectories = YES;
		panel.canCreateDirectories = YES;
		panel.allowsMultipleSelection = NO;
		if (start.length > 0) {
			panel.directoryURL = [NSURL fileURLWithPath:start isDirectory:YES];
		}

		void (^finish)(NSModalResponse) = ^(NSModalResponse response) {
			if (response == NSModalResponseOK && panel.URL != nil) {
				result = strdup(panel.URL.fileSystemRepresentation);
			}
			dispatch_semaphore_signal(done);
		};
		NSWindow *window = [NSApp keyWindow] ?: [NSApp mainWindow];
		if (window != nil) {
			[panel beginSheetModalForWindow:window completionHandler:finish];
		} else {
			finish([panel runModal]);
		}
	});

	dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
	dispatch_release(done);
	[start release];
	return result;
}
*/
import "C"

import (
	"unsafe"

	"looz.ws/typstify/service"
)

// ChooseOpenPath lets the user select a file or a folder, starting in dir. It returns an
// empty string if the user cancels. It blocks, so it must be called in a goroutine.
func ChooseOpenPath(_ *service.ServiceFacade, dir string) (string, error) {
	start := C.CString(dir)
	defer C.free(unsafe.Pointer(start))

	path := C.chooseOpenPath(start)
	if path == nil {
		return "", nil
	}
	defer C.free(unsafe.Pointer(path))
	return C.GoString(path), nil
}
