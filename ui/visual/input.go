package visual

import (
	"io"
	"runtime"
	"strings"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"github.com/oligo/gioview/theme"

	"acribo/keymap"
	"acribo/typst/markup"
	"acribo/typst/richdoc"
)

// ime is the text which is known by the input method. It is the visible text of the block
// with the caret.
type ime struct {
	block     int
	snippet   key.Snippet
	selection key.Range
	caret     key.Caret
	// next is the position after the last typed text, for more text in the same frame.
	next int
}

// report is the state which was sent to the input method last.
type report struct {
	snippet   key.Snippet
	selection key.Range
	caret     key.Caret
}

// placeholder is reported for elements which are not text.
const placeholder = "\uFFFC"

// blockText returns the visible text of a block, and the start of each item in it.
func (v *View) blockText(block int) (string, []int) {
	b := &v.doc.Blocks[block]
	switch {
	case b.Kind.IsAtom():
		return placeholder, []int{0, 1}
	case b.Kind.IsCode():
		source := v.doc.Source(block)
		starts := make([]int, utf8.RuneCountInString(source)+1)
		for i := range starts {
			starts[i] = i
		}
		return source, starts
	}
	var text strings.Builder
	starts := []int{0}
	for _, it := range v.doc.Items(block) {
		s := it.Text
		if !it.IsText() && it.Kind != markup.SoftBreak && it.Kind != markup.LineBreak {
			s = placeholder
		}
		text.WriteString(s)
		starts = append(starts, starts[len(starts)-1]+utf8.RuneCountInString(s))
	}
	return text.String(), starts
}

func (v *View) updateIME() {
	at := v.doc.PosAt(v.caret)
	text, starts := v.blockText(at.Block)
	v.ime.block = at.Block
	v.ime.snippet = key.Snippet{Range: key.Range{End: utf8.RuneCountInString(text)}, Text: text}
	caret := starts[at.Index]
	v.ime.selection = key.Range{Start: caret, End: caret}
	if anchor := v.doc.PosAt(v.anchor); anchor.Block == at.Block {
		v.ime.selection.End = starts[anchor.Index]
	}
}

// reportInput tells the input method about the text around the caret.
func (v *View) reportInput(gtx C, th *theme.Theme) {
	v.updateIME()
	at := v.doc.PosAt(v.caret)
	b := v.layoutBlock(gtx, th, at.Block)
	l, x := b.caret(at.Index)
	v.ime.caret = key.Caret{Pos: f32.Pt(x+b.x+float32(v.left), l.y+b.y+float32(v.tops[v.groupOf[at.Block]])), Ascent: l.ascent, Descent: l.descent}
	next := report{v.ime.snippet, v.ime.selection, v.ime.caret}
	if v.reported.snippet != next.snippet {
		gtx.Execute(key.SnippetCmd{Tag: v, Snippet: next.snippet})
	}
	if v.reported.selection != next.selection || v.reported.caret != next.caret {
		gtx.Execute(key.SelectionCmd{Tag: v, Range: next.selection, Caret: next.caret})
	}
	v.reported = next
}

// offsetsOf returns the offsets for a range which is used by the input method.
func (v *View) offsetsOf(r key.Range) (start, end int) {
	isCaret := r.Start == r.End && r.Start == v.ime.next
	if r == v.ime.selection || isCaret || v.ime.block >= len(v.doc.Blocks) {
		return min(v.caret, v.anchor), max(v.caret, v.anchor)
	}
	_, starts := v.blockText(v.ime.block)
	find := func(pos int) int {
		index := 0
		for index+1 < len(starts) && starts[index+1] <= pos {
			index++
		}
		return v.doc.Offset(richdoc.Pos{Block: v.ime.block, Index: index})
	}
	start, end = find(r.Start), find(r.End)
	return min(start, end), max(start, end)
}

func (v *View) onEdit(evt key.EditEvent) {
	start, end := v.offsetsOf(evt.Range)
	if start == end && v.finishReference(evt.Text) {
		start, end = v.caret, v.caret
	}
	if v.typeText(start, end, evt.Text) {
		v.openSuggest(evt.Text)
	}
	v.updateSuggest()
	next := min(evt.Range.Start, evt.Range.End) + utf8.RuneCountInString(evt.Text)
	v.updateIME()
	v.ime.next = next
}

func (v *View) update(gtx C, th *theme.Theme) {
	if v.focus {
		v.focus = false
		gtx.Execute(key.FocusCmd{Tag: v})
	}
	for _, action := range v.actions {
		action(gtx)
	}
	v.actions = nil
	v.updateSuggestPointer(gtx)
	v.updatePointer(gtx, th)

	for _, id := range v.host.Keymap.Pressed(gtx, keymap.Visual, v) {
		v.Run(id)
	}
	for _, id := range v.host.Keymap.Pressed(gtx, keymap.Editor, v) {
		v.host.Run(gtx, id)
		v.sync()
	}

	const all = key.ModShift | key.ModShortcut | key.ModShortcutAlt | key.ModCtrl
	filters := []event.Filter{
		key.FocusFilter{Target: v},
		transfer.TargetFilter{Target: v, Type: "application/text"},
		key.Filter{Focus: v, Name: key.NameReturn, Optional: key.ModShift | key.ModShortcut},
		key.Filter{Focus: v, Name: key.NameEnter, Optional: key.ModShift | key.ModShortcut},
		key.Filter{Focus: v, Name: key.NameTab, Optional: key.ModShift},
		key.Filter{Focus: v, Name: key.NameDeleteBackward, Optional: all},
		key.Filter{Focus: v, Name: key.NameDeleteForward, Optional: all},
		key.Filter{Focus: v, Name: key.NameEscape},
		key.Filter{Focus: v, Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Focus: v, Name: "Y", Required: key.ModShortcut},
	}
	for _, name := range []key.Name{"A", "C", "X", "V"} {
		filters = append(filters, key.Filter{Focus: v, Name: name, Required: key.ModShortcut})
	}
	for _, name := range []key.Name{
		key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow, key.NameHome, key.NameEnd, key.NamePageUp, key.NamePageDown,
	} {
		filters = append(filters, key.Filter{Focus: v, Name: name, Optional: all})
	}

	for {
		evt, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		v.blinkStart = gtx.Now
		switch evt := evt.(type) {
		case key.FocusEvent:
			v.reported = report{}
			v.updateIME()
			v.ime.next = -1
			if evt.Focus {
				gtx.Execute(key.SoftKeyboardCmd{Show: true})
			} else {
				v.suggest.close()
			}
		case key.EditEvent:
			v.onEdit(evt)
		case key.SelectionEvent:
			if r := key.Range(evt); r != v.ime.selection {
				_, starts := v.blockText(v.ime.block)
				limit := func(pos int) int { return min(max(pos, 0), starts[len(starts)-1]) }
				v.ime.next = -1
				caret, _ := v.offsetsOf(key.Range{Start: limit(r.Start), End: limit(r.Start)})
				anchor, _ := v.offsetsOf(key.Range{Start: limit(r.End), End: limit(r.End)})
				v.selectRange(caret, anchor)
			}
		case key.Event:
			if evt.State == key.Press {
				if !v.suggestKey(evt.Name) {
					v.command(gtx, th, evt)
					v.updateSuggest()
				}
				v.updateIME()
				v.ime.next = -1
			}
		case transfer.DataEvent:
			data := evt.Open()
			content, err := io.ReadAll(data)
			data.Close()
			if err == nil {
				v.apply(v.doc.Paste(v.anchor, v.caret, string(content)))
			}
		}
	}
}

// Run executes a command of the visual scope.
func (v *View) Run(id keymap.ID) {
	switch id {
	case keymap.Bold:
		v.toggleStyle(markup.Bold)
	case keymap.Italic:
		v.toggleStyle(markup.Italic)
	case keymap.Underline:
		v.toggleStyle(markup.Underline)
	case keymap.MoveUp, keymap.MoveDown:
		v.move(id == keymap.MoveDown)
	case keymap.MoveLeft:
		v.moveColumn(-1)
	case keymap.MoveRight:
		v.moveColumn(1)
	case keymap.Duplicate:
		v.apply(v.doc.Duplicate(v.anchor, v.caret))
	}
}

func (v *View) command(gtx C, th *theme.Theme, evt key.Event) {
	extend := evt.Modifiers.Contain(key.ModShift)
	isMac := runtime.GOOS == "darwin"
	byWord := evt.Modifiers.Contain(key.ModShortcutAlt)
	toEnd := isMac && evt.Modifiers.Contain(key.ModShortcut) // of the line, or of the document
	at := v.doc.PosAt(v.caret)
	selected := v.caret != v.anchor

	if evt.Name != key.NameUpArrow && evt.Name != key.NameDownArrow && evt.Name != key.NamePageUp && evt.Name != key.NamePageDown {
		v.goalX = -1
	}

	switch evt.Name {
	case key.NameLeftArrow, key.NameRightArrow:
		forward := evt.Name == key.NameRightArrow
		switch {
		case toEnd:
			v.moveTo(v.lineEnd(gtx, th, at, forward), extend)
		case byWord && forward:
			v.moveTo(v.doc.NextWord(at), extend)
		case byWord:
			v.moveTo(v.doc.PrevWord(at), extend)
		case selected && !extend && forward:
			v.moveTo(v.doc.PosAt(max(v.caret, v.anchor)), false)
		case selected && !extend:
			v.moveTo(v.doc.PosAt(min(v.caret, v.anchor)), false)
		case forward:
			v.moveTo(v.doc.Next(at), extend)
		default:
			v.moveTo(v.doc.Prev(at), extend)
		}
	case key.NameUpArrow, key.NameDownArrow:
		down := evt.Name == key.NameDownArrow
		switch {
		case toEnd && down:
			v.moveTo(v.doc.End(), extend)
		case toEnd:
			v.moveTo(richdoc.Pos{}, extend)
		default:
			next, ok := v.vertical(gtx, th, at, down)
			if !ok && !extend && v.doc.Blocks[at.Block].Element != nil {
				// There is no place next to the element yet.
				v.apply(v.doc.AddParagraph(at.Block, down))
				return
			}
			v.moveTo(next, extend)
		}
	case key.NamePageUp, key.NamePageDown:
		for range max(v.size.Y/gtx.Sp(th.TextSize*2), 1) {
			at, _ = v.vertical(gtx, th, at, evt.Name == key.NamePageDown)
		}
		v.moveTo(at, extend)
	case key.NameHome, key.NameEnd:
		end := evt.Name == key.NameEnd
		switch {
		case !evt.Modifiers.Contain(key.ModShortcut):
			v.moveTo(v.lineEnd(gtx, th, at, end), extend)
		case end:
			v.moveTo(v.doc.End(), extend)
		default:
			v.moveTo(richdoc.Pos{}, extend)
		}

	case key.NameReturn, key.NameEnter:
		if evt.Modifiers.Contain(key.ModShortcut) {
			v.apply(v.doc.AddParagraph(at.Block, !extend))
			return
		}
		if extend {
			v.typeText(min(v.caret, v.anchor), max(v.caret, v.anchor), "\n")
			return
		}
		if selected && !v.apply(v.doc.Delete(v.anchor, v.caret)) {
			return
		}
		v.apply(v.doc.Enter(v.caret))
	case key.NameTab:
		delta := 1
		if extend {
			delta = -1
		}
		b := &v.doc.Blocks[at.Block]
		if b.Element != nil && b.Part.RowSpan > 0 {
			v.apply(v.doc.NextCell(at.Block, delta))
			return
		}
		if b.Kind.IsCode() && !extend && !selected {
			v.typeText(v.caret, v.caret, "  ")
			return
		}
		v.apply(v.doc.Indent(v.anchor, v.caret, delta))
	case key.NameDeleteBackward:
		start := v.anchor
		if toEnd && !selected {
			start = v.doc.Offset(v.lineEnd(gtx, th, at, false))
		}
		v.apply(v.doc.Backspace(start, v.caret, byWord))
	case key.NameDeleteForward:
		v.apply(v.doc.DeleteForward(v.anchor, v.caret, byWord))
	case key.NameEscape:
		if v.find.open {
			v.closeFind()
			return
		}
		v.selectRange(v.caret, v.caret)

	case "A":
		v.selectAll(at)
	case "C", "X":
		v.copy(gtx, evt.Name == "X")
	case "V":
		if v.editor.CanEdit() {
			gtx.Execute(clipboard.ReadCmd{Tag: v})
		}
	case "Z":
		if extend {
			v.redo()
		} else {
			v.undo()
		}
	case "Y":
		v.redo()
	}
}

// selectAll selects the code of a block first, and the whole document after that.
func (v *View) selectAll(at richdoc.Pos) {
	start, end := richdoc.Pos{}, v.doc.End()
	b := &v.doc.Blocks[at.Block]
	isPart := b.Kind.IsCode() || b.Element != nil && b.Kind.IsText() && v.doc.Len(at.Block) > 0
	if isPart && (min(v.caret, v.anchor) > b.Start || max(v.caret, v.anchor) < b.End) {
		start, end = richdoc.Pos{Block: at.Block}, richdoc.Pos{Block: at.Block, Index: v.doc.Len(at.Block)}
	}
	v.selectRange(v.doc.Offset(end), v.doc.Offset(start))
}

// lineEnd returns the start or the end of the displayed line.
func (v *View) lineEnd(gtx C, th *theme.Theme, at richdoc.Pos, end bool) richdoc.Pos {
	l := v.layoutBlock(gtx, th, at.Block)
	if len(l.lines) == 0 {
		if end {
			return richdoc.Pos{Block: at.Block, Index: 1}
		}
		return richdoc.Pos{Block: at.Block}
	}
	n := l.lineOf(at.Index)
	index := l.lines[n].from
	if end {
		if index = l.lines[n].to(); n+1 < len(l.lines) && l.lines[n+1].from == index {
			index-- // The caret would be in the next line.
		}
	}
	return richdoc.Pos{Block: at.Block, Index: min(index, v.doc.Len(at.Block))}
}

// vertical returns the closest position in the previous or in the next line, and false if
// there is none.
func (v *View) vertical(gtx C, th *theme.Theme, at richdoc.Pos, down bool) (richdoc.Pos, bool) {
	l := v.layoutBlock(gtx, th, at.Block)
	if v.goalX < 0 {
		_, x := l.caret(at.Index)
		v.goalX = x + l.x
	}
	n := 0
	if len(l.lines) > 0 {
		n = l.lineOf(at.Index)
	}
	if down {
		n++
	} else {
		n--
	}
	block := at.Block
	if n < 0 || n >= len(l.lines) {
		var ok bool
		if block, ok = v.blockBelow(gtx, th, block, down); !ok {
			if down {
				return richdoc.Pos{Block: at.Block, Index: v.doc.Len(at.Block)}, false
			}
			return richdoc.Pos{Block: at.Block}, false
		}
		l = v.layoutBlock(gtx, th, block)
		n = 0
		if !down {
			n = len(l.lines) - 1
		}
	}
	x := v.goalX - l.x
	if len(l.lines) == 0 {
		return richdoc.Pos{Block: block, Index: l.hit(f32.Pt(x, 0))}, true
	}
	return richdoc.Pos{Block: block, Index: min(l.indexAt(n, x), v.doc.Len(block))}, true
}

// blockBelow returns the closest block below or above another one, at the horizontal position
// of the caret.
func (v *View) blockBelow(gtx C, th *theme.Theme, block int, down bool) (int, bool) {
	closest := func(index int, limit float32) (int, bool) {
		l := v.layoutGroup(gtx, th, index)
		best, found := 0, false
		y := float32(0)
		for i := range l.blocks {
			area := l.blocks[i].area
			top := area.y0
			if !down {
				top = -area.y1
			}
			if top < limit-0.5 {
				continue
			}
			isCloser := !found || top < y-0.5
			if !isCloser && top < y+0.5 {
				middle := f32.Pt(v.goalX, area.y0)
				isCloser = area.distance(middle) < l.blocks[best].area.distance(f32.Pt(v.goalX, l.blocks[best].area.y0))
			}
			if isCloser {
				best, found, y = i, true, top
			}
		}
		return v.groups[index].first + best, found
	}

	index := v.groupOf[block]
	area := v.layoutBlock(gtx, th, block).area
	limit := area.y1
	if !down {
		limit = -area.y0
	}
	if next, ok := closest(index, limit); ok {
		return next, true
	}
	if down {
		index++
	} else {
		index--
	}
	if index < 0 || index >= len(v.groups) {
		return 0, false
	}
	return closest(index, float32(-1e9))
}

func (v *View) updatePointer(gtx C, th *theme.Theme) {
	posAt := func(p f32.Point) richdoc.Pos {
		block, at := v.hit(gtx, th, p)
		index := v.layoutBlock(gtx, th, block).hit(at)
		return richdoc.Pos{Block: block, Index: min(index, v.doc.Len(block))}
	}
	for {
		evt, ok := gtx.Event(pointer.Filter{Target: v, Kinds: pointer.Move | pointer.Leave | pointer.Press})
		if !ok {
			break
		}
		if evt, ok := evt.(pointer.Event); ok {
			v.hover = evt.Position
			if evt.Kind == pointer.Press && evt.Buttons == pointer.ButtonSecondary {
				v.openMenu(gtx, th, evt.Position, posAt(evt.Position))
			}
		}
	}
	for {
		evt, ok := v.click.Update(gtx.Source)
		if !ok {
			break
		}
		at := layout.FPt(evt.Position)
		border, isBorder := v.borderAt(gtx, at)
		isBorder = isBorder && v.editor.CanEdit()
		switch {
		case isBorder && evt.Kind == gesture.KindPress && evt.NumClicks == 1:
			gtx.Execute(key.FocusCmd{Tag: v})
			v.dragging, v.resizing = false, &border
		case isBorder && evt.Kind == gesture.KindPress && evt.NumClicks == 2:
			v.resizing = nil
			v.changeColumn(border, "auto")
		case isBorder:
		case evt.Kind == gesture.KindClick && evt.NumClicks == 1 && v.caret == v.anchor && evt.Modifiers == 0:
			if offset, ok := v.formulaAt(gtx, th, at); ok && v.editor.CanEdit() {
				v.host.EditFormula(offset)
			}
		case evt.Kind != gesture.KindPress:
		case evt.NumClicks == 1:
			gtx.Execute(key.FocusCmd{Tag: v})
			v.blinkStart, v.goalX = gtx.Now, -1
			p := posAt(at)
			if evt.Modifiers.Contain(key.ModShortcut) {
				if v.followLabel(p) {
					v.dragging = false
					continue
				}
				if url := v.linkAt(p); url != "" {
					v.host.OpenLink(url)
					continue
				}
			}
			v.moveTo(p, evt.Modifiers.Contain(key.ModShift))
			v.dragging, v.pressed = true, at
		case evt.NumClicks == 2:
			v.dragging = false
			if v.showChip(gtx, th, at) || v.editObject(posAt(at).Block) {
				continue
			}
			start, end := v.doc.WordAt(posAt(at))
			v.selectRange(v.doc.Offset(end), v.doc.Offset(start))
		default:
			v.dragging = false
			block := posAt(at).Block
			v.selectRange(v.doc.Offset(richdoc.Pos{Block: block, Index: v.doc.Len(block)}), v.doc.Offset(richdoc.Pos{Block: block}))
		}
	}
	for {
		evt, ok := v.drag.Update(gtx.Metric, gtx.Source, gesture.Both)
		if !ok {
			break
		}
		switch evt.Kind {
		case pointer.Drag:
			if v.resizing != nil {
				v.resizing.x = evt.Position.X - float32(v.left)
				continue
			}
			if v.dragging && (v.caret != v.anchor || distance(evt.Position, v.pressed) > 3) {
				v.moveTo(posAt(evt.Position), true)
			}
		case pointer.Release, pointer.Cancel:
			v.dragging = false
			if r := v.resizing; r != nil {
				v.resizing = nil
				if evt.Kind == pointer.Release && r.x != r.border {
					v.setColumnWidth(gtx, *r)
				}
			}
		}
	}
}

func distance(a, b f32.Point) float32 {
	d := a.Sub(b)
	return max(d.X, -d.X) + max(d.Y, -d.Y)
}

func (v *View) linkAt(p richdoc.Pos) string {
	if !v.doc.Blocks[p.Block].Kind.IsText() || p.Index >= v.doc.Len(p.Block) {
		return ""
	}
	return v.doc.Items(p.Block)[p.Index].URL
}

// showChip shows the source code of an element which can't be edited here.
func (v *View) showChip(gtx C, th *theme.Theme, p f32.Point) bool {
	block, at := v.hit(gtx, th, p)
	if !v.doc.Blocks[block].Kind.IsText() {
		return false
	}
	piece, ok := v.layoutBlock(gtx, th, block).pieceAt(at)
	if !ok || !piece.chip {
		return false
	}
	it := v.doc.Items(block)[piece.from]
	if v.host.EditNote != nil && it.Kind == markup.Comment && markup.IsNote(it.Text) {
		v.host.EditNote(it.Start)
		return true
	}
	if note, ok := footnoteText(it.Text); ok {
		v.editFootnote(it.Start, it.End, note)
		return true
	}
	if c, ok := v.citationIn(it); ok && v.host.Cite != nil && v.editor.CanEdit() {
		v.host.Cite(c.Start, c.End, &c)
		return true
	}
	v.host.ShowSource(it.Start, it.End)
	return true
}
