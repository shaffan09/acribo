package settings

// NewSettingsForTest returns settings which are stored in rootDir. It exposes an internal to
// the tests in the tests directory, and must not be used by other code.
func NewSettingsForTest(rootDir string) *Settings { return newSettings(rootDir, nil) }
