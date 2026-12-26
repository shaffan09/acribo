package utils

// This file exposes internals to the tests. The names end with ForTest, and must not be used by
// other code.

func ParseGitStatusForTest(out, prefix string) []GitFileChange {
	return parseGitStatus([]byte(out), prefix)
}
