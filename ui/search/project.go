package search

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"acribo/i18n"
	"acribo/typst/markup"
)

// maxReplaceMatches limits the matches which are found for a replacement.
const maxReplaceMatches = 5000

// Query is what is replaced in a project.
type Query struct {
	Text, Replacement    string
	MatchCase, WholeWord bool
}

// lowest returns the same character for all cases of a character.
func lowest(r rune) rune {
	if 'A' <= r && r <= 'Z' {
		return r + 'a' - 'A'
	}
	if r < 0x80 {
		return r
	}
	first := r
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		first = min(first, next)
	}
	if 'A' <= first && first <= 'Z' {
		return first + 'a' - 'A' // like the Kelvin sign
	}
	return first
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_'
}

// find returns the offsets of the matches in runes. They don't overlap.
func (q Query) find(src []rune) []int {
	needle := []rune(q.Text)
	if len(needle) == 0 {
		return nil
	}
	fold := lowest
	if q.MatchCase {
		fold = func(r rune) rune { return r }
	}
	for i := range needle {
		needle[i] = fold(needle[i])
	}
	var found []int
	for i := 0; i+len(needle) <= len(src); i++ {
		n := 0
		for n < len(needle) && fold(src[i+n]) == needle[n] {
			n++
		}
		if n < len(needle) {
			continue
		}
		end := i + n
		if q.WholeWord && (i > 0 && isWordRune(src[i]) && isWordRune(src[i-1]) ||
			end < len(src) && isWordRune(src[end-1]) && isWordRune(src[end])) {
			continue
		}
		found = append(found, i)
		i = end - 1
	}
	return found
}

// projectMatch is a place where the text is replaced.
type projectMatch struct {
	line, col int // in runes, starting at 0
	// full is the whole line. The match is only replaced if it has not changed.
	full string
	// text is the displayed part of the line, with the match at start in bytes.
	text          string
	start, length int
	selected      bool
}

// projectFile is a file with matches. The path is relative to the project, with slashes.
type projectFile struct {
	path    string
	matches []projectMatch
}

func (f *projectFile) selected() int {
	count := 0
	for _, m := range f.matches {
		if m.selected {
			count++
		}
	}
	return count
}

// matchesIn returns the matches in the text of a file.
func (q Query) matchesIn(src []rune) []projectMatch {
	size := len([]rune(q.Text))
	var matches []projectMatch
	line, start := 0, 0
	for _, at := range q.find(src) {
		for {
			next := slices.Index(src[start:at], '\n')
			if next < 0 {
				break
			}
			line, start = line+1, start+next+1
		}
		end := len(src)
		if next := slices.Index(src[at:], '\n'); next >= 0 {
			end = at + next
		}
		m := projectMatch{line: line, col: at - start, full: string(src[start:end]), selected: true}
		m.text, m.start = excerpt(m.full, len(string(src[start:at])))
		m.length = min(len(string(src[at:min(at+size, end)])), len(m.text)-m.start)
		matches = append(matches, m)
	}
	return matches
}

// searchProject returns all matches in the files of a project. The texts of open files are given
// by their path. It is not complete if there are too many matches.
func (q Query) searchProject(ctx context.Context, root string, texts map[string]string) (files []projectFile, complete bool) {
	count := 0
	for _, file := range listFiles(ctx, root) {
		if ctx.Err() != nil {
			return nil, false
		}
		path := filepath.Join(root, filepath.FromSlash(file))
		// The target of a link may be outside of the project.
		if info, err := os.Lstat(path); err != nil || info.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		text, ok := texts[path]
		if !ok {
			content, ok := readText(path)
			if !ok {
				continue
			}
			text = string(content)
		}
		matches := q.matchesIn([]rune(text))
		if len(matches) == 0 {
			continue
		}
		files = append(files, projectFile{file, matches})
		if count += len(matches); count >= maxReplaceMatches {
			return files, false
		}
	}
	return files, true
}

var errChanged = errors.New("the matches have changed")

// replace returns one change for the selected matches of a file. The text is searched again, and
// it fails if there are other matches than the ones which were displayed.
func (q Query) replace(src []rune, file projectFile) (markup.Change, error) {
	current := q.matchesIn(src)
	if !slices.EqualFunc(current, file.matches, func(a, b projectMatch) bool { return a.full == b.full && a.col == b.col }) {
		return markup.Change{}, errChanged
	}
	size, first, last := len([]rune(q.Text)), -1, 0
	var text strings.Builder
	for i, at := range q.find(src) {
		if !file.matches[i].selected {
			continue
		}
		if first < 0 {
			first = at
		} else {
			text.WriteString(string(src[last:at]))
		}
		text.WriteString(q.Replacement)
		last = at + size
	}
	if first < 0 {
		return markup.Change{}, nil
	}
	return markup.Change{Start: first, End: last, Text: text.String()}, nil
}

// message returns the text for the user.
func message(err error) string {
	if errors.Is(err, errChanged) {
		return i18n.Translate("The file was changed in the meantime. Please check its matches again.")
	}
	return err.Error()
}
