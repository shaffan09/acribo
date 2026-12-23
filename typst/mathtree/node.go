// Package mathtree contains an editable model of the formulas of Typst.
//
// A formula is a [Row] of nodes. Nodes like fractions contain further rows, their slots.
// Parts which are not understood are kept as they are written.
package mathtree

import (
	"slices"

	"looz.ws/typstify/typst/symbols"
)

// Kind is the type of a node.
type Kind uint8

const (
	// Symbol is a letter, a digit or any other character. Text is the character, and Src
	// is how it is written.
	Symbol Kind = iota
	// Text is a quoted string.
	Text
	// Operator is a named function like sin. Text is its displayed name.
	Operator
	// Spacing is a named space like quad.
	Spacing
	// Break starts a new line.
	Break
	// Align is the alignment point &.
	Align
	// Opaque is source code which can't be displayed, e.g. the call of a function which
	// is defined in the document.
	Opaque

	// Frac has the slots numerator and denominator.
	Frac
	// Binom has the slots upper and lower.
	Binom
	// Script belongs to the previous node. Its slots Sub and Sup can be nil.
	Script
	// Root has the slot radicand, and optionally the index before it.
	Root
	// Fence encloses its slot in the delimiters Open and Close, which can be empty.
	// Name is the function which is used for it, or empty.
	Fence
	// Grid is a matrix, a vector or a list of cases, depending on Name. Its slots are the
	// cells of all rows, with Cols cells for each row.
	Grid
	// Accent is a mark above its slot. Text is the combining or spacing character.
	Accent
	// Style changes the look of its slot with the function Name.
	Style
	// Over is a line or a brace above or below its first slot. The optional second slot
	// is the annotation.
	Over
)

// The slots of a Script.
const (
	Sub = 0
	Sup = 1
)

// Node is an element of a formula.
type Node struct {
	Kind Kind
	Src  string
	Text string
	Name string
	// Open and Close are the delimiters of a Fence.
	Open, Close string
	// Args are named arguments of a Grid, as they are written.
	Args []string
	// Primes is the number of primes of a Script.
	Primes int
	Cols   int
	Slots  []*Row
	// Space is set if there is a space before the node. It is only visible next to text.
	Space bool

	parent *Row
}

// Row is a sequence of nodes.
type Row struct {
	Nodes []*Node
	owner *Node
}

// Owner returns the node which has this row as a slot, or nil for the whole formula.
func (r *Row) Owner() *Node { return r.owner }

// Parent returns the row which contains the node.
func (n *Node) Parent() *Row { return n.parent }

func newRow(nodes ...*Node) *Row {
	r := &Row{}
	r.insert(0, nodes...)
	return r
}

func (r *Row) insert(at int, nodes ...*Node) {
	for _, n := range nodes {
		n.parent = r
	}
	r.Nodes = slices.Insert(r.Nodes, at, nodes...)
}

func (r *Row) remove(from, to int) []*Node {
	removed := slices.Clone(r.Nodes[from:to])
	r.Nodes = slices.Delete(r.Nodes, from, to)
	return removed
}

func (r *Row) empty() bool { return len(r.Nodes) == 0 }

// index returns the position of a node of the row.
func (r *Row) index(n *Node) int { return slices.Index(r.Nodes, n) }

func newNode(kind Kind, name string, slots ...*Row) *Node {
	n := &Node{Kind: kind, Name: name}
	n.setSlots(slots)
	return n
}

func (n *Node) setSlots(slots []*Row) {
	for _, slot := range slots {
		if slot != nil {
			slot.owner = n
		}
	}
	n.Slots = slots
}

// setSlot sets a slot of a Script.
func (n *Node) setSlot(i int, slot *Row) {
	slot.owner = n
	n.Slots[i] = slot
}

func (n *Node) isScript() bool { return n.Kind == Script }

func newSymbol(char, src string) *Node { return &Node{Kind: Symbol, Text: char, Src: src} }

// NewSymbol returns a node for the symbol with the given name.
func NewSymbol(name, char string) *Node { return newSymbol(symbols.Plain(char), name) }

func newFence(open, close string, body *Row) *Node {
	n := newNode(Fence, "", body)
	n.Open, n.Close = open, close
	return n
}

// Clone returns a copy of the row and all nodes in it.
func (r *Row) Clone() *Row {
	if r == nil {
		return nil
	}
	c := &Row{}
	for _, n := range r.Nodes {
		c.insert(len(c.Nodes), n.clone())
	}
	return c
}

func (n *Node) clone() *Node {
	c := *n
	slots := make([]*Row, len(n.Slots))
	for i, slot := range n.Slots {
		slots[i] = slot.Clone()
	}
	c.setSlots(slots)
	return &c
}

// Rows returns the number of rows of a Grid.
func (n *Node) Rows() int {
	if n.Cols == 0 {
		return 0
	}
	return len(n.Slots) / n.Cols
}

// The functions which are understood.

var operators = map[string]string{"liminf": "lim inf", "limsup": "lim sup", "dif": "d", "Dif": "D"}

// limitOperators have their scripts above and below in display style.
var limitOperators = []string{"det", "gcd", "lcm", "inf", "lim", "lim inf", "lim sup", "max", "min", "Pr", "sup"}

var spacings = []string{"thin", "med", "thick", "quad", "wide"}

// accents maps the names of accents to the characters which are drawn.
var accents = map[string]string{
	"grave": "`", "acute": "´", "hat": "^", "tilde": "~", "macron": "¯", "breve": "˘", "dot": "˙",
	"dot.double": "¨", "diaer": "¨", "dot.triple": "⃛", "circle": "˚", "caron": "ˇ",
	"arrow": "→", "arrow.r": "→", "arrow.l": "←", "arrow.l.r": "↔", "harpoon": "⇀", "harpoon.lt": "↼",
}

var styles = []string{
	"bb", "cal", "frak", "mono", "sans", "serif", "scr", "bold", "italic", "upright",
	"display", "inline", "script", "sscript", "limits", "scripts", "stretch", "mid", "cancel",
}

var overs = []string{
	"underline", "overline", "underbrace", "overbrace", "underbracket", "overbracket",
	"underparen", "overparen", "undershell", "overshell",
}

// fences maps functions to the delimiters they draw.
var fences = map[string][2]string{
	"abs": {"|", "|"}, "norm": {"‖", "‖"}, "floor": {"⌊", "⌋"}, "ceil": {"⌈", "⌉"}, "round": {"⌊", "⌉"},
}

func init() {
	for _, name := range []string{
		"arccos", "arcsin", "arctan", "arg", "cos", "cosh", "cot", "coth", "csc", "csch", "ctg", "deg", "det", "dim",
		"exp", "gcd", "lcm", "hom", "id", "im", "inf", "ker", "lg", "lim", "ln", "log", "max", "min", "mod", "Pr",
		"sec", "sech", "sin", "sinc", "sinh", "sup", "tan", "tanh", "tg", "tr",
	} {
		operators[name] = name
	}
}

// Limits reports whether the scripts of the operator are above and below it.
func (n *Node) Limits() bool {
	return n.Kind == Operator && slices.Contains(limitOperators, n.Text)
}

const (
	openers = "([{⌈⌊⟦⟨⟪⟮⦃⦅❨❲❴"
	closers = ")]}⌉⌋⟧⟩⟫⟯⦄⦆❩❳❵"
	// neutral delimiters are only paired by functions.
	neutral = "|‖"
)
