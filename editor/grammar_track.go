package editor

import (
	"unicode"
	"unicode/utf8"

	"looz.ws/typstify/lsp"
)

// maxGrammarEdits limits how many edits are remembered.
const maxGrammarEdits = 1000

// textEdit is a change of the text. All offsets are rune offsets.
type textEdit struct {
	version uint64 // version of the text after the edit
	// The range [start, oldEnd) is replaced by [start, newEnd).
	start, oldEnd, newEnd int
	// Whether the word before or after the edit is joined with other letters.
	joinsBefore, joinsAfter bool
}

// grammarTracker follows the edits of the text, so that the issues found in an earlier
// version of it can be located in the current one. It must be used by the UI
// goroutine only.
type grammarTracker struct {
	text    string
	version uint64
	// base is the oldest version that can be tracked, edits are the changes since then.
	base  uint64
	edits []textEdit
}

func newGrammarTracker(text string, version uint64) grammarTracker {
	return grammarTracker{text: text, version: version, base: version}
}

// update sets the current text and reports whether it has changed.
func (t *grammarTracker) update(text string) bool {
	if text == t.text {
		return false
	}

	prefix := 0
	for prefix < len(t.text) && prefix < len(text) && t.text[prefix] == text[prefix] {
		prefix++
	}
	for prefix > 0 && (!runeStartAt(t.text, prefix) || !runeStartAt(text, prefix)) {
		prefix--
	}
	suffix := 0
	for suffix < len(t.text)-prefix && suffix < len(text)-prefix && t.text[len(t.text)-1-suffix] == text[len(text)-1-suffix] {
		suffix++
	}
	for suffix > 0 && !runeStartAt(text, len(text)-suffix) {
		suffix--
	}

	t.add(text, prefix, len(t.text)-suffix, len(text)-suffix)
	return true
}

// replace records that the range of the current text was replaced, which results in
// text. Unlike update, the whole range counts as changed.
func (t *grammarTracker) replace(text string, start, end int) {
	from := runeToByte(t.text, start)
	to := from + runeToByte(t.text[from:], end-start)
	t.add(text, from, to, len(text)-(len(t.text)-to))
}

// add records an edit given in byte offsets.
func (t *grammarTracker) add(text string, start, oldEnd, newEnd int) {
	edit := textEdit{
		version:     grammarVersion.Add(1),
		start:       utf8.RuneCountInString(text[:start]),
		joinsBefore: insideWord(text, start),
		joinsAfter:  insideWord(text, newEnd),
	}
	edit.oldEnd = edit.start + utf8.RuneCountInString(t.text[start:oldEnd])
	edit.newEnd = edit.start + utf8.RuneCountInString(text[start:newEnd])

	t.text, t.version = text, edit.version
	t.edits = append(t.edits, edit)
	if n := len(t.edits) - maxGrammarEdits; n > 0 {
		t.base = t.edits[n-1].version
		t.edits = append(t.edits[:0], t.edits[n:]...)
	}
}

// since returns the edits made after the version, or false if the version is unknown.
func (t *grammarTracker) since(version uint64) ([]textEdit, bool) {
	if version == t.base {
		return t.edits, true
	}
	for i := range t.edits {
		if t.edits[i].version == version {
			return t.edits[i+1:], true
		}
	}
	return nil, false
}

// rebase moves a range by the edits. It returns false if the range was modified.
func rebase(edits []textEdit, start, end int) (int, int, bool) {
	for _, edit := range edits {
		switch {
		case edit.oldEnd <= start && !(edit.oldEnd == start && edit.joinsAfter):
			start += edit.newEnd - edit.oldEnd
			end += edit.newEnd - edit.oldEnd
		case edit.start >= end && !(edit.start == end && edit.joinsBefore):
		default:
			return 0, 0, false
		}
	}
	return start, end, true
}

// trackedIssue is an issue located in the current text.
type trackedIssue struct {
	start, end int
	// checked is the issue with the offsets in the version that was checked.
	checked lsp.GrammarIssue
}

// locate returns the issues of the result that still exist in the current text.
func (t *grammarTracker) locate(result *lsp.GrammarResult) []trackedIssue {
	if result == nil {
		return nil
	}
	edits, ok := t.since(result.Version)
	if !ok {
		return nil
	}

	issues := make([]trackedIssue, 0, len(result.Issues))
	for _, issue := range result.Issues {
		if start, end, ok := rebase(edits, issue.Start, issue.End); ok {
			issues = append(issues, trackedIssue{start: start, end: end, checked: issue})
		}
	}
	return issues
}

func runeStartAt(s string, i int) bool { return i >= len(s) || utf8.RuneStart(s[i]) }

// runeToByte converts a rune offset to a byte offset.
func runeToByte(s string, offset int) int {
	for i := range s {
		if offset <= 0 {
			return i
		}
		offset--
	}
	return len(s)
}

// insideWord reports whether there are letters or digits on both sides of the offset.
func insideWord(s string, i int) bool {
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	after, _ := utf8.DecodeRuneInString(s[i:])
	isWord := func(r rune) bool { return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
	return isWord(before) && isWord(after)
}
