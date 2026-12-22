package search

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sahilm/fuzzy"
)

const (
	maxFiles       = 20000
	maxFileSize    = 1 << 20
	maxTextMatches = 200
	maxPerFile     = 20
	// maxLineLength limits the length of the displayed line of a match.
	maxLineLength = 160
)

// skippedDirs contain generated or downloaded files.
var skippedDirs = []string{"node_modules", "target", "__pycache__", "vendor"}

// listFiles returns the paths of the files in root, relative to it and with slashes.
// Hidden files are skipped.
func listFiles(ctx context.Context, root string) []string {
	var files []string
	filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil || len(files) >= maxFiles {
			return fs.SkipAll
		}
		if path == root {
			return err
		}
		if err != nil {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(name, ".") || slices.Contains(skippedDirs, name) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || !(entry.Type().IsRegular() || entry.Type()&fs.ModeSymlink != 0) {
			return nil
		}
		if rel, err := filepath.Rel(root, path); err == nil {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	return files
}

// fileMatch is a file whose path matches the query. Indexes are the byte positions of the
// matched characters.
type fileMatch struct {
	path    string
	indexes []int
}

// matchFiles returns the files matching the query. Files with a matching name come before
// files with characters of the query anywhere in the path.
func matchFiles(files []string, query string, limit int) []fileMatch {
	query = strings.ReplaceAll(query, " ", "")
	found := fuzzy.Find(query, files)

	lower := strings.ToLower(query)
	rank := func(path string) int {
		name := strings.ToLower(path[strings.LastIndex(path, "/")+1:])
		switch {
		case strings.HasPrefix(name, lower):
			return 0
		case strings.Contains(name, lower):
			return 1
		case strings.Contains(strings.ToLower(path), lower):
			return 2
		default:
			return 3
		}
	}
	slices.SortStableFunc(found, func(a, b fuzzy.Match) int { return rank(a.Str) - rank(b.Str) })

	matches := make([]fileMatch, 0, min(limit, len(found)))
	for _, m := range found[:min(limit, len(found))] {
		indexes := m.MatchedIndexes
		// Highlight the name if it contains the query.
		if r := rank(m.Str); r < 2 {
			start := strings.LastIndex(m.Str, "/") + 1
			if at := strings.Index(strings.ToLower(m.Str[start:]), lower); at >= 0 {
				indexes = nil
				for i := range len(lower) {
					indexes = append(indexes, start+at+i)
				}
			}
		}
		matches = append(matches, fileMatch{path: m.Str, indexes: indexes})
	}
	return matches
}

// textMatch is a line of a file which contains the query.
type textMatch struct {
	path string
	line int // starting at 0
	col  int // in runes, starting at 0
	// text is the part of the line around the match, which is at start and has the given
	// length in bytes.
	text          string
	start, length int
}

// searchText looks for the query in the files, ignoring case.
func searchText(ctx context.Context, root string, files []string, query string) []textMatch {
	needle := []byte(strings.ToLower(query))
	if len(needle) == 0 {
		return nil
	}

	var matches []textMatch
	for _, file := range files {
		if ctx.Err() != nil {
			return nil
		}
		content, ok := readText(filepath.Join(root, filepath.FromSlash(file)))
		if !ok {
			continue
		}

		count := 0
		for number, line := range bytes.Split(content, []byte("\n")) {
			at, length := indexFold(line, needle)
			if at < 0 {
				continue
			}
			match := textMatch{path: file, line: number, col: utf8.RuneCount(line[:at])}
			match.text, match.start = excerpt(string(line), at)
			match.length = min(length, len(match.text)-match.start)
			matches = append(matches, match)
			if count++; count >= maxPerFile {
				break
			}
			if len(matches) >= maxTextMatches {
				return matches
			}
		}
	}
	return matches
}

// readText returns the content of a text file which is not too large.
func readText(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > maxFileSize {
		return nil, false
	}
	content, err := io.ReadAll(io.LimitReader(f, maxFileSize))
	if err != nil || bytes.IndexByte(content[:min(len(content), 1024)], 0) >= 0 || !utf8.Valid(content) {
		return nil, false
	}
	return content, true
}

// indexFold returns the position and length of the lower case needle in the line.
func indexFold(line, needle []byte) (int, int) {
	lower := bytes.ToLower(line)
	at := bytes.Index(lower, needle)
	if at < 0 || len(lower) == len(line) {
		return at, len(needle)
	}
	// The length of some characters depends on the case, so count characters instead.
	skip, count := utf8.RuneCount(lower[:at]), utf8.RuneCount(needle)
	start, end := len(line), len(line)
	runes := 0
	for i := range string(line) {
		if runes == skip {
			start = i
		}
		if runes == skip+count {
			end = i
			break
		}
		runes++
	}
	return start, end - start
}

// excerpt returns the part of the line around the position at, and the position in it.
func excerpt(line string, at int) (string, int) {
	line = strings.TrimRight(line, " \t\r")
	trimmed := strings.TrimLeft(line, " \t")
	at = max(at-(len(line)-len(trimmed)), 0)
	line = trimmed

	const before = 40
	prefix := ""
	if at > before && len(line) > maxLineLength {
		start := at - before
		for !utf8.RuneStart(line[start]) {
			start++
		}
		line, at, prefix = line[start:], at-start, "…"
	}
	if len(line) > maxLineLength {
		end := max(maxLineLength, at)
		for end < len(line) && !utf8.RuneStart(line[end]) {
			end++
		}
		line = line[:end]
	}
	line = strings.ReplaceAll(line, "\t", " ")
	return prefix + line, len(prefix) + min(at, len(line))
}
