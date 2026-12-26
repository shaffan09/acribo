package history

import "time"

// This file exposes internals to the tests in the tests directory. The names end with ForTest,
// and must not be used by other code.

const (
	SaveIntervalForTest = saveInterval
	MaxFileSizeForTest  = maxFileSize
)

// SetNowForTest replaces the clock.
func (s *Store) SetNowForTest(now func() time.Time) { s.now = now }

// CleanForTest is like Clean with another limit in bytes.
func (s *Store) CleanForTest(limit int64) error { return s.clean(limit) }

// FileDirForTest returns the directory with the versions of a file.
func (s *Store) FileDirForTest(path string) string { return s.fileDir(path) }
