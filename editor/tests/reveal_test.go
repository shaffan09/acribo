package tests

import (
	"strings"
	"testing"
)

func TestRevealLine(t *testing.T) {
	const lines = 300
	ui := newEditorUI(t, "main.typ", strings.Repeat("some text\n", lines))
	defer ui.ed.Close()

	view := ui.ed.State().TextView()
	height := view.Viewport().Dy()
	third := height / 3

	// reveal returns the scroll offset and the position of the caret in the next frame.
	reveal := func(line int) (scroll, caret int) {
		t.Helper()
		ui.ed.RevealLine(line, 3)
		ui.frame()
		if l, c := ui.ed.State().CaretPos(); l != line || c != 3 {
			t.Fatalf("caret at %d:%d, want %d:3", l, c, line)
		}
		return view.ScrollOff().Y, int(ui.ed.State().CaretCoords().Y)
	}

	if scroll, _ := reveal(2); scroll != 0 {
		t.Errorf("visible line at the top: scrolled to %d", scroll)
	}

	below, caret := reveal(150)
	if caret != third {
		t.Errorf("line below the view: caret at %d, want %d", caret, third)
	}

	if scroll, _ := reveal(153); scroll != below {
		t.Errorf("visible line: scrolled from %d to %d", below, scroll)
	}

	if _, caret := reveal(80); caret != third {
		t.Errorf("line above the view: caret at %d, want %d", caret, third)
	}

	if scroll, caret := reveal(1); scroll != 0 || caret <= 0 || caret >= third {
		t.Errorf("one of the first lines: scroll %d, caret at %d", scroll, caret)
	}

	if scroll, caret := reveal(lines - 1); scroll != view.ScrollBounds().Max.Y || caret <= third || caret > height {
		t.Errorf("last line: scroll %d, caret at %d", scroll, caret)
	}
}
