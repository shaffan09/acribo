package editor

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gvcode"

	"acribo/service/settings"
)

// This file has the functions to change the text by other views, like the visual editor. The
// text is edited in the same way as by typing, with the same history.

// Prepare updates the editor without showing it. It has to be called in every frame while
// another view displays the text.
func (me *TextEditor) Prepare(gtx layout.Context, th *theme.Theme, settings *settings.EditorSettings) {
	me.update(gtx, th)
	if me.laidOut {
		return
	}
	// The text can only be changed after it is laid out.
	gtx.Ops = new(op.Ops)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y))
	me.layoutEditor(gtx, th, settings)
}

// Revision changes whenever the text is changed.
func (me *TextEditor) Revision() int { return me.revision }

// ReadOnly reports whether the text can't be changed.
func (me *TextEditor) ReadOnly() bool { return me.state.Mode() == gvcode.ModeReadOnly }

// IsReady reports whether the text was displayed. It can't be changed before.
func (me *TextEditor) IsReady() bool { return me.laidOut }

// CanEdit reports whether the text can be changed with ApplyEdit.
func (me *TextEditor) CanEdit() bool { return me.laidOut && !me.ReadOnly() }

// ApplyEdit replaces the text between two offsets and moves the caret. All offsets are in
// runes, and caret is an offset in the new text. It is undone in one step, but single
// characters which are typed one after another are undone together.
func (me *TextEditor) ApplyEdit(start, end int, text string, caret int) bool {
	if !me.CanEdit() || start < 0 || end < start || end > me.state.Len() {
		return false
	}
	switch {
	case start == end && text == "":
		return false
	case start == end:
		me.state.SetCaret(start, start)
		me.state.Insert(text)
	default:
		me.state.ReplaceAll([]gvcode.TextRange{{Start: start, End: end}}, gvcode.StripLineEnding(text))
	}
	me.state.SetCaret(caret, caret)
	return me.changed(true)
}

// Undo reverts the last change.
func (me *TextEditor) Undo() bool {
	if !me.CanEdit() {
		return false
	}
	positions, ok := me.state.TextView().Undo()
	if ok && len(positions) > 0 {
		last := positions[len(positions)-1]
		me.state.SetCaret(last.End, last.Start)
	}
	return me.changed(ok)
}

// Redo reverts the last call of Undo.
func (me *TextEditor) Redo() bool {
	if !me.CanEdit() {
		return false
	}
	positions, ok := me.state.TextView().Redo()
	if ok && len(positions) > 0 {
		last := positions[len(positions)-1]
		me.state.SetCaret(last.End, last.Start)
	}
	return me.changed(ok)
}

func (me *TextEditor) changed(ok bool) bool {
	if ok {
		me.state.TextView().Changed() // Otherwise the next update reports it again.
		me.handleTextChange()
		me.notifyCaret()
	}
	return ok
}

// SetSelection moves the caret to start, and the other end of the selection to end.
func (me *TextEditor) SetSelection(start, end int) {
	if s, e := me.state.Selection(); s == start && e == end {
		return
	}
	me.state.SetCaret(start, end)
	me.notifyCaret()
}

func (me *TextEditor) notifyCaret() {
	if start, end := me.state.Selection(); start == end && me.laidOut && me.listeners.OnSelectChange != nil {
		line, col := me.state.CaretPos()
		me.listeners.OnSelectChange(gvcode.Position{Line: line, Column: col})
	}
}
