package preview

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kinds of messages sent by sync.js.
const (
	// messageClick is sent if a text is clicked. Tinymist reports its source position.
	messageClick = "click"
	// messageText is sent if a text without a source position is clicked. Tinymist reports
	// the position of another text next to it.
	messageText = "text"
	// messageLink is like messageText, for a clicked link.
	messageLink = "link"
	// messageOpen is sent to open an external link.
	messageOpen = "open"
)

// searchRange is the maximum distance in bytes to search for a clicked text.
const searchRange = 4000

// clickMessage describes a click in the preview.
type clickMessage struct {
	Type string `json:"type"`
	ID   int    `json:"id"`
	// Shift is the number of characters between the position reported by tinymist and
	// the clicked one.
	Shift int `json:"shift"`
	// Text is the clicked text, and Char the clicked position in it.
	Text string `json:"text"`
	Char int    `json:"char"`
	// Href is the target of an external link.
	Href string `json:"href"`
	// Backward is set if the reported position is behind the link.
	Backward bool   `json:"backward"`
	URL      string `json:"url"`
}

// linkMarkup matches source code which creates a link inside of the document.
var linkMarkup = regexp.MustCompile(`@[\pL\pN_]|#(?:link|ref|cite|footnote)\b`)

// resolve returns the clicked position in the source, given the position reported by
// tinymist for the click. All columns count characters.
func (m *clickMessage) resolve(source string, line, col int) (int, int) {
	switch m.Type {
	case messageClick:
		return line, col + m.Shift
	case messageText, messageLink:
		from := byteOffset(source, line, col)
		if off := m.search(source, from); off >= 0 {
			return linePosition(source, off)
		}
	}

	return line, col
}

func (m *clickMessage) search(source string, from int) int {
	if m.Type == messageText {
		return m.searchText(source, from, true, true)
	}

	if m.Href == "" {
		// The text is usually generated, e.g. the number of a section.
		off := searchMarkup(source, from, m.Backward)
		if off >= 0 && !strings.HasPrefix(source[off:], "@") && !strings.HasPrefix(source[off:], "#footnote") {
			end := min(off+searchRange, len(source))
			if i := strings.Index(source[off:end], m.Text); m.Text != "" && i >= 0 {
				return m.charOffset(source, off+i)
			}
		}
		return off
	}

	if off := m.searchText(source, from, m.Backward, !m.Backward); off >= 0 {
		return off
	}
	if m.Backward {
		return lastIndex(source, from, m.Href)
	}
	return nextIndex(source, from, m.Href)
}

// searchText returns the clicked position in the closest occurrence of the text.
func (m *clickMessage) searchText(source string, from int, backward, forward bool) int {
	if m.Text == "" {
		return -1
	}

	prev, next := -1, -1
	if backward {
		prev = lastIndex(source, from, m.Text)
	}
	if forward {
		next = nextIndex(source, from, m.Text)
	}

	switch {
	case prev < 0 && next < 0:
		return -1
	case next < 0 || (prev >= 0 && from-(prev+len(m.Text)) < next-from):
		return m.charOffset(source, prev)
	default:
		return m.charOffset(source, next)
	}
}

// charOffset returns the offset of the clicked character, if the text starts at off.
func (m *clickMessage) charOffset(source string, off int) int {
	for i := 0; i < m.Char && off < len(source); i++ {
		_, size := utf8.DecodeRuneInString(source[off:])
		off += size
	}
	return off
}

// nextIndex allows the match to start before from, as from can be inside of it.
func nextIndex(source string, from int, text string) int {
	start := max(from-len(text)+1, 0)
	end := min(from+searchRange, len(source))
	for start < end {
		i := strings.Index(source[start:end], text)
		if i < 0 {
			return -1
		}
		if start+i+len(text) > from {
			return start + i
		}
		start += i + 1
	}
	return -1
}

func lastIndex(source string, from int, text string) int {
	start := max(from-searchRange, 0)
	if i := strings.LastIndex(source[start:from], text); i >= 0 {
		return start + i
	}
	return -1
}

func searchMarkup(source string, from int, backward bool) int {
	start, end := from, min(from+searchRange, len(source))
	if backward {
		start, end = max(from-searchRange, 0), from
	}

	found := -1
	for _, loc := range linkMarkup.FindAllStringIndex(source[start:end], -1) {
		off := start + loc[0]
		// Skip email addresses and escaped characters.
		if prev, _ := utf8.DecodeLastRuneInString(source[:off]); off > 0 &&
			(prev == '\\' || (source[off] == '@' && (unicode.IsLetter(prev) || unicode.IsDigit(prev)))) {
			continue
		}
		found = off
		if !backward {
			break
		}
	}
	return found
}

func byteOffset(source string, line, col int) int {
	off := 0
	for ; line > 0; line-- {
		i := strings.IndexByte(source[off:], '\n')
		if i < 0 {
			return len(source)
		}
		off += i + 1
	}
	for ; col > 0 && off < len(source) && source[off] != '\n'; col-- {
		_, size := utf8.DecodeRuneInString(source[off:])
		off += size
	}
	return off
}

func linePosition(source string, off int) (line, col int) {
	head := source[:off]
	return strings.Count(head, "\n"), utf8.RuneCountInString(head[strings.LastIndexByte(head, '\n')+1:])
}
