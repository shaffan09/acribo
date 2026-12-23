package settings

import "acribo/service/bus"

// NewSettingsForTest returns settings which are stored in rootDir. It exposes an internal to
// the tests in the tests directory, and must not be used by other code.
func NewSettingsForTest(rootDir string, eventbus *bus.EventBus) *Settings {
	return newSettings(rootDir, eventbus)
}

// OpenSettingsForTest is like NewSettings with other directories.
func OpenSettingsForTest(legacyDir, dir string) (*Settings, error) {
	return openSettings(legacyDir, dir, nil)
}

// MigrateAppDataForTest exposes migrateAppData to the tests in the tests directory, and must
// not be used by other code.
func MigrateAppDataForTest(legacyDir, dir string) error {
	return migrateAppData(legacyDir, dir)
}
