package view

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
	"github.com/coder/acp-go-sdk"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"github.com/rogpeppe/go-internal/diff"
	"looz.ws/typstify/widgets"
)

// diffView shows the changes of a file, with colored lines.
type diffView struct {
	source         *acp.ToolCallContentDiff
	lines          []string
	added, removed int
	list           widget.List
}

func newDiffView(content *acp.ToolCallContentDiff) *diffView {
	v := &diffView{source: content}
	v.list.Axis = layout.Vertical

	old := ""
	if content.OldText != nil {
		old = *content.OldText
	}
	text := string(diff.Diff("old", []byte(old), "new", []byte(content.NewText)))
	for i, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		// The first lines are the names of the compared texts.
		if i < 3 || strings.HasPrefix(line, `\ No newline`) {
			continue
		}
		switch line[:min(1, len(line))] {
		case "+":
			v.added++
		case "-":
			v.removed++
		}
		v.lines = append(v.lines, strings.ReplaceAll(line, "\t", "    "))
	}
	return v
}

func (v *diffView) Layout(gtx C, th *theme.Theme, path string) D {
	label := func(text string, fg color.NRGBA) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.9, text)
			lb.Color = fg
			lb.MaxLines = 1
			return lb.Layout(gtx)
		})
	}

	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				label("+"+itoa(v.added), widgets.SuccessColor),
				label("-"+itoa(v.removed), widgets.DangerColor),
				label(path, widgets.MutedColor(th)),
			)
		}),
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(280)))
			card := widgets.CardStyle{Border: widgets.LineColor(th), Radius: unit.Dp(4)}
			return card.Layout(gtx, func(gtx C) D {
				return v.list.List.Layout(gtx, len(v.lines), func(gtx C, i int) D { return v.layoutLine(gtx, th, v.lines[i]) })
			})
		}),
	)
}

func (v *diffView) layoutLine(gtx C, th *theme.Theme, line string) D {
	fg, bg := th.Fg, color.NRGBA{}
	switch {
	case strings.HasPrefix(line, "+"):
		bg = misc.WithAlpha(widgets.SuccessColor, 0x28)
	case strings.HasPrefix(line, "-"):
		bg = misc.WithAlpha(widgets.DangerColor, 0x28)
	case strings.HasPrefix(line, "@@"):
		fg = widgets.FaintColor(th)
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
