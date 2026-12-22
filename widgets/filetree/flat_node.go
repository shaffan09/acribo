package filetree

import (
	"image"
	"image/color"
	"io"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/widgets"
)

const (
	// For DnD use.
	mimeDnd = "dnd/filepath"
	// For read from clipboard use.
	mimeText = "application/text"

	dragThresholdPixel = 6
)

// Detect if the dragging exceeds the threshold.
// offset is the drag position relative to its original click position.
func detectDragByOffset(offset f32.Point) bool {
	distance := math.Sqrt(float64(offset.X*offset.X) + float64(offset.Y*offset.Y))

	return int(math.Round(distance)) > dragThresholdPixel
}

// rowMargin is the space between the highlight of a row and the edges of the tree.
const rowMargin = unit.Dp(6)

func (fn *FlatNode) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	inset := layout.Inset{
		Top:    fn.VerticalPadding,
		Bottom: fn.VerticalPadding,
		Left:   unit.Dp(4) + unit.Dp(fn.Depth*int(fn.IndentUnit)),
		Right:  unit.Dp(4),
	}

	fn.State.Label.Radius = widgets.Radius

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: rowMargin, Right: rowMargin}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return fn.State.Label.Layout(gtx, th, func(gtx layout.Context, color color.NRGBA) layout.Dimensions {
			return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return fn.layout(gtx, th)
				})
			})
		})
	})
	call := macro.Stop()

	defer clip.Rect(image.Rectangle{Max: dims.Size}).Push(gtx.Ops).Pop()
	if fn.State.Cutted {
		defer paint.PushOpacity(gtx.Ops, 0.6).Pop()
	}

	event.Op(gtx.Ops, fn.Node)
	call.Add(gtx.Ops)
	fn.layoutGuides(gtx, th, dims.Size.Y)

	return dims
}

// layoutGuides draws a line below the chevron of each parent folder.
func (fn *FlatNode) layoutGuides(gtx layout.Context, th *theme.Theme, height int) {
	chevron := gtx.Sp(th.TextSize)
	for depth := range fn.Depth {
		x := gtx.Dp(rowMargin+unit.Dp(4)) + depth*gtx.Dp(fn.IndentUnit) + chevron/2
		line := clip.Rect{Min: image.Pt(x, 0), Max: image.Pt(x+max(1, gtx.Dp(unit.Dp(1))), height)}
		paint.FillShape(gtx.Ops, misc.WithAlpha(th.Fg, 0x16), line.Op())
	}
}

func (fn *FlatNode) layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return fn.State.Draggable.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					// Files are aligned with the icons of folders.
					if !fn.Node.IsDir() {
						return layout.Dimensions{Size: image.Pt(gtx.Sp(th.TextSize), 0)}
					}
					chevron := collapsedIcon
					if fn.State.Expanded {
						chevron = expandedIcon
					}
					return chevron.Layout(gtx, widgets.FaintColor(th), th.TextSize)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					icon, iconColor := fn.Icon, widgets.MutedColor(th)
					if fn.Node.IsDir() {
						icon = FolderIcon
						if fn.State.Expanded {
							icon = FolderOpenIcon
						}
					} else {
						iconColor = FileIconColor(th, fn.Node.Name())
					}
					if icon == nil {
						return layout.Dimensions{}
					}
					if fn.State.Marker != nil && fn.State.Marker.Color != nil {
						iconColor = fn.State.Marker.Color(iconColor)
					}

					return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return icon.Layout(gtx, iconColor, th.TextSize*1.15)
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X

					// The marker is recomputed every frame, so the emphasis is reset
					// before applying it.
					fn.State.Editable.Bold = false
					if marker := fn.State.Marker; marker != nil {
						fn.State.Editable.Bold = marker.Emphasize
						if marker.Color != nil {
							fn.State.Editable.Color = marker.Color(th.Fg)
						}
					}

					return fn.State.Editable.Layout(gtx, th.Theme)
				}),
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return fn.layoutDraggingBox(gtx, th)
		},
	)

}

func (fn *FlatNode) layoutDraggingBox(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if !fn.State.Draggable.Dragging() {
		return layout.Dimensions{}
	}

	offset := fn.State.Draggable.Pos()
	if !detectDragByOffset(offset) {
		return layout.Dimensions{}
	}

	macro := op.Record(gtx.Ops)
	dims := func(gtx layout.Context) layout.Dimensions {
		return widget.Border{
			Color:        th.ContrastBg,
			Width:        unit.Dp(1),
			CornerRadius: unit.Dp(8),
		}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lb := material.Label(th.Theme, th.TextSize, fn.Node.Name())
				lb.Color = th.ContrastFg
				return lb.Layout(gtx)
			})
		})
	}(gtx)
	call := macro.Stop()

	defer clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(unit.Dp(8))).Push(gtx.Ops).Pop()
	paint.ColorOp{Color: misc.WithAlpha(th.ContrastBg, 0xb6)}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	defer paint.PushOpacity(gtx.Ops, 0.8).Pop()
	call.Add(gtx.Ops)

	return dims
}

func (fn *FlatNode) Update(gtx layout.Context, tree *TreeView) error {
	if err := fn.processDndEvents(gtx, fn.State, tree); err != nil {
		return err
	}

	return nil
}

func (fn *FlatNode) processDndEvents(gtx layout.Context, state *NodeState, tree *TreeView) error {
	filters := []event.Filter{
		// Detect if pointer is inside of the dir item, so we can highlight it when dropping items to it.
		pointer.Filter{Target: fn.Node, Kinds: pointer.Enter | pointer.Leave | pointer.Press},
		transfer.TargetFilter{Target: fn.Node, Type: mimeDnd},
	}

	for {
		ke, ok := gtx.Event(filters...)
		if !ok {
			break
		}

		switch event := ke.(type) {
		case pointer.Event:
			switch event.Kind {
			case pointer.Enter:
				state.Entered = true
				if state.DndInited {
					tree.UpdateDropTarget(fn.Node, false)
				}
			case pointer.Leave:
				state.Entered = false
				tree.UpdateDropTarget(fn.Node, true)
			case pointer.Press:
				if event.Buttons == pointer.ButtonSecondary {
					tree.OnContextNodeChange(fn.Node)
				} else {
					tree.OnContextNodeChange(nil)
				}
			}
		case transfer.InitiateEvent:
			state.DndInited = true
		case transfer.CancelEvent:
			state.DndInited = false
			state.Entered = false
		case transfer.DataEvent:
			// read the clipboard content:
			reader := event.Open()
			defer reader.Close()
			source, err := io.ReadAll(reader)
			if err != nil {
				return err
			}

			if event.Type == mimeDnd {
				tree.OnDropped(fn.Node, string(source))
				gtx.Execute(op.InvalidateCmd{})
			}

		}
	}

	//Process transfer.RequestEvent for draggable.
	if state.Draggable.Type == "" {
		state.Draggable.Type = mimeDnd
	}
	if m, ok := state.Draggable.Update(gtx); ok {
		state.Draggable.Offer(gtx, m, io.NopCloser(strings.NewReader(fn.Node.Path)))
	}

	return nil
}
