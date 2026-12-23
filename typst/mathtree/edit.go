package mathtree

import (
	"slices"
	"strings"
	"unicode"

	"looz.ws/typstify/typst/symbols"
)

const maxUndo = 500

// Editor modifies a formula at a caret.
type Editor struct {
	root *Row
	// The caret is before the node at pos. The selection is between the caret and the
	// anchor.
	caret, anchor position
	// typing is the text node before the caret to which typed characters are added.
	typing *Node

	undo, redo []snapshot
	revision   int
}

type position struct {
	row *Row
	pos int
}

type snapshot struct {
	root  *Row
	caret []int
}

// NewEditor returns an editor for the formula, with the caret at its end.
func NewEditor(root *Row) *Editor {
	e := &Editor{root: root}
	e.setCaret(root, len(root.Nodes))
	return e
}

// Root returns the edited formula.
func (e *Editor) Root() *Row { return e.root }

// Revision changes whenever the formula is changed.
func (e *Editor) Revision() int { return e.revision }

// Caret returns the row which contains the caret, and the index of the node after it.
func (e *Editor) Caret() (*Row, int) { return e.caret.row, e.caret.pos }

// SetCaret moves the caret. The selection starts at the old position if extend is set.
func (e *Editor) SetCaret(row *Row, pos int, extend bool) {
	e.typing = nil
	e.caret = position{row, min(max(pos, 0), len(row.Nodes))}
	if !extend {
		e.anchor = e.caret
	}
}

func (e *Editor) setCaret(row *Row, pos int) { e.SetCaret(row, pos, false) }

// IsTypingText reports whether typed characters are added to a quoted text.
func (e *Editor) IsTypingText() bool { return e.typing != nil }

// Replace sets a new formula, which can be undone.
func (e *Editor) Replace(root *Row) {
	e.save()
	e.root = root
	e.setCaret(root, len(root.Nodes))
}

// Selection returns the selected nodes. If the caret and the anchor are in different rows,
// it is extended to the row which contains both.
func (e *Editor) Selection() (row *Row, from, to int) {
	type level struct {
		row      *Row
		from, to int
	}
	levels := func(p position) []level {
		result := []level{{p.row, p.pos, p.pos}}
		for row := p.row; row.owner != nil; {
			node := row.owner
			row = node.parent
			i := row.index(node)
			result = append(result, level{row, i, i + 1})
		}
		return result
	}
	carets := levels(e.caret)
	for _, a := range levels(e.anchor) {
		for _, c := range carets {
			if a.row == c.row {
				return a.row, min(a.from, c.from), max(a.to, c.to)
			}
		}
	}
	return e.caret.row, e.caret.pos, e.caret.pos
}

func (e *Editor) HasSelection() bool {
	_, from, to := e.Selection()
	return from != to
}

// SelectedSource returns the source code of the selection.
func (e *Editor) SelectedSource() string {
	row, from, to := e.Selection()
	return newRow(cloneNodes(row.Nodes[from:to])...).String()
}

func cloneNodes(nodes []*Node) []*Node {
	clones := make([]*Node, len(nodes))
	for i, n := range nodes {
		clones[i] = n.clone()
	}
	return clones
}

func (e *Editor) SelectAll() {
	e.setCaret(e.root, 0)
	e.SetCaret(e.root, len(e.root.Nodes), true)
}

// Undo and redo

func (e *Editor) snapshot() snapshot {
	path := []int{e.caret.pos}
	for row := e.caret.row; row.owner != nil; row = row.owner.parent {
		node := row.owner
		path = append(path, slices.Index(node.Slots, row), node.parent.index(node))
	}
	slices.Reverse(path)
	return snapshot{root: e.root.Clone(), caret: path}
}

func (e *Editor) restore(s snapshot) {
	e.root = s.root
	row, path := s.root, s.caret
	for ; len(path) > 2; path = path[2:] {
		row = row.Nodes[path[0]].Slots[path[1]]
	}
	e.setCaret(row, path[0])
	e.revision++
}

func (e *Editor) save() {
	e.undo = append(e.undo, e.snapshot())
	if len(e.undo) > maxUndo {
		e.undo = e.undo[1:]
	}
	e.redo = nil
	e.revision++
}

func (e *Editor) Undo() bool { return e.travel(&e.undo, &e.redo) }
func (e *Editor) Redo() bool { return e.travel(&e.redo, &e.undo) }

func (e *Editor) travel(from, to *[]snapshot) bool {
	if len(*from) == 0 {
		return false
	}
	*to = append(*to, e.snapshot())
	last := len(*from) - 1
	s := (*from)[last]
	*from = (*from)[:last]
	e.restore(s)
	return true
}

// Moving the caret

// Direction is a movement of the caret.
type Direction uint8

const (
	Left Direction = iota
	Right
	Up
	Down
	Start
	End
	NextSlot
	PrevSlot
)

// order returns the slots in the order in which the caret visits them.
func (n *Node) order() []*Row {
	slots := slices.DeleteFunc(slices.Clone(n.Slots), func(r *Row) bool { return r == nil })
	if n.Kind == Root {
		slices.Reverse(slots) // the index is written first
	}
	return slots
}

// Move moves the caret, and reports whether it was possible. Left and right with extend
// select whole nodes.
func (e *Editor) Move(dir Direction, extend bool) bool {
	row, pos := e.caret.row, e.caret.pos
	if selected, from, to := e.Selection(); !extend && from != to && (dir == Left || dir == Right) {
		if dir == Left {
			e.setCaret(selected, from)
		} else {
			e.setCaret(selected, to)
		}
		return true
	}

	switch dir {
	case Start, End:
		if dir == Start {
			e.SetCaret(row, 0, extend)
		} else {
			e.SetCaret(row, len(row.Nodes), extend)
		}
		return row.owner == nil || pos != e.caret.pos
	case Left, Right:
		return e.moveSideways(dir == Right, extend)
	case Up, Down:
		if target, pos := e.vertical(dir == Down); target != nil {
			e.SetCaret(target, pos, extend)
			return true
		}
		return false
	default:
		return e.moveToSlot(dir == NextSlot)
	}
}

func (e *Editor) moveSideways(right, extend bool) bool {
	row, pos := e.caret.row, e.caret.pos
	if right && pos < len(row.Nodes) || !right && pos > 0 {
		next, at := pos+1, pos
		if !right {
			next, at = pos-1, pos-1
		}
		if slots := row.Nodes[at].order(); len(slots) > 0 && !extend {
			if right {
				e.setCaret(slots[0], 0)
			} else {
				last := slots[len(slots)-1]
				e.setCaret(last, len(last.Nodes))
			}
			return true
		}
		e.SetCaret(row, next, extend)
		return true
	}

	owner := row.owner
	if owner == nil {
		return false
	}
	slots := owner.order()
	i := slices.Index(slots, row)
	switch {
	case right && i+1 < len(slots) && !extend:
		e.setCaret(slots[i+1], 0)
	case !right && i > 0 && !extend:
		e.setCaret(slots[i-1], len(slots[i-1].Nodes))
	case right:
		e.SetCaret(owner.parent, owner.parent.index(owner)+1, extend)
	default:
		e.SetCaret(owner.parent, owner.parent.index(owner), extend)
	}
	return true
}

// vertical returns the closest slot above or below the caret.
func (e *Editor) vertical(down bool) (*Row, int) {
	row, pos := e.caret.row, e.caret.pos
	script := Sup
	if down {
		script = Sub
	}
	if pos < len(row.Nodes) && row.Nodes[pos].isScript() && row.Nodes[pos].Slots[script] != nil {
		return row.Nodes[pos].Slots[script], 0
	}
	if pos > 0 && row.Nodes[pos-1].isScript() && row.Nodes[pos-1].Slots[script] != nil {
		slot := row.Nodes[pos-1].Slots[script]
		return slot, len(slot.Nodes)
	}

	for ; row.owner != nil; row = row.owner.parent {
		if target := row.owner.neighbour(row, down); target != nil {
			return target, min(pos, len(target.Nodes))
		}
		pos = row.owner.parent.index(row.owner)
	}
	return nil, 0
}

func (n *Node) neighbour(row *Row, down bool) *Row {
	i := slices.Index(n.Slots, row)
	step := -1
	if down {
		step = 1
	}
	switch n.Kind {
	case Frac, Binom:
	case Script:
		step = -step // Sup is the second slot
	case Grid:
		step *= n.Cols
	case Over:
		if strings.HasPrefix(n.Name, "over") {
			step = -step
		}
	default:
		return nil
	}
	if i+step < 0 || i+step >= len(n.Slots) {
		return nil
	}
	return n.Slots[i+step]
}

// moveToSlot moves the caret to the next slot which is empty, or to the end of the current
// structure.
func (e *Editor) moveToSlot(forward bool) bool {
	var stops []*Row
	var collect func(row *Row)
	collect = func(row *Row) {
		if row.empty() || row == e.caret.row {
			stops = append(stops, row)
		}
		for _, n := range row.Nodes {
			for _, slot := range n.order() {
				collect(slot)
			}
		}
	}
	collect(e.root)

	i := slices.Index(stops, e.caret.row)
	if owner := e.caret.row.owner; owner != nil {
		// Also stop at the other slots of the same structure.
		slots := owner.order()
		at := slices.Index(slots, e.caret.row)
		if forward && at+1 < len(slots) {
			e.setCaret(slots[at+1], len(slots[at+1].Nodes))
			return true
		} else if !forward && at > 0 {
			e.setCaret(slots[at-1], len(slots[at-1].Nodes))
			return true
		}
		if !forward || i+1 >= len(stops) {
			at := owner.parent.index(owner)
			if forward {
				at++
			}
			e.setCaret(owner.parent, at)
			return true
		}
	}
	if forward && i+1 < len(stops) {
		e.setCaret(stops[i+1], 0)
		return true
	} else if !forward && i > 0 {
		e.setCaret(stops[i-1], 0)
		return true
	}
	return false
}

// Inserting

// takeSelection removes the selected nodes and returns them.
func (e *Editor) takeSelection() []*Node {
	row, from, to := e.Selection()
	nodes := row.remove(from, to)
	e.setCaret(row, from)
	return nodes
}

func (e *Editor) insert(nodes ...*Node) {
	row, pos := e.caret.row, e.caret.pos
	if len(nodes) > 0 && pos > 0 && (row.Nodes[pos-1].Kind == Text) != (nodes[0].Kind == Text) && !nodes[0].isScript() {
		nodes[0].Space = true // around words
	}
	row.insert(pos, nodes...)
	e.setCaret(row, pos+len(nodes))
	if next := pos + len(nodes); len(nodes) > 0 && nodes[len(nodes)-1].Kind == Text && next < len(row.Nodes) {
		row.Nodes[next].Space = true
	}
}

// Insert replaces the selection by nodes. If the first node has an empty slot, the
// selection is moved into it.
func (e *Editor) Insert(nodes ...*Node) {
	if len(nodes) == 0 {
		return
	}
	e.save()
	selected := e.takeSelection()
	e.insert(nodes...)
	e.fill(nodes[0], selected)
}

// fill moves nodes into the first slot of a new structure, and the caret to its first empty
// slot.
func (e *Editor) fill(n *Node, content []*Node) {
	if n.Kind == Text && n.Text == "" {
		e.typing = n
		return
	}
	slots := n.order()
	if n.Kind == Root && len(slots) == 2 && len(content) > 0 {
		slots[1].insert(0, content...)
	} else if len(slots) > 0 && slots[0].empty() {
		slots[0].insert(0, content...)
	}
	for _, slot := range slots {
		if slot.empty() {
			e.setCaret(slot, 0)
			return
		}
	}
}

// InsertSource replaces the selection by source code, or returns a syntax error.
func (e *Editor) InsertSource(src string) error {
	row, err := Parse(src)
	if err != nil {
		return err
	}
	e.save()
	e.takeSelection()
	e.insert(row.Nodes...)
	return nil
}

// StartText inserts a quoted text to which typed characters are added.
func (e *Editor) StartText() { e.Insert(&Node{Kind: Text}) }

// Type inserts typed text. Some characters create structures, and names are replaced by
// their symbols when they are followed by a space.
func (e *Editor) Type(text string) {
	for _, r := range text {
		e.typeRune(r)
	}
}

func (e *Editor) typeRune(r rune) {
	if n := e.typing; n != nil && r != '"' && r != '\n' {
		e.save()
		n.Text += string(r)
		n.Src = ""
		return
	}
	if e.typing != nil {
		e.finishText()
		if r == '"' {
			return
		}
	}

	if r == ' ' {
		e.typeSpace()
		return
	}
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '.' {
		if e.replaceName(r == '(', false) && r == '(' && e.caret.row.owner != nil && e.caret.row.empty() {
			return // the parentheses of the arguments
		}
	}

	switch r {
	case '\n':
		if !e.AddRow() && e.caret.row.owner == nil {
			e.Insert(&Node{Kind: Break})
		}
	case '\\':
		if e.caret.row.owner == nil {
			e.Insert(&Node{Kind: Break})
		}
	case '&':
		e.Insert(&Node{Kind: Align})
	case '"':
		e.StartText()
	case '/':
		e.typeFraction()
	case '^':
		e.AddScripts(false, true)
	case '_':
		e.AddScripts(true, false)
	case '\'':
		e.typePrime()
	case '(', '[', '{':
		e.Insert(newFence(string(r), map[rune]string{'(': ")", '[': "]", '{': "}"}[r], &Row{}))
	case ')', ']', '}':
		if owner := e.caret.row.owner; owner != nil && owner.Kind == Fence && e.caret.pos == len(e.caret.row.Nodes) && !e.HasSelection() &&
			(owner.Close == string(r) || owner.Name != "" && r == ')') {
			e.setCaret(owner.parent, owner.parent.index(owner)+1)
			return
		}
		e.insertChar(string(r))
	default:
		e.insertChar(string(r))
	}
}

func (e *Editor) finishText() {
	n := e.typing
	e.typing = nil
	if n.Text == "" {
		if i := n.parent.index(n); i >= 0 {
			n.parent.remove(i, i+1)
			e.setCaret(n.parent, i)
		}
	}
}

func (e *Editor) insertChar(char string) {
	e.save()
	e.takeSelection()

	// Several characters can be a shorthand for one symbol.
	row, pos := e.caret.row, e.caret.pos
	for count := min(3, pos); count > 0; count-- {
		src := char
		for i := pos - 1; i >= pos-count; i-- {
			if n := row.Nodes[i]; n.Kind == Symbol && (i == pos-count || !n.Space) {
				src = n.Src + src
			} else {
				src = ""
				break
			}
		}
		for _, s := range shorthands {
			if s[0] == src {
				space := row.Nodes[pos-count].Space
				row.remove(pos-count, pos)
				e.setCaret(row, pos-count)
				n := newSymbol(s[1], src)
				n.Space = space
				e.insert(n)
				return
			}
		}
	}
	e.insert(NewChar(char))
}

func (e *Editor) typeSpace() {
	if e.replaceName(false, true) {
		return
	}
	row, pos := e.caret.row, e.caret.pos
	if owner := row.owner; owner != nil && owner.isScript() && pos == len(row.Nodes) && pos > 0 {
		e.setCaret(owner.parent, owner.parent.index(owner)+1)
	}
}

// structures are the functions which are inserted when their name is typed.
func structureFor(name string, called bool) *Node {
	empty := func() *Row { return &Row{} }
	switch name {
	case "frac":
		return newNode(Frac, "", empty(), empty())
	case "binom":
		return newNode(Binom, "", empty(), empty())
	case "sqrt":
		return newNode(Root, "", empty())
	case "root":
		return newNode(Root, "", empty(), empty())
	case "mat":
		return NewGrid("mat", 2, 2)
	case "vec", "cases":
		return NewGrid(name, 2, 1)
	case "lr", "attach":
		return nil
	}
	if _, isSymbol := symbols.Lookup(name); isSymbol && !called && fences[name][0] == "" && !slices.Contains([]string{"hat", "grave", "acute", "macron", "breve", "caron", "diaer"}, name) {
		return nil
	}
	return NewStructure(name)
}

// NewGrid returns an empty matrix, vector or list of cases.
func NewGrid(name string, rows, cols int) *Node {
	n := newNode(Grid, name)
	cells := make([]*Row, rows*cols)
	for i := range cells {
		cells[i] = &Row{}
	}
	n.Cols = cols
	n.setSlots(cells)
	return n
}

// NewStructure returns an empty structure for the name of an accent, a style, a line or
// delimiters. It returns nil if there is none.
func NewStructure(name string) *Node {
	switch {
	case accents[name] != "":
		n := newNode(Accent, name, &Row{})
		n.Text = accents[name]
		return n
	case fences[name][0] != "":
		n := newFence(fences[name][0], fences[name][1], &Row{})
		n.Name = name
		return n
	case slices.Contains(styles, name):
		return newNode(Style, name, &Row{})
	case slices.Contains(overs, name):
		if strings.HasSuffix(name, "line") {
			return newNode(Over, name, &Row{})
		}
		return newNode(Over, name, &Row{}, &Row{})
	}
	return nil
}

// replaceName replaces the letters before the caret by the symbol, operator or structure
// with this name. called is set if they are followed by a parenthesis. If partial is set,
// the last letters are enough.
func (e *Editor) replaceName(called, partial bool) bool {
	row, pos := e.caret.row, e.caret.pos
	if e.HasSelection() {
		return false
	}
	start := pos
	for start > 0 {
		n := row.Nodes[start-1]
		if n.Kind != Symbol || len(n.Src) != 1 || !isWordRune(rune(n.Src[0])) && n.Src != "." {
			break
		}
		start--
		if n.Space {
			break
		}
	}
	for start < pos && !unicode.IsLetter(rune(row.Nodes[start].Src[0])) {
		start++
	}

	for i := start; i < pos-1; i++ {
		var name strings.Builder
		for _, n := range row.Nodes[i:pos] {
			name.WriteString(n.Src)
		}
		n := structureFor(name.String(), called)
		if n == nil {
			n = named(name.String())
		}
		if n != nil {
			e.save()
			n.Space = row.Nodes[i].Space
			row.remove(i, pos)
			e.setCaret(row, i)
			e.insert(n)
			e.fill(n, nil)
			return true
		}
		if !partial {
			break
		}
	}
	return false
}

// isOperand reports whether the symbol can be a part of a fraction, unlike e.g. +.
func (n *Node) isOperand() bool {
	if n.Kind == Symbol {
		r := []rune(n.Text)
		return len(r) > 0 && (unicode.IsLetter(r[0]) || unicode.IsDigit(r[0]) || strings.ContainsRune("∞∂∇∅ℏ", r[0]))
	}
	return n.canBeBase() && !n.isScript()
}

// operandStart returns the index of the first node which belongs to the operand before pos.
func (r *Row) operandStart(pos int) int {
	i := pos - 1
	if i > 0 && r.Nodes[i].isScript() {
		i--
	}
	if i < 0 || !r.Nodes[i].isOperand() {
		return pos
	}
	if r.Nodes[i].isDigit() {
		for i > 0 && !r.Nodes[i].Space && (r.Nodes[i-1].isDigit() || r.Nodes[i-1].Src == "." && i > 1 && r.Nodes[i-2].isDigit()) {
			i--
		}
		return i
	}
	if n := r.Nodes[i]; n.Kind == Fence && i > 0 && !n.Space {
		if f := r.Nodes[i-1]; f.Kind == Operator || f.Kind == Symbol && f.isOperand() && !f.isDigit() {
			i--
		}
	}
	return i
}

func (e *Editor) typeFraction() {
	e.save()
	num := e.takeSelection()
	if len(num) == 0 {
		row, pos := e.caret.row, e.caret.pos
		start := row.operandStart(pos)
		num = unparen(row.remove(start, pos))
		e.setCaret(row, start)
	}
	n := newNode(Frac, "", newRow(num...), &Row{})
	if len(num) > 0 {
		n.Space, num[0].Space = num[0].Space, false
	}
	e.insert(n)
	e.fill(n, nil)
}

// AddScripts adds scripts to the node before the caret, and moves the caret into the first
// one.
func (e *Editor) AddScripts(sub, sup bool) {
	e.save()
	row, _, to := e.Selection()
	e.setCaret(row, to)

	script := e.scriptAtCaret()
	var target *Row
	for slot, add := range []bool{Sub: sub, Sup: sup} {
		if !add {
			continue
		}
		if script.Slots[slot] == nil {
			script.setSlot(slot, &Row{})
		}
		if target == nil || !target.empty() {
			target = script.Slots[slot]
		}
	}
	if target != nil {
		e.setCaret(target, len(target.Nodes))
	}
}

// scriptAtCaret returns the script of the node before the caret. It is created if needed.
func (e *Editor) scriptAtCaret() *Node {
	row, pos := e.caret.row, e.caret.pos
	if pos > 0 && row.Nodes[pos-1].isScript() {
		return row.Nodes[pos-1]
	}
	if pos < len(row.Nodes) && row.Nodes[pos].isScript() {
		return row.Nodes[pos]
	}
	script := newScript()
	e.insert(script)
	return script
}

func (e *Editor) typePrime() {
	e.save()
	e.takeSelection()
	script := e.scriptAtCaret()
	script.Primes++
	e.setCaret(script.parent, script.parent.index(script)+1)
}

// Deleting

// isEmpty reports whether a structure has no content.
func (n *Node) isEmpty() bool {
	return n.Primes == 0 && !slices.ContainsFunc(n.Slots, func(r *Row) bool { return r != nil && !r.empty() })
}

// DeleteSelection removes the selected nodes, and reports whether there were any.
func (e *Editor) DeleteSelection() bool {
	if !e.HasSelection() {
		return false
	}
	e.save()
	e.takeSelection()
	return true
}

// Backspace deletes the selection or the node before the caret. The caret enters a
// structure with content instead of deleting it.
func (e *Editor) Backspace() {
	if e.DeleteSelection() {
		return
	}
	row, pos := e.caret.row, e.caret.pos
	if pos == 0 {
		e.leaveBackward()
		return
	}

	n := row.Nodes[pos-1]
	slots := n.order()
	switch {
	case n.Kind == Text && len([]rune(n.Text)) > 0:
		e.save()
		text := []rune(n.Text)
		n.Text, n.Src = string(text[:len(text)-1]), ""
		e.typing = n
	case n.isScript() && len(slots) == 0 && n.Primes > 1:
		e.save()
		n.Primes--
	case len(slots) == 0 || n.isEmpty():
		e.save()
		row.remove(pos-1, pos)
		e.setCaret(row, pos-1)
	default:
		last := slots[len(slots)-1]
		e.setCaret(last, len(last.Nodes))
	}
}

// leaveBackward handles the backspace key at the start of a slot.
func (e *Editor) leaveBackward() {
	slot := e.caret.row
	owner := slot.owner
	if owner == nil {
		return
	}
	row, at := owner.parent, owner.parent.index(owner)
	i := slices.Index(owner.Slots, slot)

	switch {
	case owner.isEmpty() && owner.Kind != Script:
		e.save()
		row.remove(at, at+1)
		e.setCaret(row, at)
	case owner.Kind == Script:
		if !slot.empty() {
			e.setCaret(row, at)
			return
		}
		e.save()
		owner.Slots[i] = nil
		if len(owner.order()) == 0 && owner.Primes == 0 {
			row.remove(at, at+1)
			at--
		}
		e.setCaret(row, at+1)
	case owner.Kind == Grid:
		start := i - i%owner.Cols
		empty := !slices.ContainsFunc(owner.Slots[start:start+owner.Cols], func(r *Row) bool { return !r.empty() })
		if empty && owner.Rows() > 1 {
			e.DeleteRow()
		} else if i > 0 {
			e.setCaret(owner.Slots[i-1], len(owner.Slots[i-1].Nodes))
		} else {
			e.setCaret(row, at)
		}
	default:
		// Keep only the content.
		e.save()
		row.remove(at, at+1)
		e.setCaret(row, at)
		caret := at
		for _, s := range owner.order() {
			if s == slot {
				caret = e.caret.pos
			}
			nodes := s.remove(0, len(s.Nodes))
			row.insert(e.caret.pos, nodes...)
			e.setCaret(row, e.caret.pos+len(nodes))
		}
		e.setCaret(row, caret)
	}
}

// Delete deletes the selection or the node after the caret.
func (e *Editor) Delete() {
	if e.DeleteSelection() {
		return
	}
	row, pos := e.caret.row, e.caret.pos
	if pos == len(row.Nodes) {
		if row.owner != nil {
			e.Move(Right, false)
		}
		return
	}
	n := row.Nodes[pos]
	if slots := n.order(); len(slots) > 0 && !n.isEmpty() {
		e.setCaret(slots[0], 0)
		return
	}
	e.save()
	row.remove(pos, pos+1)
	e.setCaret(row, pos)
}

// Grids

// Grid returns the innermost grid which contains the caret with its current cell, or nil.
func (e *Editor) Grid() (n *Node, cell int) {
	for row := e.caret.row; row.owner != nil; row = row.owner.parent {
		if row.owner.Kind == Grid {
			return row.owner, slices.Index(row.owner.Slots, row)
		}
	}
	return nil, 0
}

// AddRow inserts a row below the current one. It returns false outside of a grid.
func (e *Editor) AddRow() bool {
	n, cell := e.Grid()
	if n == nil {
		return false
	}
	e.save()
	at := (cell/n.Cols + 1) * n.Cols
	cells := NewGrid("", 1, n.Cols).Slots
	n.setSlots(slices.Insert(n.Slots, at, cells...))
	e.setCaret(cells[0], 0)
	return true
}

// AddColumn inserts a column after the current one. Only matrices can have several ones.
func (e *Editor) AddColumn() bool {
	n, cell := e.Grid()
	if n == nil || n.Name != "mat" {
		return false
	}
	e.save()
	col := cell%n.Cols + 1
	target := &Row{}
	for row := n.Rows() - 1; row >= 0; row-- {
		added := &Row{}
		if row == cell/n.Cols {
			added = target
		}
		n.Slots = slices.Insert(n.Slots, row*n.Cols+col, added)
	}
	n.Cols++
	n.setSlots(n.Slots)
	e.setCaret(target, 0)
	return true
}

// DeleteRow removes the current row of a grid with several rows.
func (e *Editor) DeleteRow() bool {
	n, cell := e.Grid()
	if n == nil || n.Rows() < 2 {
		return false
	}
	e.save()
	start := cell - cell%n.Cols
	n.Slots = slices.Delete(n.Slots, start, start+n.Cols)
	target := n.Slots[max(0, start-1)]
	e.setCaret(target, len(target.Nodes))
	return true
}

// DeleteColumn removes the current column of a grid with several columns.
func (e *Editor) DeleteColumn() bool {
	n, cell := e.Grid()
	if n == nil || n.Cols < 2 {
		return false
	}
	e.save()
	col := cell % n.Cols
	for row := n.Rows() - 1; row >= 0; row-- {
		n.Slots = slices.Delete(n.Slots, row*n.Cols+col, row*n.Cols+col+1)
	}
	n.Cols--
	target := n.Slots[cell/(n.Cols+1)*n.Cols+max(0, col-1)]
	e.setCaret(target, len(target.Nodes))
	return true
}

// UndoDepth returns the number of edits which can be undone.
func (e *Editor) UndoDepth() int { return len(e.undo) }

// InsertStructure inserts the nodes of a row, and moves the selection into the first empty
// slot. The caret is moved to the next one.
func (e *Editor) InsertStructure(row *Row) {
	nodes := cloneNodes(row.Nodes)
	if len(nodes) == 0 {
		return
	}
	e.save()
	selected := e.takeSelection()
	e.insert(nodes...)
	for _, n := range nodes {
		if slots := n.order(); len(slots) > 0 {
			if n.isScript() && len(selected) > 0 {
				// The selection follows, e.g. the terms of a sum.
				e.insert(selected...)
				e.setCaret(slots[0], 0)
				return
			}
			e.fill(n, selected)
			return
		}
	}
	e.insert(selected...)
}
