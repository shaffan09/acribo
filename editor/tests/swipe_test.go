package tests

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/oligo/gvcode"
)

func TestSwipe(t *testing.T) {
	ui := newEditorUI(t, "main.typ", strings.Repeat(strings.Repeat("some long text ", 12)+"\n", 40))
	defer ui.ed.Close()
	view := ui.ed.State().TextView()

	// swipe sends the distance in n steps after a pause, and returns the scroll offset.
	swipe := func(x, y float32, n int, mods key.Modifiers) image.Point {
		ui.now = ui.now.Add(time.Second)
		for range n {
			ui.router.Queue(pointer.Event{
				Kind: pointer.Scroll, Source: pointer.Mouse, Modifiers: mods,
				Position: f32.Pt(300, 200), Scroll: f32.Pt(x, y),
			})
			ui.frame()
		}
		return view.ScrollOff()
	}
	check := func(name string, got, want image.Point) {
		t.Helper()
		if got != want {
			t.Errorf("%s: scrolled to %v, want %v", name, got, want)
		}
	}

	check("sideways at the top of the text", swipe(0.4, -5, 10, 0), image.Pt(0, 0))
	check("right", swipe(20, 0, 5, 0), image.Pt(100, 0))
	check("left", swipe(-10, 0, 5, 0), image.Pt(50, 0))
	check("fractions", swipe(0.5, 0, 20, 0), image.Pt(60, 0))
	check("down", swipe(0, 20, 5, 0), image.Pt(60, 100))
	check("mostly down", swipe(3, 20, 5, 0), image.Pt(60, 200))
	check("mostly right", swipe(20, 3, 5, 0), image.Pt(160, 200))
	check("shift and wheel", swipe(10, 0, 4, key.ModShift), image.Pt(200, 200))
	check("start of the line", swipe(-500, 0, 3, 0), image.Pt(0, 200))
	check("end of the line", swipe(5000, 0, 3, 0), image.Pt(view.ScrollBounds().Max.X, 200))

	// The other events still reach the editor.
	swipe(-5000, 0, 3, 0)
	ui.click(f32.Pt(300, 200), pointer.ButtonPrimary)
	if line, col := ui.ed.State().CaretPos(); line == 0 || col == 0 {
		t.Errorf("click: caret at %d:%d", line, col)
	}
	if c := ui.router.Cursor(); c != pointer.CursorText {
		t.Errorf("cursor: %v", c)
	}

	ui.ed.State().WithOptions(gvcode.WrapLine(true))
	ui.frame()
	check("wrapped lines", swipe(20, 0, 3, 0), image.Pt(0, view.ScrollOff().Y))
}
