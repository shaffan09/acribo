package ui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>

// Gio reports keys pressed with Command only if macOS passes them to doCommandBySelector.
// Current versions don't do that for a character with Command and Option or Control, e.g.
// Cmd+Option+E, so these keys would be lost.

static void (*gioKeyDown)(id, SEL, NSEvent *);
static void (*gioCommand)(id, SEL, SEL);
static BOOL reported;

static void onCommand(id view, SEL cmd, SEL action) {
	reported = YES;
	gioCommand(view, cmd, action);
}

static BOOL mayBeLost(NSEvent *event) {
	NSEventModifierFlags mods = event.modifierFlags;
	if (!(mods & NSEventModifierFlagCommand) || !(mods & (NSEventModifierFlagOption | NSEventModifierFlagControl))) {
		return NO;
	}
	return event.charactersIgnoringModifiers.length > 0;
}

static void onKeyDown(id view, SEL cmd, NSEvent *event) {
	reported = NO;
	gioKeyDown(view, cmd, event);
	if (!reported && mayBeLost(event)) {
		// Gio still knows the key, and only waits for this call.
		gioCommand(view, @selector(doCommandBySelector:), @selector(noop:));
	}
}

static void reportLostKeys(void) {
	Class view = objc_getClass("GioView");
	Method keyDown = class_getInstanceMethod(view, @selector(keyDown:));
	Method command = class_getInstanceMethod(view, @selector(doCommandBySelector:));
	if (keyDown == NULL || command == NULL) {
		return;
	}
	gioKeyDown = (void (*)(id, SEL, NSEvent *))method_getImplementation(keyDown);
	gioCommand = (void (*)(id, SEL, SEL))method_getImplementation(command);
	class_replaceMethod(view, @selector(keyDown:), (IMP)onKeyDown, method_getTypeEncoding(keyDown));
	class_replaceMethod(view, @selector(doCommandBySelector:), (IMP)onCommand, method_getTypeEncoding(command));
}
*/
import "C"

func init() {
	C.reportLostKeys()
}
