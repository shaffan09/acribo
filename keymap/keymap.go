package keymap

import (
	"fmt"
	"log"
	"maps"
	"slices"
	"sync"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
)

// Keymap maps chords to commands. It is safe for concurrent use.
type Keymap struct {
	mu        sync.RWMutex
	bindings  map[ID][]Chord
	overrides map[string][]string
	version   int
	suspended bool
	pending   pending
	onChange  func(overrides map[string][]string) error
}

// New returns a keymap with the default bindings, replaced by overrides. An empty list
// removes the shortcuts of a command. Invalid overrides are ignored.
func New(overrides map[string][]string) *Keymap {
	km := &Keymap{}
	km.bindings, km.overrides = resolve(overrides)
	return km
}

// SetOverrides replaces the customized shortcuts, e.g. after they were changed in another
// window. They are not saved.
func (km *Keymap) SetOverrides(overrides map[string][]string) {
	bindings, valid := resolve(overrides)

	km.mu.Lock()
	defer km.mu.Unlock()
	if maps.EqualFunc(bindings, km.bindings, slices.Equal) {
		return
	}
	km.bindings, km.overrides = bindings, valid
	km.version++
}

// resolve returns the shortcuts of all commands, and the valid overrides.
func resolve(overrides map[string][]string) (map[ID][]Chord, map[string][]string) {
	bindings := make(map[ID][]Chord)
	valid := make(map[string][]string)

	for _, cmd := range commands {
		bindings[cmd.ID] = parseAll(cmd.Defaults)
	}

	for id, texts := range overrides {
		if _, ok := bindings[ID(id)]; !ok {
			// Keep it, it may belong to another version of the application.
			valid[id] = texts
			continue
		}
		chords := parseAll(texts)
		if len(chords) == 0 && len(texts) > 0 {
			continue
		}
		bindings[ID(id)] = chords
		valid[id] = texts
	}
	return bindings, valid
}

func parseAll(texts []string) []Chord {
	var chords []Chord
	for _, text := range texts {
		chord, err := ParseChord(text)
		if err != nil {
			log.Println("ignore shortcut: ", err)
			continue
		}
		if !slices.Contains(chords, chord) {
			chords = append(chords, chord)
		}
	}
	return chords
}

// OnChange sets the function which saves the overrides after they are changed.
func (km *Keymap) OnChange(save func(overrides map[string][]string) error) {
	km.mu.Lock()
	defer km.mu.Unlock()
	km.onChange = save
}

// Version changes whenever a binding is changed.
func (km *Keymap) Version() int {
	km.mu.RLock()
	defer km.mu.RUnlock()
	return km.version
}

// Bindings returns the chords bound to a command.
func (km *Keymap) Bindings(id ID) []Chord {
	km.mu.RLock()
	defer km.mu.RUnlock()
	return slices.Clone(km.bindings[id])
}

// Label returns the text to display the first shortcut of a command, or an empty string.
func (km *Keymap) Label(id ID) string {
	km.mu.RLock()
	defer km.mu.RUnlock()
	if len(km.bindings[id]) == 0 {
		return ""
	}
	return km.bindings[id][0].Label()
}

// IsCustomized reports whether the bindings of a command differ from the defaults.
func (km *Keymap) IsCustomized(id ID) bool {
	km.mu.RLock()
	defer km.mu.RUnlock()
	_, ok := km.overrides[string(id)]
	return ok
}

// overlap reports whether two commands can't share a chord. A global shortcut is active in the
// editor too, but the visual editor replaces it.
func overlap(a, b Scope) bool {
	return !(a == Visual && b == Global || a == Global && b == Visual)
}

// Conflicts returns the other commands which can't be bound to the chord too.
func (km *Keymap) Conflicts(id ID, chord Chord) []Command {
	target, _ := Lookup(id)
	km.mu.RLock()
	defer km.mu.RUnlock()

	var conflicts []Command
	for _, cmd := range commands {
		if cmd.ID != id && overlap(cmd.Scope, target.Scope) && slices.Contains(km.bindings[cmd.ID], chord) {
			conflicts = append(conflicts, cmd)
		}
	}
	return conflicts
}

// Bind replaces the shortcuts of a command, and removes them from all other commands which
// can't share them.
func (km *Keymap) Bind(id ID, chords ...Chord) error {
	for _, chord := range chords {
		if err := chord.Validate(); err != nil {
			return err
		}
		if id == Suggest && chord.Modifiers == 0 {
			// The completion does not support single keys.
			return fmt.Errorf("%s needs a modifier for this command", chord.Label())
		}
		if _, ok := chord.Second(); id == Suggest && ok {
			return fmt.Errorf("%s has two keys, which is not supported for this command", chord.Label())
		}
	}

	target, _ := Lookup(id)
	km.mu.Lock()
	for _, cmd := range commands {
		if cmd.ID == id {
			km.setLocked(cmd, chords)
			continue
		}
		if !overlap(cmd.Scope, target.Scope) {
			continue
		}
		rest := slices.DeleteFunc(slices.Clone(km.bindings[cmd.ID]), func(c Chord) bool {
			return slices.Contains(chords, c)
		})
		if len(rest) != len(km.bindings[cmd.ID]) {
			km.setLocked(cmd, rest)
		}
	}
	save := km.changedLocked()
	km.mu.Unlock()
	return save()
}

// Reset restores the default shortcuts of a command. Defaults which are used by another
// command in the meantime are taken back.
func (km *Keymap) Reset(id ID) error {
	cmd, ok := Lookup(id)
	if !ok {
		return nil
	}
	return km.Bind(id, parseAll(cmd.Defaults)...)
}

// ResetAll restores the default shortcuts of all commands.
func (km *Keymap) ResetAll() error {
	km.mu.Lock()
	for _, cmd := range commands {
		km.setLocked(cmd, parseAll(cmd.Defaults))
	}
	save := km.changedLocked()
	km.mu.Unlock()
	return save()
}

func (km *Keymap) setLocked(cmd Command, chords []Chord) {
	km.bindings[cmd.ID] = slices.Clone(chords)
	if slices.Equal(chords, parseAll(cmd.Defaults)) {
		delete(km.overrides, string(cmd.ID))
		return
	}

	texts := make([]string, 0, len(chords))
	for _, chord := range chords {
		texts = append(texts, chord.String())
	}
	km.overrides[string(cmd.ID)] = texts
}

// changedLocked returns a function which saves the shortcuts. It must be called without
// holding the lock, as saving notifies all windows.
func (km *Keymap) changedLocked() func() error {
	km.version++
	onChange := km.onChange
	if onChange == nil {
		return func() error { return nil }
	}
	overrides := make(map[string][]string, len(km.overrides))
	for id, texts := range km.overrides {
		overrides[id] = slices.Clone(texts)
	}
	return func() error { return onChange(overrides) }
}

// Suspend disables the shortcuts for the next frame. It is called in every frame while a
// new shortcut is recorded.
func (km *Keymap) Suspend() {
	km.mu.Lock()
	defer km.mu.Unlock()
	km.suspended = true
	km.pending = pending{}
}

// Pressed returns the commands of the scope whose shortcuts were pressed. If focus is not
// nil, it must be focused. Gio delivers a key event to the first one asking for it, so
// the global scope has to be handled before widgets are laid out.
//
// The first key of a shortcut with two keys is handled in the global scope. The caller has
// to call Continue while Waiting returns true.
//
// Shortcuts which are also used in the scopes replacedBy are left to them.
func (km *Keymap) Pressed(gtx layout.Context, scope Scope, focus event.Tag, replacedBy ...Scope) []ID {
	km.mu.Lock()
	defer km.mu.Unlock()
	if km.suspended {
		km.suspended = false
		return nil
	}

	var pressed []ID
	if cmd, ok := Lookup(km.pending.editor); ok && cmd.Scope == scope && (focus == nil || gtx.Focused(focus)) {
		pressed = append(pressed, km.pending.editor)
		km.pending.editor = ""
	}

	var filters []event.Filter
	targets := make(map[Chord]ID)
	first := make(map[Chord]bool)
	addFilter := func(chord Chord) {
		for _, name := range chord.Names() {
			filters = append(filters, key.Filter{Focus: focus, Name: name, Required: chord.Modifiers})
		}
	}
	replaced := make(map[Chord]bool)
	for _, cmd := range commands {
		if slices.Contains(replacedBy, cmd.Scope) {
			for _, chord := range km.bindings[cmd.ID] {
				replaced[chord] = true
			}
		}
	}
	for _, cmd := range commands {
		if scope == Global {
			for _, chord := range km.bindings[cmd.ID] {
				if _, ok := chord.Second(); ok && !first[chord.First()] {
					first[chord.First()] = true
					addFilter(chord)
				}
			}
		}
		// The completion of the editor registers its own handler.
		if cmd.Scope != scope || cmd.ID == Suggest {
			continue
		}
		for _, chord := range km.bindings[cmd.ID] {
			if _, ok := chord.Second(); !ok && !replaced[chord] {
				targets[chord] = cmd.ID
				addFilter(chord)
			}
		}
	}
	if len(filters) == 0 {
		return pressed
	}

	for {
		e, ok := gtx.Event(filters...)
		if !ok {
			return pressed
		}
		ke, ok := e.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		if chord, ok := ChordOf(ke); ok {
			if first[chord] {
				km.waitLocked(gtx, chord)
				return pressed
			}
			if id, ok := targets[chord]; ok {
				pressed = append(pressed, id)
			}
		}
	}
}
