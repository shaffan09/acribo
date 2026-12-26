package search

import (
	"context"
	"fmt"

	"acribo/typst/markup"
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

// FindForTest returns the offsets of the matches.
func (q Query) FindForTest(src string) []int { return q.find([]rune(src)) }

// ReplaceForTest searches a text, and replaces all matches but the ones in skip in another one.
func (q Query) ReplaceForTest(searched, src string, skip ...int) (markup.Change, error) {
	file := projectFile{matches: q.matchesIn([]rune(searched))}
	for _, i := range skip {
		file.matches[i].selected = false
	}
	return q.replace([]rune(src), file)
}

// SearchProjectForTest returns the matches as "path:line:col:text".
func (q Query) SearchProjectForTest(root string, texts map[string]string) []string {
	files, _ := q.searchProject(context.Background(), root, texts)
	return placesForTest(files)
}

func placesForTest(files []projectFile) []string {
	var places []string
	for _, f := range files {
		for _, m := range f.matches {
			places = append(places, fmt.Sprintf("%s:%d:%d:%s", f.path, m.line, m.col, m.text[m.start:m.start+m.length]))
		}
	}
	return places
}

// SetForTest changes the input.
func (v *ReplaceView) SetForTest(find, replacement string) {
	v.find.SetText(find)
	v.replacement.SetText(replacement)
	v.stale = true
}

// MatchesForTest returns the matches, and false while they are searched.
func (v *ReplaceView) MatchesForTest() ([]string, bool) {
	return placesForTest(v.files), !v.stale && !v.searching && !v.replacing
}

// ToggleForTest selects or deselects a match, or a file if match is negative.
func (v *ReplaceView) ToggleForTest(file, match int) { v.toggle(replaceRow{file, match}) }

// ReplaceForTest replaces the selected matches.
func (v *ReplaceView) ReplaceForTest() { v.replace() }

// ResultForTest returns what was replaced, and the files which were not changed.
func (v *ReplaceView) ResultForTest() (replaced, files int, failed []string, ok bool) {
	for _, f := range v.failures {
		failed = append(failed, f.path)
	}
	return v.replaced, v.replacedFiles, failed, v.finished && !v.stale && !v.searching
}
