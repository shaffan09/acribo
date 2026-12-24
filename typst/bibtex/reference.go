package bibtex

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Reference is an entry as it is displayed, without the markup of its values.
type Reference struct {
	Key, Type string
	Title     string
	// Authors are the last names, or the editors if there are no authors.
	Authors []string
	Year    string
	// Container is the journal, the book or the publisher.
	Container string
	DOI, URL  string
	// Offset is the start of the entry in its file.
	Offset int
	// Missing are the required fields without a value.
	Missing []string
	// Invalid are the fields which Typst can't read. It can't use the file then.
	Invalid []string
}

var (
	yearPattern = regexp.MustCompile(`\d{4}`)
	wordPattern = regexp.MustCompile(`[\p{L}\p{N}]+`)
)

// Reference returns the displayed values of an entry.
func (e *Entry) Reference() Reference {
	r := Reference{
		Key: e.Key, Type: strings.ToLower(e.Type), Title: Decode(e.Get("title")),
		Year:      yearPattern.FindString(e.Get("date", "year")),
		Container: Decode(e.Get("journal", "journaltitle", "booktitle", "publisher", "school", "institution", "organization", "howpublished")),
		DOI:       e.Get("doi"), URL: e.Get("url"), Offset: e.Start, Missing: e.Missing(),
	}
	for _, name := range Names(e.Get("author", "editor")) {
		r.Authors = append(r.Authors, name.Last)
	}
	for _, f := range e.Fields {
		if f.Invalid {
			r.Invalid = append(r.Invalid, f.Name)
		}
	}
	return r
}

// References returns the displayed values of all entries.
func (f *File) References() []Reference {
	list := make([]Reference, len(f.Entries))
	for i := range f.Entries {
		list[i] = f.Entries[i].Reference()
	}
	return list
}

// AuthorText returns the authors in a short form.
func (r Reference) AuthorText() string {
	switch len(r.Authors) {
	case 0:
		return ""
	case 1:
		return r.Authors[0]
	case 2:
		if r.Authors[1] == "others" {
			return r.Authors[0] + " et al."
		}
		return r.Authors[0] + " & " + r.Authors[1]
	}
	return r.Authors[0] + " et al."
}

// Label returns the authors and the year, like "Doe & Roe 2001". Without authors the start of
// the title is used.
func (r Reference) Label() string {
	name := r.AuthorText()
	if name == "" {
		name = r.Title
		if runes := []rune(name); len(runes) > 28 {
			name = strings.TrimSpace(string(runes[:27])) + "…"
		}
	}
	if name == "" {
		return r.Key
	}
	return strings.TrimSpace(name + " " + r.Year)
}

// Text returns everything which is found by a search.
func (r Reference) Text() string {
	return strings.Join([]string{r.Key, r.Title, strings.Join(r.Authors, " "), r.Year, r.Container, r.DOI}, " ")
}

// Name is the name of a person. An organization has only a last name.
type Name struct{ First, Last string }

// Names returns the names in the value of a field like author.
func Names(value string) []Name {
	var names []Name
	for _, part := range splitTop(strings.Join(strings.Fields(value), " "), " and ") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		if commas := splitTop(part, ","); len(commas) > 1 {
			names = append(names, Name{First: Decode(commas[len(commas)-1]), Last: Decode(commas[0])})
			continue
		}
		words := splitTop(part, " ")
		last := len(words) - 1
		// Words in lower case like "van der" belong to the last name.
		for i := range last {
			if r := []rune(Decode(words[i])); len(r) > 0 && unicode.IsLower(r[0]) && !strings.HasPrefix(words[i], "{") {
				last = i
				break
			}
		}
		names = append(names, Name{First: Decode(strings.Join(words[:last], " ")), Last: Decode(strings.Join(words[last:], " "))})
	}
	return names
}

// splitTop splits a value, but not inside of brackets.
func splitTop(value, separator string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(value); i++ {
		switch {
		case value[i] == '\\':
			i++
		case value[i] == '{':
			depth++
		case value[i] == '}':
			depth--
		case depth == 0 && strings.HasPrefix(value[i:], separator):
			parts = append(parts, value[start:i])
			start = i + len(separator)
			i = start - 1
		}
	}
	return append(parts, value[min(start, len(value)):])
}

var accents = map[rune]rune{
	'`': 0x300, '\'': 0x301, '^': 0x302, '~': 0x303, '=': 0x304, 'u': 0x306, '.': 0x307, '"': 0x308, 'r': 0x30a, 'H': 0x30b, 'v': 0x30c, 'd': 0x323, 'c': 0x327, 'k': 0x328, 'b': 0x331,
}

var commands = map[string]string{
	"ss": "ß", "ae": "æ", "AE": "Æ", "oe": "œ", "OE": "Œ", "o": "ø", "O": "Ø", "aa": "å", "AA": "Å", "l": "ł", "L": "Ł", "i": "ı", "j": "ȷ",
	"dh": "ð", "DH": "Ð", "th": "þ", "TH": "Þ", "dj": "đ", "DJ": "Đ", "textendash": "–", "textemdash": "—", "ldots": "…", "dots": "…",
	"textquoteright": "’", "textquoteleft": "‘", "textquotedblleft": "“", "textquotedblright": "”", "textregistered": "®", "texttrademark": "™", "copyright": "©",
	"textasciitilde": "~", "textunderscore": "_", "textbackslash": `\`, "slash": "/", " ": " ",
}

// Decode returns a value as it is displayed: LaTeX accents are replaced, and brackets and
// other commands are removed.
func Decode(value string) string {
	if !strings.ContainsAny(value, "\\{}~\n") && !strings.Contains(value, "--") {
		return strings.TrimSpace(value)
	}
	src := []rune(value)
	var out strings.Builder
	for i := 0; i < len(src); {
		switch c := src[i]; {
		case c == '{' || c == '}':
			i++
		case c == '~':
			out.WriteRune('\u00a0')
			i++
		case c == '-' && i+1 < len(src) && src[i+1] == '-':
			i += 2
			if i < len(src) && src[i] == '-' {
				out.WriteRune('—')
				i++
			} else {
				out.WriteRune('–')
			}
		case c == '\\' && i+1 < len(src):
			i = command(src, i+1, &out)
		default:
			out.WriteRune(c)
			i++
		}
	}
	text := strings.Join(strings.FieldsFunc(out.String(), func(r rune) bool { return r == ' ' || r == '\n' || r == '\t' || r == '\r' }), " ")
	return norm.NFC.String(text)
}

// command writes the text of the LaTeX command at pos, and returns the position after it.
func command(src []rune, pos int, out *strings.Builder) int {
	end := pos
	for end < len(src) && (src[end] >= 'a' && src[end] <= 'z' || src[end] >= 'A' && src[end] <= 'Z') {
		end++
	}
	name := string(src[pos:max(end, pos+1)])
	isLetter := end > pos
	end = max(end, pos+1)

	if mark, ok := accents[src[pos]]; ok && len([]rune(name)) == 1 {
		at := end
		for at < len(src) && (src[at] == '{' || src[at] == ' ' && isLetter) {
			at++
		}
		if at < len(src) && src[at] == '\\' && at+1 < len(src) && (src[at+1] == 'i' || src[at+1] == 'j') {
			at++ // The dotless i is only needed by LaTeX.
		}
		if at < len(src) && unicode.IsLetter(src[at]) && (at > end || !isLetter) {
			out.WriteRune(src[at])
			out.WriteRune(mark)
			return at + 1
		}
	}
	if text, ok := commands[name]; ok {
		out.WriteString(text)
		// The space ends the command.
		if isLetter && end < len(src) && src[end] == ' ' {
			end++
		}
		return end
	}
	if !isLetter {
		out.WriteString(name) // an escaped character
	} else if end < len(src) && src[end] == ' ' {
		end++
	}
	return end
}

// smallWords are not used for keys.
var smallWords = []string{"a", "an", "the", "on", "of", "in", "for", "and", "to", "der", "die", "das", "ein", "eine", "le", "la", "les", "un", "une"}

// NewKey returns a key for an entry, like doe2001light.
func NewKey(r Reference) string {
	fold := func(text string) string {
		var out strings.Builder
		for _, c := range norm.NFKD.String(strings.NewReplacer("ß", "ss", "ø", "o", "Ø", "o", "ł", "l", "Ł", "l", "æ", "ae", "Æ", "ae").Replace(text)) {
			if unicode.IsLetter(c) || unicode.IsDigit(c) {
				out.WriteRune(unicode.ToLower(c))
			}
		}
		return out.String()
	}
	key := ""
	if len(r.Authors) > 0 {
		key = fold(r.Authors[0])
	}
	key += r.Year
	for _, word := range wordPattern.FindAllString(r.Title, -1) {
		if word = fold(word); word != "" && !slices.Contains(smallWords, word) {
			key += word
			break
		}
	}
	if key == "" {
		return "reference"
	}
	return key
}
