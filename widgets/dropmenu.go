package widgets

import (
	"image"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/widgets/icons"
)

var checkIcon = icons.NewSvgIcon(icons.Check)

// MenuItem is an entry of a DropMenu. An item without OnClick is a heading, and an item
// without a label is a separator.
type MenuItem struct {
	Label string
	// Detail is a secondary text next to the label, e.g. a shortcut or a path.
	Detail string
	// Description is shown below the label.
	Description string
	Icon        *icons.SvgIcon
	Checked     bool
	OnClick     func()
}

// DropMenu is a menu which is shown next to a button.
type DropMenu struct {
	Width unit.Dp
	// AlignEnd aligns the right edges of the menu and the button instead of the left ones.
	AlignEnd bool
	// Above shows the menu above the button.
	Above bool
	// Shift moves the menu horizontally, in pixels, to keep it inside of the window.
	Shift int

	open    bool
	focused int
	clicks  []widget.Clickable
	list    widget.List
}

func (m *DropMenu) IsOpen() bool { return m.open }

func (m *DropMenu) Toggle(gtx C) {
	m.open = !m.open
	m.focused = -1
	m.list.Position = layout.Position{}
	if m.open {
		gtx.Execute(key.FocusCmd{Tag: m})
	}
}

func (m *DropMenu) update(gtx C, items []MenuItem) {
	for len(m.clicks) < len(items) {
		m.clicks = append(m.clicks, widget.Clickable{})
	}
	for i := range items {
		if m.clicks[i].Clicked(gtx) && items[i].OnClick != nil {
			m.open = false
			items[i].OnClick()
			gtx.Execute(op.InvalidateCmd{})
			return
		}
	}

	for {
		e, ok := gtx.Event(
			pointer.Filter{Target: &m.open, Kinds: pointer.Press},
			key.FocusFilter{Target: m},
			key.Filter{Focus: m, Name: key.NameEscape},
			key.Filter{Focus: m, Name: key.NameUpArrow},
			key.Filter{Focus: m, Name: key.NameDownArrow},
			key.Filter{Focus: m, Name: key.NameReturn},
			key.Filter{Focus: m, Name: key.NameEnter},
		)
		if !ok {
			break
		}
		switch e := e.(type) {
		case pointer.Event:
			m.open = false
		case key.Event:
			if e.State != key.Press {
				continue
			}
			switch e.Name {
			case key.NameEscape:
				m.open = false
			case key.NameUpArrow:
				m.moveFocus(items, -1)
			case key.NameDownArrow:
				m.moveFocus(items, 1)
			case key.NameReturn, key.NameEnter:
				// A click of the row would be dropped by its layout in this frame.
				if m.focused >= 0 && m.focused < len(items) && items[m.focused].OnClick != nil {
					m.open = false
					items[m.focused].OnClick()
					gtx.Execute(op.InvalidateCmd{})
					return
				}
			}
		}
	}
}

func (m *DropMenu) moveFocus(items []MenuItem, delta int) {
	next := m.focused
	if next < 0 && delta < 0 {
		next = 0
	}
	for range items {
		next = (next + delta + len(items)) % len(items)
		if items[next].OnClick != nil {
			m.focused = next
			m.list.ScrollTo(next)
			return
		}
	}
}

// Layout lays out the button, and the menu on top of all other widgets if it is open.
func (m *DropMenu) Layout(gtx C, th *theme.Theme, button layout.Widget, items []MenuItem) D {
	if m.open {
		m.update(gtx, items)
	}
	dims := button(gtx)
	if !m.open {
		return dims
	}

	// Close the menu if the pointer is pressed anywhere else.
	macro := op.Record(gtx.Ops)
	scrim := clip.Rect{Min: image.Pt(-1e6, -1e6), Max: image.Pt(1e6, 1e6)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &m.open)
	scrim.Pop()

	panel := op.Record(gtx.Ops)
	size := m.layoutPanel(gtx, th, items)
	call := panel.Stop()

	gap := gtx.Dp(unit.Dp(4))
	pos := image.Pt(0, dims.Size.Y+gap)
	if m.AlignEnd {
		pos.X = dims.Size.X - size.X
	}
	if m.Above {
		pos.Y = -size.Y - gap
	}
	pos.X += m.Shift
	offset := op.Offset(pos).Push(gtx.Ops)
	call.Add(gtx.Ops)
	offset.Pop()
	op.Defer(gtx.Ops, macro.Stop())

	return dims
}

func (m *DropMenu) layoutPanel(gtx C, th *theme.Theme, items []MenuItem) image.Point {
	width := m.Width
	if width == 0 {
		width = unit.Dp(220)
	}
	gtx.Constraints = layout.Constraints{
		Min: image.Pt(gtx.Dp(width), 0),
		Max: image.Pt(gtx.Dp(width), gtx.Dp(unit.Dp(380))),
	}

	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx C) D {
		m.list.Axis = layout.Vertical
		return m.list.List.Layout(gtx, len(items), func(gtx C, i int) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return m.layoutItem(gtx, th, i, items[i])
		})
	})
	call := macro.Stop()

	Shadow(gtx, dims.Size, unit.Dp(8))
	defer clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(unit.Dp(8))).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, misc.WithAlpha(th.Bg, 0xff))
	event.Op(gtx.Ops, m)
	call.Add(gtx.Ops)
	StrokeRounded(gtx, dims.Size, unit.Dp(8), unit.Dp(1), LineColor(th))
	return dims.Size
}

func (m *DropMenu) layoutItem(gtx C, th *theme.Theme, i int, item MenuItem) D {
	if item.Label == "" {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx C) D { return HLine(gtx, th) })
	}

	inset := layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(8), Right: unit.Dp(8)}
	if item.OnClick == nil {
		return inset.Layout(gtx, func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.85, item.Label)
			lb.Color = FaintColor(th)
			return lb.Layout(gtx)
		})
	}

	return Row(gtx, th, &m.clicks[i], i == m.focused, inset, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				icon, fg := item.Icon, MutedColor(th)
				if item.Checked {
					icon, fg = checkIcon, th.ContrastBg
				}
				if icon == nil {
					return D{Size: image.Pt(gtx.Sp(th.TextSize*1.1), 0)}
				}
				return icon.Layout(gtx, fg, th.TextSize*1.1)
			}),
			layout.Flexed(1, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						lb := material.Label(th.Theme, th.TextSize, item.Label)
						lb.MaxLines = 1
						return lb.Layout(gtx)
					}),
					layout.Rigid(func(gtx C) D {
						if item.Description == "" {
							return D{}
						}
						lb := material.Label(th.Theme, th.TextSize*0.85, item.Description)
						lb.Color = FaintColor(th)
						lb.MaxLines = 2
						return lb.Layout(gtx)
					}),
				)
			}),
			layout.Rigid(func(gtx C) D {
				if item.Detail == "" {
					return D{}
				}
				gtx.Constraints.Min.X = 0
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(160)))
				lb := material.Label(th.Theme, th.TextSize*0.85, item.Detail)
				lb.Color = FaintColor(th)
				lb.MaxLines = 1
				return lb.Layout(gtx)
			}),
		)
	})
}
