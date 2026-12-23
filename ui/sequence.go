package ui

import (
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/op"

	"acribo/keymap"
)

// keySequence takes the keyboard focus while the second key of a shortcut like Cmd+K F is
// expected, and returns it afterwards.
type keySequence struct {
	chat bool // the assistant had the focus
	// refocusAt is the time to return the focus. The text of the second key may arrive
	// after the key itself, and must not be typed into the editor.
	refocusAt time.Time
}

const refocusDelay = 80 * time.Millisecond

// runShortcuts executes the commands whose shortcuts are pressed.
func (hv *HomeView) runShortcuts(gtx C) {
	km, seq := hv.srv.Keymap(), &hv.sequence
	run := func(id keymap.ID) {
		if hv.palette.IsVisible() && id != keymap.SearchFiles && id != keymap.SearchText && id != keymap.CommandPalette {
			hv.closePalette()
		}
		hv.Run(id)
	}

	if hv.hasModal || hv.tour.IsVisible() {
		km.Cancel()
		return
	}
	if _, waiting := km.Waiting(); !waiting {
		var replacedBy []keymap.Scope
		if vw, ok := hv.CurrentView().(shortcutReplacer); ok {
			replacedBy = vw.ReplacesShortcuts(gtx)
		}
		for _, id := range km.Pressed(gtx, keymap.Global, nil, replacedBy...) {
			run(id)
		}
		if _, waiting := km.Waiting(); waiting {
			seq.chat = hv.assistant.Focused(gtx)
			seq.refocusAt = time.Time{}
		}
	}

	if _, waiting := km.Waiting(); waiting {
		id, text := km.Continue(gtx, seq)
		if id != "" {
			run(id)
		}
		if text != "" && hv.palette.IsVisible() {
			hv.palette.Type(text)
		}
		if _, waiting := km.Waiting(); !waiting {
			seq.refocusAt = gtx.Now.Add(refocusDelay)
		}
	}

	if seq.refocusAt.IsZero() {
		return
	}
	focused := gtx.Focused(seq)
	for {
		// Discard the text of the second key.
		if _, ok := gtx.Event(key.FocusFilter{Target: seq}, key.Filter{Focus: seq}); !ok {
			break
		}
	}
	if gtx.Now.Before(seq.refocusAt) {
		gtx.Execute(op.InvalidateCmd{At: seq.refocusAt})
		return
	}
	seq.refocusAt = time.Time{}
	if !focused {
		return // The command has moved the focus.
	}
	if seq.chat && hv.assistantVisible() {
		hv.assistant.Focus()
	} else {
		hv.focusEditor = true
	}
}

// layoutSequence registers the handler of the second key.
func (hv *HomeView) layoutSequence(gtx C) {
	if _, waiting := hv.srv.Keymap().Waiting(); waiting || !hv.sequence.refocusAt.IsZero() {
		event.Op(gtx.Ops, &hv.sequence)
	}
}
