package markup

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Equation is a formula in the source code. The offsets include the dollar signs.
type Equation struct {
	Start, End int
	// Display is set if it is shown in an own line.
	Display bool
}

// Source returns the formula without the dollar signs and the space next to them.
func (e Equation) Source(src []rune) string {
	return strings.TrimSpace(string(src[e.Start+1 : e.End-1]))
}

func newEquation(src []rune, start, end int) Equation {
	body := src[start+1 : end-1]
	display := len(body) > 1 && unicode.IsSpace(body[0]) && unicode.IsSpace(body[len(body)-1])
	return Equation{Start: start, End: end, Display: display}
}

// Replacement returns the source code of a changed formula, with the dollar signs. The space
// next to them is only changed if it is needed to change how it is displayed.
func (e Equation) Replacement(src []rune, formula string, display bool) string {
	formula = strings.TrimSpace(formula)
	left, right := "", ""
	if e.End > e.Start && e.Display == display {
		body := string(src[e.Start+1 : e.End-1])
		if trimmed := strings.TrimSpace(body); trimmed != "" {
			at := strings.Index(body, trimmed)
			left, right = body[:at], body[at+len(trimmed):]
		} else if display {
			left, right = " ", " "
		}
	} else if display {
		left, right = " ", " "
	}
	if !display && strings.HasSuffix(formula, `\`) {
		right = " " // It would escape the dollar sign.
	}
	return "$" + left + formula + right + "$"
}

var statements = []string{"let", "set", "show", "import", "include", "if", "for", "while", "context", "return", "break", "continue"}

// scanner finds the ends of elements. All functions return -1 if an element is not closed.
type scanner struct {
	src []rune
	// onCall is called for references and for the functions in reported, if it is set.
	onCall func(call)
	// onInclude is called for the paths of included files, if it is set.
	onInclude func(path string)
	// onComment is called for closed comments, if it is set.
	onComment func(start, end int)
}

// call is a function call, or a reference like @name. Start includes the # or the @, and Open
// is the offset of the first bracket, if there is one.
type call struct {
	name             string
	start, open, end int
}

var reported = []string{"cite", "bibliography"}

// reportCall is called with the offsets of a name and the bracket after it.
func (s scanner) reportCall(start, nameStart, open, end int) {
	if s.onCall == nil || end < 0 || s.char(open) != '(' {
		return
	}
	if name := string(s.src[nameStart:open]); slices.Contains(reported, name) {
		s.onCall(call{name, start, open, end})
	}
}

func (s scanner) at(pos int, text string) bool {
	runes := []rune(text)
	return pos >= 0 && pos+len(runes) <= len(s.src) && slices.Equal(s.src[pos:pos+len(runes)], runes)
}

func (s scanner) char(pos int) rune {
	if pos < 0 || pos >= len(s.src) {
		return 0
	}
	return s.src[pos]
}

// lineEnd returns the position of the next line break.
func (s scanner) lineEnd(pos int) int {
	for pos < len(s.src) && s.src[pos] != '\n' {
		pos++
	}
	return pos
}

func (s scanner) str(pos int) int {
	for pos++; pos < len(s.src); pos++ {
		switch s.src[pos] {
		case '\\':
			pos++
		case '"':
			return pos + 1
		}
	}
	return -1
}

// raw returns the end of a text in backticks.
func (s scanner) raw(pos int) int {
	count := 0
	for s.char(pos+count) == '`' {
		count++
	}
	if count == 2 {
		return pos + 2
	}
	run := 0
	for i := pos + count; i < len(s.src); i++ {
		if s.src[i] != '`' {
			run = 0
			continue
		}
		if run++; run == count {
			return i + 1
		}
	}
	return -1
}

// comment returns the end of a comment, or 0 if there is none.
func (s scanner) comment(pos int) int {
	if s.at(pos, "//") && !(s.char(pos-1) == ':' && pos > 1 && unicode.IsLetter(s.char(pos-2))) {
		return s.lineEnd(pos)
	}
	if !s.at(pos, "/*") {
		return 0
	}
	depth := 0
	for i := pos; i < len(s.src); i++ {
		if s.at(i, "/*") {
			depth++
			i++
		} else if s.at(i, "*/") {
			i++
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

func (s scanner) math(pos int, found func(Equation)) int {
	for i := pos + 1; i < len(s.src); {
		switch s.src[i] {
		case '\\':
			i += 2
		case '"':
			if i = s.str(i); i < 0 {
				return -1
			}
		case '$':
			if found != nil {
				found(newEquation(s.src, pos, i+1))
			}
			return i + 1
		default:
			i++
		}
	}
	return -1
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' }

func (s scanner) word(pos int) int {
	for isWord(s.char(pos)) {
		pos++
	}
	return pos
}

// referenceName returns the end of the name after an @.
func (s scanner) referenceName(pos int) int {
	end := pos + 1
	for isWord(s.char(end)) || (s.char(end) == ':' || s.char(end) == '.') && isWord(s.char(end+1)) {
		end++
	}
	return end
}

// code returns the end of an expression which starts with #. It is a statement if it starts
// with a keyword.
func (s scanner) code(pos int, found func(Equation)) (end int, statement bool) {
	i := pos + 1
	switch c := s.char(i); {
	case c == '(' || c == '{' || c == '[':
		i = s.group(i, found)
	case c == '"':
		i = s.str(i)
	case c == '$':
		i = s.math(i, found)
	case unicode.IsLetter(c) || c == '_':
		end := s.word(i)
		if slices.Contains(statements, string(s.src[i:end])) {
			s.reportInclude(i, end)
			return s.statement(end, found), true
		}
		i = end
	case unicode.IsDigit(c):
		for unicode.IsDigit(s.char(i)) || unicode.IsLetter(s.char(i)) || s.char(i) == '%' || s.char(i) == '.' && unicode.IsDigit(s.char(i+1)) {
			i++
		}
	default:
		return pos + 1, false // not an expression
	}

	for nameEnd := i; i >= 0; {
		switch c := s.char(i); {
		case c == '(' || c == '[':
			open := i
			i = s.group(i, found)
			if open == nameEnd {
				s.reportCall(pos, pos+1, open, i)
			}
		case c == '.' && (unicode.IsLetter(s.char(i+1)) || s.char(i+1) == '_'):
			i = s.word(i + 1)
		case c == ';':
			return i + 1, false
		default:
			return i, false
		}
	}
	return -1, false
}

// statement returns the end of the line, or of the last group which starts in it.
func (s scanner) statement(pos int, found func(Equation)) int {
	for i := pos; i < len(s.src); {
		next := i + 1
		switch c := s.src[i]; {
		case c == '\n':
			// Some expressions continue in the next line.
			rest := i + 1
			for unicode.IsSpace(s.char(rest)) && s.char(rest) != '\n' {
				rest++
			}
			if !s.at(rest, "else") && s.char(rest) != '.' {
				return i
			}
		case c == ';':
			return i + 1
		case c == ']' || c == '}' || c == ')':
			return i // the end of the surrounding group
		default:
			next = s.codeToken(i, found)
		}
		if next < 0 {
			return -1
		}
		i = next
	}
	return len(s.src)
}

// codeToken skips a token of the code mode.
func (s scanner) codeToken(i int, found func(Equation)) int {
	switch c := s.src[i]; c {
	case '"':
		return s.str(i)
	case '`':
		return s.raw(i)
	case '$':
		return s.math(i, found)
	case '(', '[', '{':
		return s.group(i, found)
	case '/':
		if end := s.comment(i); end != 0 {
			s.reportComment(i, end)
			return end
		}
	case 'i':
		if !isWord(s.char(i-1)) && s.char(i-1) != '.' {
			s.reportInclude(i, s.word(i))
		}
	case 'b', 'c':
		if s.onCall == nil || isWord(s.char(i-1)) || s.char(i-1) == '.' {
			break
		}
		if open := s.word(i); s.char(open) == '(' {
			end := s.group(open, found)
			s.reportCall(i, i, open, end)
			return end
		}
	}
	return i + 1
}

// group returns the end of brackets. The content of square brackets is markup.
func (s scanner) group(pos int, found func(Equation)) int {
	closing := map[rune]rune{'(': ')', '[': ']', '{': '}'}[s.src[pos]]
	if closing == ']' {
		return s.markup(pos+1, true, found)
	}
	for i := pos + 1; i < len(s.src); {
		if s.src[i] == closing {
			return i + 1
		}
		if i = s.codeToken(i, found); i < 0 {
			return -1
		}
	}
	return -1
}

// markup skips text with all elements in it. If it is nested, it ends with a closing square
// bracket.
func (s scanner) markup(pos int, nested bool, found func(Equation)) int {
	depth := 0
	for i := pos; i < len(s.src); {
		next := i + 1
		switch s.src[i] {
		case '\\':
			next = i + 2
		case '`':
			next = s.raw(i)
		case '$':
			next = s.math(i, found)
		case '#':
			next, _ = s.code(i, found)
		case '/':
			if end := s.comment(i); end != 0 {
				s.reportComment(i, end)
				next = end
			}
		case 'h':
			if s.isAddress(i) {
				next = s.address(i) // It can contain the start of a comment.
			}
		case '@':
			if s.onCall != nil && isWord(s.char(i+1)) {
				open := s.referenceName(i)
				if next = open; s.char(open) == '[' {
					next = s.group(open, found)
				}
				if next >= 0 {
					s.onCall(call{"@", i, open, next})
				}
			}
		case '[':
			depth++
		case ']':
			if depth == 0 && nested {
				return i + 1
			}
			depth = max(depth-1, 0)
		}
		if next < 0 {
			if nested {
				return -1
			}
			next = i + 1 // look for further elements
		}
		i = next
	}
	if nested {
		return -1
	}
	return len(s.src)
}

// address returns the end of a web address, without punctuation at its end.
func (s scanner) address(pos int) int {
	end := pos
	depth := 0
	for end < len(s.src) {
		c := s.src[end]
		if unicode.IsSpace(c) || strings.ContainsRune("\"<>\\`{}|^*$", c) {
			break
		}
		if c == '(' || c == '[' {
			depth++
		} else if c == ')' || c == ']' {
			if depth == 0 {
				break
			}
			depth--
		}
		end++
	}
	for end > pos && strings.ContainsRune(".,:;?!'", s.src[end-1]) {
		end--
	}
	return end
}

// isAddress reports whether a web address starts here.
func (s scanner) isAddress(pos int) bool {
	return !unicode.IsLetter(s.char(pos-1)) && (s.at(pos, "https://") || s.at(pos, "http://"))
}

// open reports whether an element is not closed.
func (s scanner) open() bool {
	for i := 0; i < len(s.src); {
		next := i + 1
		switch s.src[i] {
		case '\\':
			next = i + 2
		case '`':
			next = s.raw(i)
		case '$':
			next = s.math(i, nil)
		case '#':
			next, _ = s.code(i, nil)
		case '/':
			if end := s.comment(i); end != 0 {
				next = end
			}
		}
		if next < 0 {
			return true
		}
		i = next
	}
	return false
}

func (s scanner) reportComment(start, end int) {
	if s.onComment != nil && end > 0 {
		s.onComment(start, end)
	}
}

// reportInclude is called with the offsets of a word in code.
func (s scanner) reportInclude(start, end int) {
	if s.onInclude == nil || string(s.src[start:end]) != "include" {
		return
	}
	for unicode.IsSpace(s.char(end)) {
		end++
	}
	if s.char(end) != '"' {
		return
	}
	if last := s.str(end); last > 0 {
		if path, err := strconv.Unquote(string(s.src[end:last])); err == nil {
			s.onInclude(path)
		}
	}
}

// Includes returns the paths of the files which are included in a document, in their order.
func Includes(src []rune) []string {
	var paths []string
	scanner{src: src, onInclude: func(path string) { paths = append(paths, path) }}.markup(0, false, nil)
	return paths
}

// Equations returns all formulas of the source code, also inside of code.
func Equations(src []rune) []Equation {
	var result []Equation
	scanner{src: src}.markup(0, false, func(e Equation) { result = append(result, e) })
	slices.SortFunc(result, func(a, b Equation) int { return a.Start - b.Start })
	return slices.CompactFunc(result, func(a, b Equation) bool { return a.Start == b.Start })
}

// EquationAt returns the formula which contains the offset.
func EquationAt(src []rune, offset int) (Equation, bool) {
	for _, e := range Equations(src) {
		if e.Start <= offset && offset <= e.End {
			return e, true
		}
	}
	return Equation{}, false
}
