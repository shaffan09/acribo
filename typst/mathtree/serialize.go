package mathtree

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// String returns the source code of the formula, without the enclosing dollar signs.
func (r *Row) String() string { return r.source(false) }

// source writes the row. args is set if it is an argument of a function, where commas and
// semicolons separate the arguments.
func (r *Row) source(args bool) string {
	var out strings.Builder
	var prev *Node
	prevText := ""
	for i, n := range r.Nodes {
		text := n.source(args)
		switch {
		case n.Kind == Script && !r.scriptHasBase(i):
			text = `""` + text
		case n.Kind == Frac && i+1 < len(r.Nodes) && r.Nodes[i+1].isScript():
			// The script belongs to the whole fraction.
			text = call("frac", n.Slots...)
		}

		if prev != nil {
			if strings.HasPrefix(prevText, "//") {
				out.WriteByte('\n')
			} else if n.Space && !n.isScript() || needsSpace(prev, n, prevText, text) ||
				args && i == 1 && text == ":" && endsWithLetter(prevText) { // not a named argument
				out.WriteByte(' ')
			}
		}
		out.WriteString(text)
		prev, prevText = n, text
	}
	if strings.HasPrefix(prevText, "//") {
		out.WriteByte('\n')
	}
	return out.String()
}

func (r *Row) scriptHasBase(i int) bool {
	return i > 0 && r.Nodes[i-1].canBeBase() && !r.Nodes[i-1].isScript()
}

func (n *Node) source(args bool) string {
	switch n.Kind {
	case Symbol:
		if args && (n.Src == "," || n.Src == ";") {
			return `\` + n.Src
		}
		return n.Src
	case Text:
		if n.Src != "" {
			return n.Src
		}
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(n.Text) + `"`
	case Break:
		return `\`
	case Align:
		return "&"
	case Frac:
		// Prevent comments like /*.
		num, den := operand(n.Slots[0], true), operand(n.Slots[1], true)
		if strings.HasSuffix(num, "*") || strings.HasSuffix(num, "/") {
			num = "(" + num + ")"
		}
		if strings.HasPrefix(den, "*") || strings.HasPrefix(den, "/") {
			den = "(" + den + ")"
		}
		return num + "/" + den
	case Binom:
		return call("binom", n.Slots...)
	case Script:
		text := strings.Repeat("'", n.Primes)
		if n.Slots[Sub] != nil {
			text += "_" + operand(n.Slots[Sub], false)
		}
		if n.Slots[Sup] != nil {
			text += "^" + operand(n.Slots[Sup], false)
		}
		return text
	case Root:
		if len(n.Slots) == 1 {
			return call("sqrt", n.Slots[0])
		}
		return call("root", n.Slots[1], n.Slots[0])
	case Fence:
		return n.fenceSource()
	case Grid:
		return n.gridSource()
	case Accent, Style, Over:
		return call(n.Name, n.Slots...)
	default: // Operator, Spacing, Opaque
		return n.Src
	}
}

func (n *Node) fenceSource() string {
	paired := len(n.Open) > 0 && len(n.Close) > 0 && strings.Contains(openers, n.Open) && strings.Contains(closers, n.Close)
	switch {
	case n.Name != "" && n.Name != "lr":
		return call(n.Name, n.Slots...)
	case !paired:
		// The delimiters are symbols without an own meaning.
		row := n.Slots[0].Clone()
		if n.Open != "" {
			row.insert(0, NewChar(n.Open))
		}
		if n.Close != "" {
			row.insert(len(row.Nodes), NewChar(n.Close))
		}
		return call("lr", row)
	}

	body := n.Slots[0].source(false)
	if n.Open == "[" && strings.HasPrefix(body, "|") {
		body = " " + body
	}
	if n.Close == "]" && strings.HasSuffix(body, "|") || strings.HasSuffix(body, `\`) {
		body += " "
	}
	text := n.Open + body + n.Close
	if n.Name == "lr" {
		return "lr(" + text + ")"
	}
	return text
}

func (n *Node) gridSource() string {
	var out strings.Builder
	out.WriteString(n.Name + "(")
	for _, arg := range n.Args {
		out.WriteString(arg + ", ")
	}
	for i, cell := range n.Slots {
		if i > 0 {
			if n.Name == "mat" && i%n.Cols == 0 {
				out.WriteString("; ")
			} else {
				out.WriteString(", ")
			}
		}
		out.WriteString(argument(cell))
	}
	out.WriteByte(')')
	return out.String()
}

func call(name string, args ...*Row) string {
	texts := make([]string, len(args))
	for i, arg := range args {
		texts[i] = argument(arg)
	}
	return name + "(" + strings.Join(texts, ", ") + ")"
}

func argument(row *Row) string {
	if row.empty() {
		return `""` // An argument can't be missing.
	}
	text := row.source(true)
	if strings.HasSuffix(text, `\`) {
		text += " "
	}
	return text
}

// operand writes a part of a fraction or a script, in parentheses if they are needed.
// scripts reports whether an operand with scripts can be written without.
func operand(row *Row, scripts bool) string {
	text := row.source(false)
	nodes := row.Nodes
	if count := len(nodes); scripts && count > 1 && nodes[count-1].isScript() && nodes[count-2].Kind != Fence {
		nodes = nodes[:count-1]
	}
	if isOperand(nodes) {
		return text
	}
	if strings.HasSuffix(text, `\`) {
		text += " "
	}
	return "(" + text + ")"
}

func isOperand(nodes []*Node) bool {
	if len(nodes) > 1 {
		if isNumber(nodes) {
			return true
		}
		// A function with its arguments, like f(x).
		f, fence := nodes[0], nodes[1]
		return len(nodes) == 2 && fence.Kind == Fence && fence.Name == "" && !fence.Space &&
			(f.Kind == Symbol && endsWithLetter(f.Src) && !isFunction(f.Src) || f.Kind == Operator && f.Src != "" && !strings.HasSuffix(f.Src, ")"))
	}
	if len(nodes) == 0 {
		return false
	}
	switch n := nodes[0]; n.Kind {
	case Symbol:
		return n.Src != "," && n.Src != ";"
	case Text:
		return n.Text != ""
	case Fence:
		return !n.isParens()
	case Opaque:
		// Code would continue with a following parenthesis.
		return !strings.HasPrefix(n.Src, "/") && !strings.HasPrefix(n.Src, "#")
	case Break, Align, Frac, Script:
		return false
	default:
		return true
	}
}

// isNumber reports whether the nodes are digits, which can be separated by a dot.
func isNumber(nodes []*Node) bool {
	dots := 0
	for i, n := range nodes {
		if i > 0 && n.Space {
			return false
		}
		if n.Src == "." && i > 0 && i < len(nodes)-1 {
			dots++
		} else if !n.isDigit() {
			return false
		}
	}
	return dots <= 1
}

func (n *Node) isDigit() bool {
	return n.Kind == Symbol && len(n.Src) == 1 && n.Src[0] >= '0' && n.Src[0] <= '9'
}

func endsWithLetter(text string) bool {
	r, _ := utf8.DecodeLastRuneInString(text)
	return unicode.IsLetter(r)
}

// needsSpace reports whether the source of two nodes would have another meaning if it is
// written without a space.
func needsSpace(prev, next *Node, prevText, nextText string) bool {
	last, _ := utf8.DecodeLastRuneInString(prevText)
	first, _ := utf8.DecodeRuneInString(nextText)
	if next.isScript() && !strings.HasPrefix(nextText, `"`) {
		return false
	}

	switch {
	case prev.Kind == Break || next.Kind == Break:
		return true
	case prev.Kind == Opaque && strings.HasPrefix(prevText, "#"):
		return last != ';'
	case isWordRune(last) && isWordRune(first):
		if prev.isDigit() {
			return next.Kind != Symbol && unicode.IsDigit(first)
		}
		return true
	case first == '.':
		return last == '.' || unicode.IsLetter(last) && utf8.RuneCountInString(prevText) > 1
	case strings.ContainsRune(openers, first):
		if last != '"' && !unicode.IsLetter(last) {
			return isShorthand(last, first)
		}
		// Only the arguments of a function can directly follow its name.
		isName := prev.Kind == Symbol || prev.Kind == Operator || prev.Kind == Text
		return next.Kind != Fence || !isName || isFunction(prevText)
	case first == '!':
		return prev.isScript() || prev.Kind == Frac
	}
	return isShorthand(last, first)
}

// isShorthand reports whether the characters are a part of a shorthand like <=.
func isShorthand(a, b rune) bool {
	if a >= utf8.RuneSelf || b >= utf8.RuneSelf {
		return false
	}
	pair := string([]rune{a, b})
	return slices.ContainsFunc(shorthands, func(s [2]string) bool { return strings.Contains(s[0], pair) })
}

// NewChar returns the symbol for a typed character.
func NewChar(char string) *Node {
	for _, s := range shorthands {
		if s[0] == char {
			return newSymbol(s[1], char)
		}
	}
	if len(char) == 1 && strings.Contains(`#$\"&'^_/()[]{}`+"`", char) || strings.Contains(openers+closers, char) {
		return newSymbol(char, `\`+char)
	}
	return newSymbol(char, char)
}
