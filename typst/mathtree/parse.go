package mathtree

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"

	"looz.ws/typstify/typst/symbols"
)

// shorthands are replaced by a single symbol. Longer ones are first.
var shorthands = [][2]string{
	{"<==>", "⟺"}, {"<-->", "⟷"},
	{"...", "…"}, {"::=", "⩴"}, {"-->", "⟶"}, {"|->", "↦"}, {">->", "↣"}, {"->>", "↠"}, {"<--", "⟵"}, {"<-<", "↢"},
	{"<<-", "↞"}, {"<->", "↔"}, {"~~>", "⟿"}, {"<~~", "⬳"}, {"|=>", "⤇"}, {"==>", "⟹"}, {"<==", "⟸"}, {"<=>", "⇔"},
	{"<<<", "⋘"}, {">>>", "⋙"},
	{"!=", "≠"}, {":=", "≔"}, {"=:", "≕"}, {"<<", "≪"}, {">>", "≫"}, {"<=", "≤"}, {">=", "≥"}, {"->", "→"}, {"<-", "←"},
	{"~>", "⇝"}, {"<~", "⇜"}, {"=>", "⇒"}, {"[|", "⟦"}, {"|]", "⟧"}, {"||", "‖"},
	{"-", "−"}, {"*", "∗"}, {"~", "∼"},
}

const maxDepth = 200

type parser struct {
	src   string
	pos   int
	depth int
	// args is set inside of the arguments of a function, where some characters end a row.
	args bool
}

// Parse returns the model of a formula, without the enclosing dollar signs. It returns an
// error if Typst would not accept the syntax.
func Parse(src string) (*Row, error) {
	if !utf8.ValidString(src) {
		return nil, errors.New("invalid UTF-8")
	}
	p := &parser{src: src}
	row, err := p.row("")
	if err != nil {
		return nil, err
	}
	return row, nil
}

func (p *parser) errorf(format string, args ...any) error {
	return fmt.Errorf("%s at character %d", fmt.Sprintf(format, args...), utf8.RuneCountInString(p.src[:min(p.pos, len(p.src))])+1)
}

func (p *parser) rest() string { return p.src[p.pos:] }

func (p *parser) at(prefix string) bool { return strings.HasPrefix(p.rest(), prefix) }

func (p *parser) char() rune {
	r, _ := utf8.DecodeRuneInString(p.rest())
	if p.pos >= len(p.src) {
		return 0
	}
	return r
}

func (p *parser) spaces() bool {
	start := p.pos
	for p.pos < len(p.src) && unicode.IsSpace(p.char()) {
		p.pos += utf8.RuneLen(p.char())
	}
	return p.pos > start
}

func (p *parser) enter() (func(), error) {
	p.depth++
	if p.depth > maxDepth {
		return nil, p.errorf("the formula is nested too deeply")
	}
	return func() { p.depth-- }, nil
}

// ends reports whether the current row ends here. closing contains the closing delimiters
// if the row is enclosed by delimiters.
func (p *parser) ends(closing string) bool {
	if p.pos >= len(p.src) {
		return true
	}
	c := p.char()
	return strings.ContainsRune(closing, c) || closing != "" && p.at("|]") || p.args && (c == ',' || c == ';' || c == ')')
}

func (p *parser) row(closing string) (*Row, error) {
	leave, err := p.enter()
	if err != nil {
		return nil, err
	}
	defer leave()

	row := &Row{}
	for {
		space := p.spaces()
		if p.ends(closing) {
			return row, nil
		}
		nodes, err := p.expr(0, 0)
		if err != nil {
			return nil, err
		}
		if len(nodes) > 0 {
			nodes[0].Space = nodes[0].Space || space && !row.empty()
		}
		if len(nodes) > 1 && nodes[0].isEmptyText() && nodes[1].isScript() && !row.hasBase() {
			nodes = nodes[1:]
		}
		row.insert(len(row.Nodes), nodes...)
	}
}

// hasBase reports whether a Script at the end of the row would belong to a node.
func (r *Row) hasBase() bool {
	return !r.empty() && r.Nodes[len(r.Nodes)-1].canBeBase()
}

func (n *Node) canBeBase() bool { return n.Kind != Break && n.Kind != Align && n.Kind != Spacing }

func (n *Node) isEmptyText() bool { return n.Kind == Text && n.Text == "" }

// Binding powers of the operators.
const (
	slashPower  = 1
	scriptPower = 2
)

// expr parses an operand with everything that is bound to it. Operators with less power
// than minPower and the operator stop are left to the caller.
func (p *parser) expr(minPower int, stop byte) ([]*Node, error) {
	leave, err := p.enter()
	if err != nil {
		return nil, err
	}
	defer leave()

	nodes, juxtaposed, err := p.primary()
	if err != nil {
		return nil, err
	}
	if juxtaposed && strings.ContainsRune(openers, p.char()) && !p.ends("") {
		fence, err := p.fence()
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, fence...)
	}

	for {
		if c := p.char(); c == '!' && !p.at("!=") {
			p.pos++
			nodes = append(nodes, newSymbol("!", "!"))
			continue
		} else if c == '\'' {
			nodes = addPrimes(nodes, p.primes())
			continue
		}

		start := p.pos
		p.spaces()
		op := p.char()
		power := map[rune]int{'/': slashPower, '^': scriptPower, '_': scriptPower}[op]
		if power == 0 || power < minPower || op == rune(stop) || p.at("//") || p.at("/*") {
			p.pos = start
			return nodes, nil
		}
		p.pos++

		if op == '/' {
			den, err := p.operand(slashPower+1, 0)
			if err != nil {
				return nil, err
			}
			nodes = []*Node{newNode(Frac, "", newRow(unparen(nodes)...), newRow(den...))}
			continue
		}
		// The other script belongs to the same base.
		slot, other := Sup, byte('_')
		if op == '_' {
			slot, other = Sub, '^'
		}
		if last := nodes[len(nodes)-1]; last.isScript() && (last.Slots[Sub] != nil || last.Slots[Sup] != nil) {
			other = 0
		}
		stop = 0
		script, err := p.operand(scriptPower, other)
		if err != nil {
			return nil, err
		}
		nodes = addScript(nodes, slot, newRow(script...))
	}
}

func (p *parser) operand(minPower int, stop byte) ([]*Node, error) {
	p.spaces()
	if p.ends("") || strings.ContainsRune(closers, p.char()) && !p.args {
		return nil, p.errorf("missing expression")
	}
	nodes, err := p.expr(minPower, stop)
	if err != nil {
		return nil, err
	}
	return unparen(nodes), nil
}

// unparen removes the parentheses which only group an operand.
func unparen(nodes []*Node) []*Node {
	if len(nodes) == 1 && nodes[0].isParens() {
		return nodes[0].Slots[0].Nodes
	}
	if len(nodes) == 1 && nodes[0].isEmptyText() {
		return nil
	}
	return nodes
}

func (n *Node) isParens() bool {
	return n.Kind == Fence && n.Name == "" && n.Open == "(" && n.Close == ")"
}

func newScript() *Node { return &Node{Kind: Script, Slots: make([]*Row, 2)} }

func addPrimes(nodes []*Node, count int) []*Node {
	if len(nodes) == 0 || !nodes[len(nodes)-1].isScript() {
		nodes = append(nodes, newScript())
	}
	nodes[len(nodes)-1].Primes += count
	return nodes
}

func addScript(nodes []*Node, slot int, script *Row) []*Node {
	if last := nodes[len(nodes)-1]; !last.isScript() || last.Slots[slot] != nil {
		nodes = append(nodes, newScript())
	}
	nodes[len(nodes)-1].setSlot(slot, script)
	return nodes
}

func (p *parser) primes() int {
	start := p.pos
	for p.char() == '\'' {
		p.pos++
	}
	return p.pos - start
}

// primary parses a single operand. It is juxtaposed if following delimiters belong to it,
// like the arguments of a function.
func (p *parser) primary() (nodes []*Node, juxtaposed bool, err error) {
	c := p.char()
	start := p.pos
	switch {
	case c == '#':
		if err := p.code(); err != nil {
			return nil, false, err
		}
		return one(&Node{Kind: Opaque, Src: p.src[start:p.pos]}), false, nil
	case p.at("//"), p.at("/*"):
		if err := p.comment(); err != nil {
			return nil, false, err
		}
		return one(&Node{Kind: Opaque, Src: p.src[start:p.pos]}), false, nil
	case c == '"':
		text, err := p.str()
		return one(&Node{Kind: Text, Text: text, Src: p.src[start:p.pos]}), true, err
	case c == '\\':
		return p.escape()
	case c == '&':
		p.pos++
		return one(&Node{Kind: Align}), false, nil
	case c == '\'':
		return addPrimes([]*Node{{Kind: Text, Src: `""`}}, p.primes()), false, nil
	case c == '^' || c == '_' || c == '/':
		return nil, false, p.errorf("unexpected %c", c)
	case strings.ContainsRune("√∛∜", c):
		p.pos += utf8.RuneLen(c)
		radicand, err := p.operand(scriptPower, 0)
		if err != nil {
			return nil, false, err
		}
		slots := []*Row{newRow(radicand...)}
		if index, ok := map[rune]string{'∛': "3", '∜': "4"}[c]; ok {
			slots = append(slots, newRow(newSymbol(index, index)))
		}
		return one(newNode(Root, "", slots...)), false, nil
	case strings.ContainsRune(openers, c) || p.at("[|"):
		nodes, err := p.fence()
		return nodes, false, err
	case c >= '0' && c <= '9':
		return p.number(), false, nil
	case unicode.IsLetter(c):
		return p.word()
	}

	for _, s := range shorthands {
		if p.at(s[0]) {
			p.pos += len(s[0])
			return one(newSymbol(s[1], s[0])), false, nil
		}
	}
	cluster, _, _, _ := uniseg.FirstGraphemeClusterInString(p.rest(), -1)
	p.pos += len(cluster)
	src := cluster
	if strings.ContainsRune(closers, c) {
		src = `\` + cluster // It has no opening half.
	}
	return one(newSymbol(symbols.Plain(cluster), src)), unicode.IsLetter(c), nil
}

func one(n *Node) []*Node { return []*Node{n} }

func (p *parser) number() []*Node {
	var nodes []*Node
	digit := func() bool { c := p.char(); return c >= '0' && c <= '9' }
	add := func() {
		c := p.src[p.pos : p.pos+1]
		nodes = append(nodes, newSymbol(c, c))
		p.pos++
	}
	for digit() {
		add()
	}
	if p.char() == '.' && p.pos+1 < len(p.src) && p.src[p.pos+1] >= '0' && p.src[p.pos+1] <= '9' {
		for add(); digit(); {
			add()
		}
	}
	return nodes
}

func (p *parser) escape() ([]*Node, bool, error) {
	start := p.pos
	p.pos++
	if p.pos >= len(p.src) || unicode.IsSpace(p.char()) {
		return one(&Node{Kind: Break}), false, nil
	}
	if p.at("u{") {
		end := strings.IndexByte(p.rest(), '}')
		var code rune
		if end < 0 {
			return nil, false, p.errorf("unclosed Unicode escape")
		}
		if _, err := fmt.Sscanf(p.rest()[2:end], "%x", &code); err != nil || !utf8.ValidRune(code) {
			return nil, false, p.errorf("invalid Unicode escape")
		}
		p.pos += end + 1
		return one(newSymbol(string(code), p.src[start:p.pos])), false, nil
	}
	c := p.char()
	p.pos += utf8.RuneLen(c)
	return one(newSymbol(string(c), p.src[start:p.pos])), false, nil
}

func (p *parser) str() (string, error) {
	start := p.pos
	var text strings.Builder
	for p.pos++; p.pos < len(p.src); {
		c := p.char()
		p.pos += utf8.RuneLen(c)
		switch c {
		case '"':
			return text.String(), nil
		case '\\':
			if p.pos >= len(p.src) {
				continue
			}
			c := p.char()
			p.pos += utf8.RuneLen(c)
			switch c {
			case 'n':
				c = '\n'
			case 't':
				c = '\t'
			}
			text.WriteRune(c)
		default:
			text.WriteRune(c)
		}
	}
	p.pos = start
	return "", p.errorf("unclosed string")
}

func (p *parser) comment() error {
	if p.at("//") {
		if end := strings.IndexByte(p.rest(), '\n'); end >= 0 {
			p.pos += end
		} else {
			p.pos = len(p.src)
		}
		return nil
	}
	depth := 0
	for p.pos < len(p.src) {
		switch {
		case p.at("/*"):
			depth++
			p.pos += 2
		case p.at("*/"):
			depth--
			p.pos += 2
			if depth == 0 {
				return nil
			}
		default:
			p.pos++
		}
	}
	return p.errorf("unclosed comment")
}

// fence parses text which starts with an opening delimiter.
func (p *parser) fence() ([]*Node, error) {
	open, src := string(p.char()), string(p.char())
	if p.at("[|") {
		open, src = "⟦", "[|"
	}
	p.pos += len(src)

	// Commas and semicolons are allowed between delimiters.
	args := p.args
	p.args = false
	body, err := p.row(closers)
	p.args = args
	if err != nil {
		return nil, err
	}
	if p.pos >= len(p.src) {
		if args {
			return nil, p.errorf("unclosed delimiter")
		}
		return append(one(newSymbol(open, `\`+open)), body.Nodes...), nil
	}
	close := string(p.char())
	if p.at("|]") {
		close = "⟧"
		p.pos += 2
	} else {
		p.pos += len(close)
	}
	return one(newFence(open, close, body)), nil
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

func (p *parser) wordEnd(pos int) int {
	for pos < len(p.src) {
		r, size := utf8.DecodeRuneInString(p.src[pos:])
		if !isWordRune(r) {
			break
		}
		pos += size
	}
	return pos
}

// word parses a letter, or a name with several letters.
func (p *parser) word() ([]*Node, bool, error) {
	start := p.pos
	p.pos = p.wordEnd(p.pos)
	word := p.src[start:p.pos]
	if uniseg.GraphemeClusterCount(word) == 1 {
		return one(newSymbol(word, word)), true, nil
	}

	// Fields, e.g. the modifiers of symbols.
	for p.char() == '.' {
		next, _ := utf8.DecodeRuneInString(p.src[p.pos+1:])
		if !unicode.IsLetter(next) {
			break
		}
		p.pos = p.wordEnd(p.pos + 1)
	}
	name := p.src[start:p.pos]
	if p.char() == '(' {
		return p.call(start, name)
	}

	if n := named(name); n != nil {
		return one(n), true, nil
	}
	return one(&Node{Kind: Opaque, Src: name}), true, nil
}

// named returns the node for a name without arguments.
func named(name string) *Node {
	if text, ok := operators[name]; ok {
		return &Node{Kind: Operator, Text: text, Src: name}
	}
	if slices.Contains(spacings, name) {
		return &Node{Kind: Spacing, Src: name}
	}
	if char, ok := symbols.Lookup(name); ok {
		return NewSymbol(name, char)
	}
	return nil
}

// call parses the arguments of a function. A symbol or an operator is followed by ordinary
// parentheses.
func (p *parser) call(start int, name string) ([]*Node, bool, error) {
	if !isFunction(name) {
		if n := named(name); n != nil {
			return one(n), true, nil
		}
	} else {
		args := p.pos
		if nodes, err := p.structure(name); err != nil {
			return nil, false, err
		} else if nodes != nil {
			return nodes, false, nil
		}
		p.pos = args
	}

	// The arguments are checked, but not used.
	if _, err := p.arguments(); err != nil {
		return nil, false, err
	}
	n := &Node{Kind: Opaque, Src: p.src[start:p.pos]}
	if name == "op" {
		if text, ok := operatorText(p.src[start:p.pos]); ok {
			n.Kind, n.Text = Operator, text
		}
	}
	return one(n), false, nil
}

func operatorText(src string) (string, bool) {
	p := &parser{src: strings.TrimSpace(strings.TrimPrefix(src, "op("))}
	if p.char() != '"' {
		return "", false
	}
	text, err := p.str()
	return text, err == nil
}

func isFunction(name string) bool {
	switch name {
	case "frac", "binom", "sqrt", "root", "lr", "attach", "mat", "vec", "cases":
		return true
	}
	return accents[name] != "" || fences[name][0] != "" || slices.Contains(styles, name) || slices.Contains(overs, name)
}

// IsFunction reports whether a name followed by parentheses calls a function which is
// displayed as a structure.
func IsFunction(name string) bool { return isFunction(name) }

type arguments struct {
	// rows are the positional arguments, separated by semicolons.
	rows   [][]*Row
	named  []string
	spread bool
}

// positional returns the arguments if there are only positional ones without rows.
func (a *arguments) positional() []*Row {
	if len(a.named) > 0 || a.spread || len(a.rows) != 1 {
		return nil
	}
	return a.rows[0]
}

func (p *parser) arguments() (*arguments, error) {
	leave, err := p.enter()
	if err != nil {
		return nil, err
	}
	defer leave()

	start := p.pos
	outer := p.args
	p.args = true
	defer func() { p.args = outer }()

	result := &arguments{rows: [][]*Row{nil}}
	last := func() *[]*Row { return &result.rows[len(result.rows)-1] }
	for p.pos++; ; {
		p.spaces()
		named := p.namedArgument()
		argStart := p.pos
		if named > 0 {
			p.pos += named
		} else if p.at("..") && !p.at("...") {
			result.spread = true
			p.pos += 2
		}

		row, err := p.row("")
		if err != nil {
			return nil, err
		}
		if p.pos >= len(p.src) {
			p.pos = start
			return nil, p.errorf("unclosed parenthesis")
		}
		if len(row.Nodes) == 1 && row.Nodes[0].isEmptyText() {
			row = &Row{}
		} else if named == 0 && row.empty() && p.char() != ',' {
			row = nil // e.g. after the last comma
		}
		if named > 0 {
			result.named = append(result.named, strings.TrimSpace(p.src[argStart:p.pos]))
		} else if row != nil {
			*last() = append(*last(), row)
		}

		end := p.char()
		p.pos++
		switch end {
		case ')':
			if len(result.rows) > 1 && len(*last()) == 0 {
				result.rows = result.rows[:len(result.rows)-1]
			}
			return result, nil
		case ';':
			result.rows = append(result.rows, nil)
		}
	}
}

// namedArgument returns the length of the name with its colon, or 0.
func (p *parser) namedArgument() int {
	if !unicode.IsLetter(p.char()) {
		return 0
	}
	end := p.pos
	for end < len(p.src) {
		r, size := utf8.DecodeRuneInString(p.src[end:])
		if !isWordRune(r) && r != '-' && r != '_' {
			break
		}
		end += size
	}
	rest := p.src[end:]
	if !strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, ":=") || strings.HasPrefix(rest, "::=") {
		return 0
	}
	return end + 1 - p.pos
}

// structure parses the arguments of a known function. It returns nil if they can't be
// displayed.
func (p *parser) structure(name string) ([]*Node, error) {
	args, err := p.arguments()
	if err != nil {
		return nil, err
	}

	switch name {
	case "mat", "vec", "cases":
		if args.spread || name != "mat" && len(args.rows) > 1 {
			return nil, nil
		}
		n := newNode(Grid, name)
		n.Args = args.named
		if name != "mat" {
			n.setGrid(columnOf(args.rows[0]))
		} else {
			n.setGrid(args.rows)
		}
		return one(n), nil
	case "attach":
		return attachment(args), nil
	}

	rows := args.positional()
	switch {
	case len(rows) == 0:
		return nil, nil
	case name == "lr":
		if n := leftRight(rows); n != nil {
			return one(n), nil
		}
		return nil, nil
	case name == "frac" && len(rows) == 2:
		return one(newNode(Frac, "", rows...)), nil
	case name == "binom" && len(rows) == 2:
		return one(newNode(Binom, "", rows...)), nil
	case name == "root" && len(rows) == 2:
		return one(newNode(Root, "", rows[1], rows[0])), nil
	case (name == "root" || name == "sqrt") && len(rows) == 1:
		return one(newNode(Root, "", rows[0])), nil
	case slices.Contains(overs, name) && len(rows) <= 2:
		return one(newNode(Over, name, rows...)), nil
	case len(rows) != 1:
		return nil, nil
	case accents[name] != "":
		n := newNode(Accent, name, rows[0])
		n.Text = accents[name]
		return one(n), nil
	case fences[name][0] != "":
		n := newFence(fences[name][0], fences[name][1], rows[0])
		n.Name = name
		return one(n), nil
	case slices.Contains(styles, name):
		return one(newNode(Style, name, rows[0])), nil
	}
	return nil, nil
}

func columnOf(cells []*Row) [][]*Row {
	rows := make([][]*Row, len(cells))
	for i, cell := range cells {
		rows[i] = []*Row{cell}
	}
	return rows
}

// setGrid sets the cells, and fills up short rows.
func (n *Node) setGrid(rows [][]*Row) {
	n.Cols = 1
	for _, row := range rows {
		n.Cols = max(n.Cols, len(row))
	}
	var cells []*Row
	for _, row := range rows {
		cells = append(cells, row...)
		for range n.Cols - len(row) {
			cells = append(cells, &Row{})
		}
	}
	if len(cells) == 0 {
		cells = []*Row{{}}
	}
	n.setSlots(cells)
}

func leftRight(rows []*Row) *Node {
	body := rows[0]
	for _, row := range rows[1:] {
		body.insert(len(body.Nodes), newSymbol(",", `\,`))
		body.insert(len(body.Nodes), row.Nodes...)
	}
	if len(body.Nodes) == 1 && body.Nodes[0].Kind == Fence && body.Nodes[0].Name == "" {
		n := body.Nodes[0]
		n.Name = "lr"
		n.Space = false
		return n
	}

	isDelim := func(n *Node, sides string) bool {
		return n.Kind == Symbol && strings.Contains(sides, n.Text)
	}
	count := len(body.Nodes)
	if count == 0 {
		return nil
	}
	first, last := body.Nodes[0], body.Nodes[count-1]
	var open, close string
	from, to := 0, count
	if isDelim(first, openers+closers+neutral) {
		open, from = first.Text, 1
	}
	if count > from && isDelim(last, openers+closers+neutral) {
		close, to = last.Text, count-1
	}
	if open == "" && close == "" {
		return nil
	}
	n := newFence(open, close, newRow(body.Nodes[from:to]...))
	n.Name = "lr"
	return n
}

// attachment returns the nodes for attach(base, t: .., b: ..), which are the same as for
// base^(..)_(..).
func attachment(args *arguments) []*Node {
	if args.spread || len(args.rows) != 1 || len(args.rows[0]) != 1 || len(args.rows[0][0].Nodes) != 1 || len(args.named) == 0 {
		return nil
	}
	script := newScript()
	for _, arg := range args.named {
		name, value, _ := strings.Cut(arg, ":")
		slot, ok := map[string]int{"t": Sup, "b": Sub}[strings.TrimSpace(name)]
		if !ok || script.Slots[slot] != nil {
			return nil
		}
		row, err := Parse(value)
		if err != nil {
			return nil
		}
		if len(row.Nodes) == 1 && row.Nodes[0].isEmptyText() {
			row = &Row{}
		}
		script.setSlot(slot, row)
	}
	base := args.rows[0][0].Nodes[0]
	base.Space = false
	if !base.canBeBase() || base.isScript() {
		return nil
	}
	return []*Node{base, script}
}

var keywords = []string{
	"let", "set", "show", "import", "include", "if", "for", "while", "context", "return", "break", "continue",
}

// code skips an expression of the code mode, which starts with #.
func (p *parser) code() error {
	p.pos++
	c := p.char()
	switch {
	case strings.ContainsRune("([{", c):
		if err := p.balanced(); err != nil {
			return err
		}
	case c == '"':
		if _, err := p.str(); err != nil {
			return err
		}
	case unicode.IsLetter(c) || c == '_':
		start := p.pos
		p.codeWord()
		if word := p.src[start:p.pos]; slices.Contains(keywords, word) {
			return p.errorf("the keyword %s is not supported", word)
		}
	case unicode.IsDigit(c):
		for unicode.IsDigit(p.char()) || unicode.IsLetter(p.char()) || p.char() == '%' {
			p.pos += utf8.RuneLen(p.char())
		}
	default:
		return p.errorf("unexpected #")
	}
	for {
		next, _ := utf8.DecodeRuneInString(p.src[min(p.pos+1, len(p.src)):])
		switch c := p.char(); {
		case c == '(' || c == '[':
			if err := p.balanced(); err != nil {
				return err
			}
		case c == '.' && (unicode.IsLetter(next) || next == '_'):
			p.pos++
			p.codeWord()
		case c == ';':
			p.pos++
			return nil
		default:
			return nil
		}
	}
}

func (p *parser) codeWord() {
	for {
		c := p.char()
		if !isWordRune(c) && c != '_' && c != '-' {
			return
		}
		p.pos += utf8.RuneLen(c)
	}
}

// balanced skips brackets with their content.
func (p *parser) balanced() error {
	start := p.pos
	var stack []rune
	for p.pos < len(p.src) {
		c := p.char()
		switch {
		case c == '"' && stack[len(stack)-1] != ']':
			if _, err := p.str(); err != nil {
				return err
			}
			continue
		case c == '\\':
			p.pos++
			c = p.char()
		case strings.ContainsRune("([{", c):
			stack = append(stack, map[rune]rune{'(': ')', '[': ']', '{': '}'}[c])
		case strings.ContainsRune(")]}", c) && c == stack[len(stack)-1]:
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				p.pos++
				return nil
			}
		}
		if p.pos < len(p.src) {
			p.pos += max(1, utf8.RuneLen(c))
		}
	}
	p.pos = start
	return p.errorf("unclosed bracket")
}
