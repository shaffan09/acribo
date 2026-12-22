package tests

import (
	"image"
	"testing"

	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"github.com/oligo/gioview/theme"

	"looz.ws/typstify/widgets"
)

// The tooltips of the narrow bar at the side of the window must not wrap.
func TestTipHasSingleLine(t *testing.T) {
	th := theme.NewTheme("", nil, false)
	th.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))
	size := func(label string, width int) image.Point {
		gtx := layout.Context{
			Ops:         new(op.Ops),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(width, 32)},
		}
		return widgets.LayoutTipForTest(gtx, widgets.TipIconButton(th, new(widgets.TipArea), label)).Size
	}

	narrow, wide := size("Typst Package Center   Cmd+Shift+X", 40), size("Typst Package Center   Cmd+Shift+X", 1000)
	if narrow != wide {
		t.Errorf("got size %v in a narrow panel, want %v", narrow, wide)
	}
	if line := size("Search", 1000); narrow.Y != line.Y {
		t.Errorf("got height %d, want a line of %d", narrow.Y, line.Y)
	}
}
