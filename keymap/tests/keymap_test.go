package tests

import (
	"image"
	"slices"
	"testing"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"looz.ws/typstify/keymap"
)

func chord(t *testing.T, s string) keymap.Chord {
	t.Helper()
	c, err := keymap.ParseChord(s)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDefaultsAreValidAndUnique(t *testing.T) {
	used := map[keymap.Chord]keymap.ID{}
	for _, cmd := range keymap.Commands() {
		for _, text := range cmd.Defaults {
			c := chord(t, text)
			if err := c.Validate(); err != nil {
				t.Errorf("%s: %v", cmd.ID, err)
			}
			if other, ok := used[c]; ok {
				t.Errorf("%s is bound to %s and %s", text, other, cmd.ID)
			}
			used[c] = cmd.ID
		}
	}
}

func TestParseChordRoundTrip(t *testing.T) {
	for _, s := range []string{"mod+shift+e", "mod+k", "ctrl+space", "f1", "mod+,", "mod++", "mod+shift+]", "mod+alt+enter"} {
		c := chord(t, s)
		if again := chord(t, c.String()); again != c {
			t.Errorf("%s: %v is parsed as %v", s, c, again)
		}
	}
	for _, s := range []string{"", "mod+", "foo+a", "mod+abc"} {
		if c, err := keymap.ParseChord(s); err == nil {
			t.Errorf("%q is parsed as %v", s, c)
		}
	}
}

func TestValidateRejectsKeysForTyping(t *testing.T) {
	for _, s := range []string{"a", "shift+a", "enter", "mod+c", "mod+v", "mod+shift+z", "mod+left"} {
		if err := chord(t, s).Validate(); err == nil {
			t.Errorf("%s is accepted", s)
		}
	}
}

func TestBindTakesChordFromOtherCommand(t *testing.T) {
	km := keymap.New(nil)
	var saved map[string][]string
	km.OnChange(func(overrides map[string][]string) error {
		saved = overrides
		return nil
	})

	c := chord(t, "mod+k")
	if conflicts := km.Conflicts(keymap.ToggleConsole, c); len(conflicts) != 1 || conflicts[0].ID != keymap.SearchFiles {
		t.Fatalf("unexpected conflicts: %v", conflicts)
	}
	if err := km.Bind(keymap.ToggleConsole, c); err != nil {
		t.Fatal(err)
	}
	if got := km.Bindings(keymap.SearchFiles); !slices.Equal(got, []keymap.Chord{chord(t, "mod+p")}) {
		t.Errorf("search is bound to %v", got)
	}

	// The saved overrides restore the same bindings.
	restored := keymap.New(saved)
	for _, cmd := range keymap.Commands() {
		if !slices.Equal(km.Bindings(cmd.ID), restored.Bindings(cmd.ID)) {
			t.Errorf("%s: %v is restored as %v", cmd.ID, km.Bindings(cmd.ID), restored.Bindings(cmd.ID))
		}
	}

	if err := km.ResetAll(); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 0 || km.IsCustomized(keymap.ToggleConsole) {
		t.Errorf("overrides are left after the reset: %v", saved)
	}
}

func TestUnboundCommandStaysUnbound(t *testing.T) {
	km := keymap.New(map[string][]string{"editor.save": {}, "unknown.command": {"mod+u"}, "editor.find": {"bogus+f"}})
	if got := km.Bindings(keymap.Save); len(got) != 0 {
		t.Errorf("save is bound to %v", got)
	}
	if got := km.Bindings(keymap.Find); len(got) != 1 {
		t.Errorf("an invalid override replaced the default: %v", got)
	}
}

func press(km *keymap.Keymap, events ...key.Event) []keymap.ID {
	var router input.Router
	gtx := layout.Context{Ops: new(op.Ops), Source: router.Source(), Constraints: layout.Exact(image.Pt(100, 100))}

	km.Pressed(gtx, keymap.Global, nil) // register the filters
	router.Frame(gtx.Ops)
	for _, e := range events {
		router.Queue(e)
	}
	return km.Pressed(gtx, keymap.Global, nil)
}

func TestPressed(t *testing.T) {
	km := keymap.New(nil)

	got := press(km,
		key.Event{Name: "E", Modifiers: key.ModShortcut | key.ModShift, State: key.Press},
		key.Event{Name: "E", Modifiers: key.ModShortcut | key.ModShift, State: key.Release},
		key.Event{Name: "K", Modifiers: key.ModShortcut, State: key.Press},
		// Shift changes the name of the key.
		key.Event{Name: "}", Modifiers: key.ModShortcut | key.ModShift, State: key.Press},
		// Not bound, as there is an additional modifier.
		key.Event{Name: "K", Modifiers: key.ModShortcut | key.ModAlt, State: key.Press},
	)
	want := []keymap.ID{keymap.ToggleExplorer, keymap.SearchFiles, keymap.NextTab}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	km.Suspend()
	if got := press(km, key.Event{Name: "K", Modifiers: key.ModShortcut, State: key.Press}); len(got) != 0 {
		t.Errorf("shortcuts are active while recording: %v", got)
	}
	if got := press(km, key.Event{Name: "K", Modifiers: key.ModShortcut, State: key.Press}); len(got) != 1 {
		t.Errorf("shortcuts are not active after recording: %v", got)
	}
}
