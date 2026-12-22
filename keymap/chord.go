// Package keymap defines the commands of the application which can be bound to keyboard
// shortcuts, their default bindings, and the bindings customized by the user.
package keymap

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gioui.org/io/key"
)

// isMac is true if shortcuts follow the conventions of macOS.
const isMac = runtime.GOOS == "darwin"

// Chord is a key pressed together with modifiers, optionally followed by a second one like
// in Cmd+K F. The zero value is not a valid chord.
type Chord struct {
	Modifiers key.Modifiers
	// Name is the key without the effect of Shift, e.g. "[" instead of "{".
	Name key.Name
	// Then is the second key, which does not need a modifier. It is empty for most chords.
	Then Stroke
}

// Stroke is the second key of a chord.
type Stroke struct {
	Modifiers key.Modifiers
	Name      key.Name
}

// First returns the chord without its second key.
func (c Chord) First() Chord { return Chord{Modifiers: c.Modifiers, Name: c.Name} }

// Second returns the second key as a chord, and false if there is none.
func (c Chord) Second() (Chord, bool) {
	return Chord{Modifiers: c.Then.Modifiers, Name: c.Then.Name}, c.Then.Name != ""
}

// Followed returns the chord with a second key.
func (c Chord) Followed(second Chord) Chord {
	c.Then = Stroke{Modifiers: second.Modifiers, Name: second.Name}
	return c
}

// shiftedKeys maps keys to the names reported by the platform if Shift is pressed. Only
// the US layout is known. Keys of other layouts are matched by the name that is reported.
var shiftedKeys = map[key.Name]key.Name{
	"`": "~", "1": "!", "2": "@", "3": "#", "4": "$", "5": "%", "6": "^", "7": "&",
	"8": "*", "9": "(", "0": ")", "-": "_", "=": "+", "[": "{", "]": "}", "\\": "|",
	";": ":", "'": "\"", ",": "<", ".": ">", "/": "?",
}

var unshiftedKeys = func() map[key.Name]key.Name {
	m := make(map[key.Name]key.Name, len(shiftedKeys))
	for base, shifted := range shiftedKeys {
		m[shifted] = base
	}
	return m
}()

// keyNames maps the names used in the settings file to keys which are not a character.
var keyNames = map[string]key.Name{
	"left": key.NameLeftArrow, "right": key.NameRightArrow, "up": key.NameUpArrow, "down": key.NameDownArrow,
	"enter": key.NameReturn, "escape": key.NameEscape, "home": key.NameHome, "end": key.NameEnd,
	"backspace": key.NameDeleteBackward, "delete": key.NameDeleteForward,
	"pageup": key.NamePageUp, "pagedown": key.NamePageDown, "tab": key.NameTab, "space": key.NameSpace,
	"f1": key.NameF1, "f2": key.NameF2, "f3": key.NameF3, "f4": key.NameF4, "f5": key.NameF5, "f6": key.NameF6,
	"f7": key.NameF7, "f8": key.NameF8, "f9": key.NameF9, "f10": key.NameF10, "f11": key.NameF11, "f12": key.NameF12,
}

// keyLabels are the texts to display keys which are not a character.
var keyLabels = map[key.Name]string{
	key.NameLeftArrow: "←", key.NameRightArrow: "→", key.NameUpArrow: "↑", key.NameDownArrow: "↓",
	key.NameReturn: "Enter", key.NameEscape: "Esc", key.NameHome: "Home", key.NameEnd: "End",
	key.NameDeleteBackward: "Backspace", key.NameDeleteForward: "Delete",
	key.NamePageUp: "PgUp", key.NamePageDown: "PgDn", key.NameTab: "Tab", key.NameSpace: "Space",
}

// ParseChord parses a chord like "mod+shift+e". The modifiers are mod, ctrl, alt, shift
// and super, where mod is Command on macOS and Ctrl on other platforms. A second key is
// separated by a space, like in "mod+k f".
func ParseChord(s string) (Chord, error) {
	c, err := parseStroke(s)
	if err == nil {
		return c, nil
	}
	s = strings.TrimSpace(s)
	idx := strings.LastIndexAny(s, " \t")
	if idx < 0 {
		return Chord{}, err
	}
	first, err := parseStroke(s[:idx])
	if err != nil {
		return Chord{}, err
	}
	second, err := parseStroke(s[idx+1:])
	if err != nil {
		return Chord{}, err
	}
	return first.Followed(second), nil
}

func parseStroke(s string) (Chord, error) {
	var c Chord

	rest := strings.ToLower(strings.TrimSpace(s))
	for {
		// The key itself may be "+".
		idx := strings.Index(rest, "+")
		if idx <= 0 || idx == len(rest)-1 {
			break
		}

		switch mod := strings.TrimSpace(rest[:idx]); mod {
		case "mod":
			c.Modifiers |= key.ModShortcut
		case "ctrl":
			c.Modifiers |= key.ModCtrl
		case "alt":
			c.Modifiers |= key.ModAlt
		case "shift":
			c.Modifiers |= key.ModShift
		case "super":
			c.Modifiers |= key.ModSuper
		default:
			return Chord{}, fmt.Errorf("unknown modifier %q in shortcut %q", mod, s)
		}
		rest = strings.TrimSpace(rest[idx+1:])
	}

	if name, ok := keyNames[rest]; ok {
		c.Name = name
		return c, nil
	}
	if utf8.RuneCountInString(rest) != 1 {
		return Chord{}, fmt.Errorf("unknown key %q in shortcut %q", rest, s)
	}
	c.Name = key.Name(strings.ToUpper(rest))
	return c.normalize(), nil
}

// ChordOf returns the chord of a key event. It returns false if only modifiers are pressed.
func ChordOf(e key.Event) (Chord, bool) {
	switch e.Name {
	case "", key.NameCtrl, key.NameShift, key.NameAlt, key.NameSuper, key.NameCommand:
		return Chord{}, false
	}
	return Chord{Modifiers: e.Modifiers, Name: e.Name}.normalize(), true
}

func (c Chord) normalize() Chord {
	if c.Name == key.NameEnter {
		c.Name = key.NameReturn
	}
	if base, ok := unshiftedKeys[c.Name]; ok && c.Modifiers.Contain(key.ModShift) {
		c.Name = base
	}
	return c
}

// Names returns all key names which are reported for the chord.
func (c Chord) Names() []key.Name {
	names := []key.Name{c.Name}
	if c.Name == key.NameReturn {
		names = append(names, key.NameEnter)
	}
	if shifted, ok := shiftedKeys[c.Name]; ok && c.Modifiers.Contain(key.ModShift) {
		names = append(names, shifted)
	}
	return names
}

// String returns the chord in the format of the settings file.
func (c Chord) String() string {
	if second, ok := c.Second(); ok {
		return c.First().String() + " " + second.String()
	}

	var parts []string
	mods := c.Modifiers
	if mods.Contain(key.ModShortcut) {
		parts = append(parts, "mod")
		mods &^= key.ModShortcut
	}
	for _, m := range []struct {
		mod  key.Modifiers
		name string
	}{{key.ModCtrl, "ctrl"}, {key.ModAlt, "alt"}, {key.ModShift, "shift"}, {key.ModSuper, "super"}} {
		if mods.Contain(m.mod) {
			parts = append(parts, m.name)
		}
	}

	name := strings.ToLower(string(c.Name))
	for text, n := range keyNames {
		if n == c.Name {
			name = text
			break
		}
	}
	return strings.Join(append(parts, name), "+")
}

// Keys returns the labels of the keys in the order in which they are displayed.
func (c Chord) Keys() []string {
	if second, ok := c.Second(); ok {
		return append(c.First().Keys(), second.Keys()...)
	}

	type modLabel struct {
		mod   key.Modifiers
		label string
	}

	labels := []modLabel{{key.ModCtrl, "Ctrl"}, {key.ModAlt, "Alt"}, {key.ModShift, "Shift"}, {key.ModSuper, "Super"}}
	if isMac {
		labels = []modLabel{{key.ModCtrl, "⌃"}, {key.ModAlt, "⌥"}, {key.ModShift, "⇧"}, {key.ModCommand, "⌘"}}
	}

	var keys []string
	for _, l := range labels {
		if c.Modifiers.Contain(l.mod) {
			keys = append(keys, l.label)
		}
	}

	if label, ok := keyLabels[c.Name]; ok {
		return append(keys, label)
	}
	return append(keys, string(c.Name))
}

// Label returns the text to display the chord, e.g. "⇧⌘E" or "Ctrl+Shift+E".
func (c Chord) Label() string {
	if second, ok := c.Second(); ok {
		return c.First().Label() + " " + second.Label()
	}

	sep := "+"
	if isMac {
		sep = ""
	}
	return strings.Join(c.Keys(), sep)
}

// textChords are handled by text fields and the editor. Binding a command to them would
// break editing.
var textChords = []string{
	"mod+c", "mod+v", "mod+x", "mod+a", "mod+z", "mod+shift+z",
	"mod+left", "mod+right", "mod+up", "mod+down", "mod+home", "mod+end", "mod+backspace", "mod+delete",
	"mod+shift+left", "mod+shift+right", "mod+shift+up", "mod+shift+down", "mod+shift+home", "mod+shift+end",
	"alt+left", "alt+right", "alt+up", "alt+down", "alt+backspace", "alt+delete",
	"alt+shift+left", "alt+shift+right", "alt+shift+up", "alt+shift+down",
}

// Validate reports why the chord cannot be used as a shortcut.
func (c Chord) Validate() error {
	if second, ok := c.Second(); ok {
		if second.Name == key.NameEscape {
			return fmt.Errorf("%s cancels a shortcut", second.Label())
		}
		return c.First().Validate()
	}

	if c.Name == "" {
		return fmt.Errorf("no key is pressed")
	}

	if isMac && c.Modifiers == key.ModCommand && (c.Name == "Q" || c.Name == "H") {
		return fmt.Errorf("%s is reserved by the system", c.Label())
	}
	if slices.Contains(textChords, c.String()) {
		return fmt.Errorf("%s is used for editing text", c.Label())
	}

	isFunctionKey := len(c.Name) > 1 && c.Name[0] == 'F' && unicode.IsDigit(rune(c.Name[1]))
	if isFunctionKey {
		return nil
	}

	const strong = key.ModCtrl | key.ModCommand | key.ModSuper
	if c.Modifiers&(strong|key.ModAlt) == 0 {
		return fmt.Errorf("%s needs a modifier like %s", c.Label(), Chord{Modifiers: key.ModShortcut}.Label())
	}
	// Option is used to type special characters on macOS, which cannot be prevented.
	if isMac && c.Modifiers&strong == 0 && utf8.RuneCountInString(string(c.Name)) == 1 && keyLabels[c.Name] == "" {
		return fmt.Errorf("%s types a character, add ⌘ or ⌃", c.Label())
	}
	return nil
}
