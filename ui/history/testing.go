package history

import "acribo/service/history"

// This file exposes internals to the tests in the tests directory. The names end with ForTest,
// and must not be used by other code.

// VersionsForTest returns the displayed versions.
func (v *View) VersionsForTest() []history.Version { return v.versions }

// ChangesForTest returns the numbers of changed lines, and false while they are not known.
func (v *View) ChangesForTest() (added, removed int, ok bool) {
	if v.diff == nil {
		return 0, 0, false
	}
	return v.diff.Added, v.diff.Removed, true
}

func (v *View) SelectForTest(id string)       { v.selected = id; v.diff = nil; v.compare() }
func (v *View) ShowPreviousForTest(show bool) { v.previous = show; v.diff = nil; v.compare() }
func (v *View) RestoreForTest()               { v.restore() }
func (v *View) SaveVersionForTest()           { v.saveVersion() }
