package widgets

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"github.com/rogpeppe/go-internal/diff"
)

// DiffView shows the differences between two texts, with colored lines.
type DiffView struct {
	// Added and Removed are the numbers of changed lines.
	Added, Removed int

	lines []string
	list  widget.List
}

// NewDiffView compares two texts. This can be slow for long ones.
func NewDiffView(old, text string) *DiffView {
	v := &DiffView{}
	v.list.Axis = layout.Vertical
	result := string(diff.Diff("old", []byte(old), "new", []byte(text)))
	for i, line := range strings.Split(strings.TrimRight(result, "\n"), "\n") {
		// The first lines are the names of the compared texts.
		if i < 3 || strings.HasPrefix(line, `\ No newline`) {
			continue
		}
		switch line[:min(1, len(line))] {
		case "+":
			v.Added++
		case "-":
			v.Removed++
		}
		v.lines = append(v.lines, strings.ReplaceAll(line, "\t", "    "))
	}
	return v
}

// IsEmpty reports whether both texts are the same.
func (v *DiffView) IsEmpty() bool { return len(v.lines) == 0 }

// Layout lays out the lines in a list.
func (v *DiffView) Layout(gtx C, th *theme.Theme) D {
	return v.list.List.Layout(gtx, len(v.lines), func(gtx C, i int) D { return layoutDiffLine(gtx, th, v.lines[i]) })
}

// LayoutScrollable is like Layout with a scrollbar.
func (v *DiffView) LayoutScrollable(gtx C, th *theme.Theme) D {
	return material.List(th.Theme, &v.list).Layout(gtx, len(v.lines), func(gtx C, i int) D { return layoutDiffLine(gtx, th, v.lines[i]) })
}

func layoutDiffLine(gtx C, th *theme.Theme, line string) D {
	fg, bg := th.Fg, color.NRGBA{}
	switch {
	case strings.HasPrefix(line, "+"):
		bg = misc.WithAlpha(SuccessColor, 0x28)
	case strings.HasPrefix(line, "-"):
		bg = misc.WithAlpha(DangerColor, 0x28)
	case strings.HasPrefix(line, "@@"):
		fg = FaintColor(th)
	}

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
		lb := material.Label(th.Theme, th.TextSize*0.85, line)
		lb.Font.Typeface = "monospace"
		lb.Color = fg
		return lb.Layout(gtx)
	})
	call := macro.Stop()

	size := image.Pt(gtx.Constraints.Max.X, dims.Size.Y)
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: size}.Op())
	call.Add(gtx.Ops)
	return D{Size: size}
}
