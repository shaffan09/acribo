package search

import (
	"context"
	"fmt"
)

// This file exposes internals to the tests in the tests directory, which can access only
// exported names. The names end with ForTest, and must not be used by other code.

func ListFilesForTest(root string) []string { return listFiles(context.Background(), root) }

func MatchFilesForTest(files []string, query string) []string {
	var paths []string
	for _, match := range matchFiles(files, query, 10) {
		paths = append(paths, match.path)
	}
	return paths
}

// SearchTextForTest returns the matches as "path:line:col:text".
func SearchTextForTest(root string, files []string, query string) []string {
	var matches []string
	for _, m := range searchText(context.Background(), root, files, query) {
		matches = append(matches, fmt.Sprintf("%s:%d:%d:%s", m.path, m.line, m.col, m.text[m.start:m.start+m.length]))
	}
	return matches
}

// TextForTest returns the text in the input of the palette.
func (p *Palette) TextForTest() string { return p.input.Text() }
