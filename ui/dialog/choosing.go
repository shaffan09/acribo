package dialog

import (
	"runtime"
	"sync/atomic"
)

// StartChoosing reports whether ChooseOpenPath can be called. The flag is set until it returns.
func StartChoosing(choosing *atomic.Bool) bool {
	// On macOS, the panel of the system must not be opened twice. On other systems, the
	// chooser is a dialog which covers the window. It gives no result if it is cancelled, so
	// ChooseOpenPath does not return and the flag stays set.
	return !choosing.Swap(true) || runtime.GOOS != "darwin"
}
