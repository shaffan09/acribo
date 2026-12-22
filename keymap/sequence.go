package keymap

import (
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
)

const (
	// fallbackDelay is the time to wait for the second key if the first one is a shortcut
	// too, e.g. if the user binds a command to Cmd+K in addition to Cmd+K F.
	fallbackDelay = 500 * time.Millisecond
	// secondKeyTimeout is the time to wait for the second key otherwise.
	secondKeyTimeout = 3 * time.Second
)

// pending is the state of a shortcut with two keys.
type pending struct {
	// first is the pressed key, or the zero value if no second key is expected.
	first Chord
	// until is the time when the second key is not expected anymore.
	until time.Time
	// focused is set as soon as the tag passed to Continue has the focus.
	focused bool
	// editor is a command which is executed when the editor has the focus again.
	editor ID
}

// Waiting returns the pressed first key of a shortcut, and false if there is none.
func (km *Keymap) Waiting() (Chord, bool) {
	km.mu.RLock()
	defer km.mu.RUnlock()
	return km.pending.first, km.pending.first.Name != ""
}

// Cancel stops waiting for a second key.
func (km *Keymap) Cancel() {
	km.mu.Lock()
	defer km.mu.Unlock()
	km.pending = pending{}
}

func (km *Keymap) waitLocked(gtx layout.Context, first Chord) {
	timeout := secondKeyTimeout
	if km.lookupLocked(first) != "" {
		timeout = fallbackDelay
	}
	km.pending = pending{first: first, until: gtx.Now.Add(timeout)}
	gtx.Execute(op.InvalidateCmd{})
}

func (km *Keymap) lookupLocked(chord Chord) ID {
	for _, cmd := range commands {
		for _, c := range km.bindings[cmd.ID] {
			if c == chord {
				return cmd.ID
			}
		}
	}
	return ""
}

// Continue handles the second key while Waiting returns true. The tag gets the keyboard
// focus, so that the key is not typed into a text field. It has to be added to the
// operations of the frame.
//
// It returns the command to run in the global scope, if any. If this is the command of the
// first key only, text is what was typed in the meantime.
func (km *Keymap) Continue(gtx layout.Context, tag event.Tag) (id ID, text string) {
	km.mu.Lock()
	defer km.mu.Unlock()
	p := &km.pending
	if p.first.Name == "" {
		return "", ""
	}

	const anyModifier = key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper
	var second Chord
	for {
		e, ok := gtx.Event(key.FocusFilter{Target: tag}, key.Filter{Focus: tag, Optional: anyModifier})
		if !ok {
			break
		}
		switch e := e.(type) {
		case key.EditEvent:
			text += e.Text
		case key.Event:
			if chord, ok := ChordOf(e); ok && e.State == key.Press && second.Name == "" {
				second = chord
			}
		}
	}

	focused := gtx.Focused(tag)
	switch {
	case second.Name != "":
		id = km.lookupLocked(p.first.Followed(second))
		if id == "" && second.Modifiers == p.first.Modifiers {
			// The modifier of the first key may still be pressed.
			id = km.lookupLocked(p.first.Followed(Chord{Name: second.Name}))
		}
		if id != "" {
			text = ""
			break
		}
		if second.Name == key.NameEscape {
			km.pending = pending{}
			return "", ""
		}
		if id = km.lookupLocked(second); id != "" {
			text = ""
			break
		}
		id = km.lookupLocked(p.first)
	case p.focused && !focused:
		// Something else was clicked.
		km.pending = pending{}
		return "", ""
	case !gtx.Now.Before(p.until):
		id = km.lookupLocked(p.first)
	default:
		if !focused {
			gtx.Execute(key.FocusCmd{Tag: tag})
		}
		p.focused = focused
		gtx.Execute(op.InvalidateCmd{At: p.until})
		return "", ""
	}

	km.pending = pending{}
	if cmd, ok := Lookup(id); ok && cmd.Scope == Editor {
		km.pending.editor = id
		return "", ""
	}
	return id, text
}
