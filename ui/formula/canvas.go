package formula

import (
	"image"
	"image/color"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"looz.ws/typstify/typst/mathtree"
	"looz.ws/typstify/widgets"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

const (
	blinkInterval    = 500 * time.Millisecond
	maxBlinkDuration = 10 * time.Second
)

// Canvas is a widget to edit a formula by clicking and typing into it.
type Canvas struct {
	// Display shows the formula like in an own line.
	Display bool
	// Hint is displayed as long as the formula is empty.
	Hint string
	// Size is the font size.
	Size unit.Sp

	editor *mathtree.Editor
	fonts  Fonts
	layout *Layout
	// The layout was made for this state.
	layoutKey canvasKey

	click      gesture.Click
	drag       gesture.Drag
	dragging   bool
	focus      bool
	blinkStart time.Time
	// origin is the position of the formula in the widget.
	origin f32.Point
	scroll f32.Point

	input typedText
}

type canvasKey struct {
	editor   *mathtree.Editor
	revision int
	size     float32
	display  bool
}

// typedText is the last typed text. An input method may replace it while composing.
type typedText struct {
	text string
	// undoDepth is the number of edits before the text was typed, and revision is the
	// formula with it.
	undoDepth, revision int
	reported            key.Snippet
	caret               key.Caret
}

// SetFormula replaces the edited formula and the history.
func (c *Canvas) SetFormula(row *mathtree.Row) { c.editor = mathtree.NewEditor(row) }

// Editor returns the model of the formula.
func (c *Canvas) Editor() *mathtree.Editor {
	if c.editor == nil {
		c.SetFormula(&mathtree.Row{})
	}
	return c.editor
}

// Focus requests the keyboard focus.
func (c *Canvas) Focus() { c.focus = true }

// Update handles the input. It has to be called before the changed formula is used.
func (c *Canvas) Update(gtx C) {
	e := c.Editor()
	if c.focus {
		c.focus = false
		gtx.Execute(key.FocusCmd{Tag: c})
	}
	c.updatePointer(gtx)

	filters := []event.Filter{
		key.FocusFilter{Target: c},
		transfer.TargetFilter{Target: c, Type: "application/text"},
	}
	for _, name := range []key.Name{
		key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow, key.NameHome, key.NameEnd, key.NameTab,
		key.NameDeleteBackward, key.NameDeleteForward, key.NameReturn, key.NameEnter,
	} {
		filters = append(filters, key.Filter{Focus: c, Name: name, Optional: key.ModShift})
	}
	for _, name := range []key.Name{"A", "C", "X", "V"} {
		filters = append(filters, key.Filter{Focus: c, Name: name, Required: key.ModShortcut})
	}
	filters = append(filters,
		key.Filter{Focus: c, Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Focus: c, Name: "Y", Required: key.ModShortcut},
	)

	for {
		evt, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		c.blinkStart = gtx.Now
		switch evt := evt.(type) {
		case key.FocusEvent:
			c.input = typedText{}
		case key.EditEvent:
			c.typeText(evt)
		case key.Event:
			if evt.State == key.Press {
				c.input.text = ""
				c.command(gtx, evt)
			}
		case transfer.DataEvent:
			data := evt.Open()
			content, err := io.ReadAll(data)
			data.Close()
			if err == nil {
				c.paste(string(content))
			}
		}
	}
	if e.Revision() != c.input.revision {
		c.input.text = ""
	}
	c.reportInput(gtx)
}

func (c *Canvas) typeText(evt key.EditEvent) {
	e := c.editor
	length := utf8.RuneCountInString(c.input.text)
	if evt.Range.Start < evt.Range.End && length > 0 && e.Revision() == c.input.revision {
		// The input method replaces the end of the last text.
		for e.UndoDepth() > c.input.undoDepth {
			e.Undo()
		}
		kept := []rune(c.input.text)[:min(max(evt.Range.Start, 0), length)]
		c.input.text = string(kept) + evt.Text
	} else {
		c.input = typedText{text: evt.Text, undoDepth: e.UndoDepth(), reported: c.input.reported, caret: c.input.caret}
	}
	e.Type(c.input.text)
	c.input.revision = e.Revision()
}

// reportInput tells the input method about the last text and the position of the caret.
func (c *Canvas) reportInput(gtx C) {
	if !gtx.Focused(c) {
		return
	}
	length := utf8.RuneCountInString(c.input.text)
	snippet := key.Snippet{Range: key.Range{End: length}, Text: c.input.text}
	var caret key.Caret
	if c.layout != nil {
		if line, x, ok := c.layout.CaretAt(c.editor.Caret()); ok {
			caret = key.Caret{Pos: c.origin.Add(f32.Pt(x, line.Y)), Ascent: line.Ascent, Descent: line.Descent}
		}
	}
	if snippet == c.input.reported && caret == c.input.caret {
		return
	}
	c.input.reported, c.input.caret = snippet, caret
	gtx.Execute(key.SnippetCmd{Tag: c, Snippet: snippet})
	gtx.Execute(key.SelectionCmd{Tag: c, Range: key.Range{Start: length, End: length}, Caret: caret})
}

func (c *Canvas) paste(text string) {
	text = strings.TrimSpace(text)
	if inner, ok := strings.CutPrefix(text, "$"); ok && strings.HasSuffix(inner, "$") {
		text = strings.TrimSpace(strings.TrimSuffix(inner, "$"))
	}
	if err := c.editor.InsertSource(text); err != nil {
		c.editor.Type(text)
	}
}

func (c *Canvas) command(gtx C, evt key.Event) {
	e := c.editor
	extend := evt.Modifiers.Contain(key.ModShift)
	switch evt.Name {
	case key.NameLeftArrow:
		e.Move(mathtree.Left, extend)
	case key.NameRightArrow:
		e.Move(mathtree.Right, extend)
	case key.NameUpArrow:
		c.moveVertically(mathtree.Up, extend)
	case key.NameDownArrow:
		c.moveVertically(mathtree.Down, extend)
	case key.NameHome:
		e.Move(mathtree.Start, extend)
	case key.NameEnd:
		e.Move(mathtree.End, extend)
	case key.NameTab:
		if extend {
			e.Move(mathtree.PrevSlot, false)
		} else {
			e.Move(mathtree.NextSlot, false)
		}
	case key.NameDeleteBackward:
		e.Backspace()
	case key.NameDeleteForward:
		e.Delete()
	case key.NameReturn, key.NameEnter:
		e.Type("\n")
	case "A":
		e.SelectAll()
	case "C", "X":
		if source := e.SelectedSource(); source != "" {
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(source))})
			if evt.Name == "X" {
				e.DeleteSelection()
			}
		}
	case "V":
		gtx.Execute(clipboard.ReadCmd{Tag: c})
	case "Z":
		if extend {
			e.Redo()
		} else {
			e.Undo()
		}
	case "Y":
		e.Redo()
	}
}

func (c *Canvas) moveVertically(dir mathtree.Direction, extend bool) {
	if c.editor.Move(dir, extend) || c.layout == nil {
		return
	}
	row, pos := c.editor.Caret()
	if pos, ok := c.layout.Vertical(row, pos, dir == mathtree.Down); ok {
		c.editor.SetCaret(row, pos, extend)
	}
}

func (c *Canvas) updatePointer(gtx C) {
	moveTo := func(pos f32.Point, extend bool) {
		c.blinkStart = gtx.Now
		if c.layout == nil {
			return
		}
		if row, at := c.layout.Hit(pos.Sub(c.origin)); row != nil {
			c.editor.SetCaret(row, at, extend)
		}
	}
	for {
		evt, ok := c.click.Update(gtx.Source)
		if !ok {
			break
		}
		if evt.Kind != gesture.KindPress {
			continue
		}
		gtx.Execute(key.FocusCmd{Tag: c})
		moveTo(layout.FPt(evt.Position), evt.Modifiers.Contain(key.ModShift))
		c.dragging = true
		if evt.NumClicks == 2 {
			row, _ := c.editor.Caret()
			c.editor.SetCaret(row, 0, false)
			c.editor.SetCaret(row, len(row.Nodes), true)
			c.dragging = false
		} else if evt.NumClicks > 2 {
			c.editor.SelectAll()
			c.dragging = false
		}
	}
	for {
		evt, ok := c.drag.Update(gtx.Metric, gtx.Source, gesture.Both)
		if !ok {
			break
		}
		switch evt.Kind {
		case pointer.Drag:
			if c.dragging {
				moveTo(evt.Position, true)
			}
		case pointer.Release, pointer.Cancel:
			c.dragging = false
		}
	}
}

// ThemeColors returns the colors of a formula for the theme.
func ThemeColors(th *theme.Theme) Colors {
	return Colors{Text: th.Fg, Muted: widgets.FaintColor(th), Accent: misc.WithAlpha(th.ContrastBg, 0xb0), Fill: misc.WithAlpha(th.ContrastBg, 0x18)}
}

// Layout displays the formula in the center of the available area.
func (c *Canvas) Layout(gtx C, th *theme.Theme) D {
	c.Update(gtx)
	size := gtx.Constraints.Max
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()

	e := c.editor
	state := canvasKey{editor: e, revision: e.Revision(), size: float32(gtx.Sp(c.Size)), display: c.Display}
	if c.layout == nil || c.layoutKey != state {
		c.layout = c.fonts.Layout(th.Shaper, e.Root(), Style{Size: state.size, Display: c.Display, Editing: true})
		c.layoutKey = state
	}
	c.place(size)

	pointer.CursorText.Add(gtx.Ops)
	semantic.Editor.Add(gtx.Ops)
	event.Op(gtx.Ops, c)
	key.InputHintOp{Tag: c, Hint: key.HintText}.Add(gtx.Ops)
	c.click.Add(gtx.Ops)
	c.drag.Add(gtx.Ops)

	if len(e.Root().Nodes) == 0 && c.Hint != "" {
		c.layoutHint(gtx, th)
	}

	defer op.Affine(f32.AffineId().Offset(c.origin)).Push(gtx.Ops).Pop()
	focused := gtx.Focused(c)
	c.paintSelection(gtx, th, focused)
	c.layout.Paint(gtx.Ops, th.Shaper, ThemeColors(th))
	if focused {
		c.paintCaret(gtx, th)
		c.reportInput(gtx)
	}
	return D{Size: size}
}

// place centers the formula. If it is too large, the part with the caret is displayed.
func (c *Canvas) place(size image.Point) {
	content := layout.FPt(c.layout.Size())
	view := layout.FPt(size)
	const margin = 12
	line, x, ok := c.layout.CaretAt(c.editor.Caret())

	axis := func(scroll *float32, content, view, from, to float32) float32 {
		if content+2*margin <= view {
			*scroll = 0
			return (view - content) / 2
		}
		if ok {
			*scroll = min(max(*scroll, to-view+margin), from-margin)
		}
		*scroll = min(max(*scroll, -margin), content-view+margin)
		return -*scroll
	}
	c.origin = f32.Pt(
		float32(math.Round(float64(axis(&c.scroll.X, content.X, view.X, x, x)))),
		float32(math.Round(float64(axis(&c.scroll.Y, content.Y, view.Y, line.Y-line.Ascent, line.Y+line.Descent)))),
	)
}

func (c *Canvas) layoutHint(gtx C, th *theme.Theme) {
	gtx.Constraints.Min = image.Point{}
	macro := op.Record(gtx.Ops)
	lb := material.Label(th.Theme, th.TextSize, c.Hint)
	lb.Color = widgets.FaintColor(th)
	dims := lb.Layout(gtx)
	call := macro.Stop()
	size := gtx.Constraints.Max
	defer op.Offset(image.Pt((size.X-dims.Size.X)/2, size.Y-dims.Size.Y-gtx.Dp(unit.Dp(14)))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

func fillRect(ops *op.Ops, x0, y0, x1, y1 float32, fill color.NRGBA) {
	round := func(v float32) int { return int(math.Round(float64(v))) }
	paint.FillShape(ops, fill, clip.Rect(image.Rect(round(x0), round(y0), round(x1), round(y1))).Op())
}

func (c *Canvas) paintSelection(gtx C, th *theme.Theme, focused bool) {
	row, from, to := c.editor.Selection()
	if from == to {
		// Mark the slot with the caret.
		if line, _, ok := c.layout.CaretAt(c.editor.Caret()); ok && focused && line.Row.Owner() != nil && len(line.Row.Nodes) > 0 {
			margin := c.layout.margin
			fillRect(gtx.Ops, line.Stops[0]+margin-2, line.Y-line.Ascent-1, line.Stops[len(line.Stops)-1]+margin+2, line.Y+line.Descent+1, misc.WithAlpha(th.ContrastBg, 0x18))
		}
		return
	}
	alpha := uint8(0x30)
	if focused {
		alpha = 0x50
	}
	for _, line := range c.layout.lines {
		last := line.From + len(line.Stops) - 1
		if line.Row != row || last < from || line.From > to {
			continue
		}
		left := line.Stops[max(from, line.From)-line.From] + c.layout.margin
		right := line.Stops[min(to, last)-line.From] + c.layout.margin
		y := line.Y + c.layout.ascent + c.layout.margin
		fillRect(gtx.Ops, left, y-line.Ascent-1, right, y+line.Descent+1, misc.WithAlpha(th.ContrastBg, alpha))
	}
}

func (c *Canvas) paintCaret(gtx C, th *theme.Theme) {
	if !Blink(gtx, c.blinkStart) {
		return
	}
	line, x, ok := c.layout.CaretAt(c.editor.Caret())
	if !ok {
		return
	}
	width := float32(max(1, gtx.Dp(unit.Dp(1.5))))
	fillRect(gtx.Ops, x-width/2, line.Y-line.Ascent-1, x+width/2, line.Y+line.Descent+1, th.ContrastBg)
}

// Blink reports whether a caret is visible, and requests the frame for its next change.
func Blink(gtx C, start time.Time) bool {
	elapsed := gtx.Now.Sub(start)
	if elapsed >= maxBlinkDuration {
		return true
	}
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(blinkInterval - elapsed%blinkInterval)})
	return elapsed%(2*blinkInterval) < blinkInterval
}
