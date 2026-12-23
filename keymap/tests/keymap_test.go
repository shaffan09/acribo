package tests

import (
	"image"
	"slices"
	"testing"
	"time"

	"gioui.org/io/event"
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
	used := map[keymap.Chord]keymap.Command{}
	for _, cmd := range keymap.Commands() {
		for _, text := range cmd.Defaults {
			c := chord(t, text)
			if err := c.Validate(); err != nil {
				t.Errorf("%s: %v", cmd.ID, err)
			}
			// The visual editor replaces global shortcuts.
			if other, ok := used[c]; ok && !(cmd.Scope == keymap.Visual && other.Scope == keymap.Global) {
				t.Errorf("%s is bound to %s and %s", text, other.ID, cmd.ID)
			}
			used[c] = cmd
		}
	}
}

func TestParseChordRoundTrip(t *testing.T) {
	for _, s := range []string{"mod+shift+e", "mod+k", "ctrl+space", "f1", "mod+,", "mod++", "mod+shift+]", "mod+alt+enter", "mod+k f", "mod+k mod+shift+o", "mod++ +"} {
		c := chord(t, s)
		if again := chord(t, c.String()); again != c {
			t.Errorf("%s: %v is parsed as %v", s, c, again)
		}
	}
	for _, s := range []string{"", "mod+", "foo+a", "mod+abc", "mod+k f g", "mod+k abc"} {
		if c, err := keymap.ParseChord(s); err == nil {
			t.Errorf("%q is parsed as %v", s, c)
		}
	}
}

func TestValidateRejectsKeysForTyping(t *testing.T) {
	for _, s := range []string{"a f", "mod+c f", "mod+k escape", "a", "shift+a", "enter", "mod+c", "mod+v", "mod+shift+z", "mod+left"} {
		if err := chord(t, s).Validate(); err == nil {
			t.Errorf("%s is accepted", s)
		}
	}
}

func TestBindTakesChordFromOtherCommand(t *testing.T) {
	km := keymap.New(map[string][]string{"search.files": {"mod+p", "mod+k"}})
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
		key.Event{Name: "P", Modifiers: key.ModShortcut, State: key.Press},
		// Shift changes the name of the key.
		key.Event{Name: "}", Modifiers: key.ModShortcut | key.ModShift, State: key.Press},
		// Not bound, as there is an additional modifier.
		key.Event{Name: "P", Modifiers: key.ModShortcut | key.ModAlt, State: key.Press},
	)
	want := []keymap.ID{keymap.ToggleExplorer, keymap.SearchFiles, keymap.NextTab}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	km.Suspend()
	if got := press(km, key.Event{Name: "P", Modifiers: key.ModShortcut, State: key.Press}); len(got) != 0 {
		t.Errorf("shortcuts are active while recording: %v", got)
	}
	if got := press(km, key.Event{Name: "P", Modifiers: key.ModShortcut, State: key.Press}); len(got) != 1 {
		t.Errorf("shortcuts are not active after recording: %v", got)
	}
}

func TestTwoKeys(t *testing.T) {
	var router input.Router
	now := time.Now()
	km := keymap.New(map[string][]string{"search.files": {"mod+p", "mod+k"}})
	tag := new(int)
	frame := func(events ...key.Event) (keymap.ID, []keymap.ID) {
		for _, e := range events {
			router.Queue(e)
		}
		now = now.Add(10 * time.Millisecond)
		gtx := layout.Context{Ops: new(op.Ops), Now: now, Source: router.Source(), Constraints: layout.Exact(image.Pt(100, 100))}
		event.Op(gtx.Ops, tag)
		var pressed []keymap.ID
		if _, waiting := km.Waiting(); !waiting {
			pressed = km.Pressed(gtx, keymap.Global, nil)
		}
		id, _ := km.Continue(gtx, tag)
		router.Frame(gtx.Ops)
		return id, pressed
	}
	press := func(name key.Name, mods key.Modifiers) keymap.ID {
		t.Helper()
		frame()
		id, pressed := frame(key.Event{Name: name, Modifiers: mods, State: key.Press})
		if len(pressed) > 0 {
			return pressed[0]
		}
		return id
	}

	for _, test := range []struct {
		name key.Name
		mods key.Modifiers
		want keymap.ID
	}{
		{"F", 0, keymap.CloseProject},
		{"F", key.ModShortcut, keymap.CloseProject},
		{"X", 0, keymap.SearchFiles},
		{"E", key.ModShortcut, keymap.Export},
		{key.NameEscape, 0, ""},
	} {
		if got := press("K", key.ModShortcut); got != "" {
			t.Fatalf("the first key runs %v", got)
		}
		if got := press(test.name, test.mods); got != test.want {
			t.Errorf("%v %v: got %q, want %q", test.mods, test.name, got, test.want)
		}
		if _, waiting := km.Waiting(); waiting {
			t.Fatal("still waiting")
		}
	}

	// Without a second key, the first one is a shortcut if it is bound.
	press("K", key.ModShortcut)
	now = now.Add(time.Second)
	if got, _ := frame(); got != keymap.SearchFiles {
		t.Errorf("got %q after the timeout", got)
	}
	km.SetOverrides(nil)
	press("K", key.ModShortcut)
	now = now.Add(5 * time.Second)
	if got, _ := frame(); got != "" {
		t.Errorf("the first key runs %q by default", got)
	}
	if _, waiting := km.Waiting(); waiting {
		t.Error("still waiting after the timeout")
	}
}

func TestSetOverrides(t *testing.T) {
	km := keymap.New(nil)
	version := km.Version()
	km.SetOverrides(nil)
	if km.Version() != version {
		t.Error("the version changed without a change")
	}
	km.SetOverrides(map[string][]string{"project.close": {"mod+u"}})
	if got := km.Bindings(keymap.CloseProject); km.Version() == version || !slices.Equal(got, []keymap.Chord{chord(t, "mod+u")}) {
		t.Errorf("got %v", got)
	}
}

func TestVisualScopeReplacesGlobalShortcuts(t *testing.T) {
	km := keymap.New(nil)
	c := chord(t, "mod+b")
	if conflicts := km.Conflicts(keymap.Bold, c); len(conflicts) != 0 {
		t.Errorf("unexpected conflicts: %v", conflicts)
	}
	if err := km.Bind(keymap.ToggleSidebar, c); err != nil {
		t.Fatal(err)
	}
	if got := km.Bindings(keymap.Bold); !slices.Equal(got, []keymap.Chord{c}) {
		t.Errorf("bold is bound to %v", got)
	}

	// The commands of the editor are available in the visual editor, so they can't share it.
	if conflicts := km.Conflicts(keymap.Save, c); len(conflicts) != 2 {
		t.Errorf("got the conflicts %v", conflicts)
	}

	var router input.Router
	pressed := func(scope keymap.Scope, replacedBy ...keymap.Scope) []keymap.ID {
		t.Helper()
		frame := func() []keymap.ID {
			gtx := layout.Context{Ops: new(op.Ops), Source: router.Source(), Constraints: layout.Exact(image.Pt(100, 100))}
			ids := km.Pressed(gtx, scope, nil, replacedBy...)
			router.Frame(gtx.Ops)
			return ids
		}
		frame()
		router.Queue(key.Event{Name: "B", Modifiers: key.ModShortcut, State: key.Press})
		return frame()
	}
	if got := pressed(keymap.Global); !slices.Equal(got, []keymap.ID{keymap.ToggleSidebar}) {
		t.Errorf("got %v", got)
	}
	if got := pressed(keymap.Global, keymap.Visual); len(got) != 0 {
		t.Errorf("got %v while the visual editor has the focus", got)
	}
	if got := pressed(keymap.Visual); !slices.Equal(got, []keymap.ID{keymap.Bold}) {
		t.Errorf("got %v in the visual editor", got)
	}
}
