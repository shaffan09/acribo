package navpanel

import (
	"image"
	"path/filepath"

	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/filetree"
	"looz.ws/typstify/widgets/icons"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

var closeIcon = icons.NewSvgIcon(icons.X)

const maxTabWidth = unit.Dp(200)

// IconProvider is implemented by views with an own icon for their tab.
type IconProvider interface {
	TabIcon() *icons.SvgIcon
}

// Tabbar shows a tab for each of the opened views.
type Tabbar struct {
	vm   view.ViewManager
	list layout.List
	tabs map[view.View]*tab
	// current is the view that was selected in the last frame.
	current view.View
}

type tab struct {
	click    gesture.Click
	closeBtn widget.Clickable
	hovering bool
	middle   bool // the middle button is pressed
}

func NewTabbar(vm view.ViewManager) *Tabbar {
	tb := &Tabbar{vm: vm, tabs: make(map[view.View]*tab)}
	tb.list.Alignment = layout.Middle
	// Scroll with the mouse wheel without pressing Shift.
	tb.list.ScrollAnyAxis = true
	return tb
}

// CloseTab closes a tab and resumes the view which is visible afterwards.
func CloseTab(vm view.ViewManager, idx int) {
	vm.CloseTab(idx)
	vm.SwitchTab(vm.CurrentViewIndex())
	vm.Invalidate()
}

func (t *tab) update(gtx C) (selected, closed bool) {
	for {
		e, ok := gtx.Event(pointer.Filter{
			Target: t, Kinds: pointer.Enter | pointer.Leave | pointer.Press | pointer.Release | pointer.Cancel,
		})
		if !ok {
			break
		}
		pe, ok := e.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Enter:
			t.hovering = true
		case pointer.Leave, pointer.Cancel:
			t.hovering, t.middle = false, false
		case pointer.Press:
			t.middle = pe.Buttons.Contain(pointer.ButtonTertiary)
		case pointer.Release:
			closed = closed || t.middle && t.hovering
			t.middle = false
		}
	}

	for {
		e, ok := t.click.Update(gtx.Source)
		if !ok {
			break
		}
		// Select the tab when it is pressed, like other editors.
		if e.Kind == gesture.KindPress {
			selected = true
		}
	}
	return selected, closed || t.closeBtn.Clicked(gtx)
}

// Layout lays out the tabs in the available space.
func (tb *Tabbar) Layout(gtx C, th *theme.Theme) D {
	size := gtx.Constraints.Max

	views := tb.vm.OpenedViews()
	for i, vw := range views {
		t := tb.tabs[vw]
		if t == nil {
			t = &tab{}
			tb.tabs[vw] = t
		}
		selected, closed := t.update(gtx)
		if closed {
			CloseTab(tb.vm, i)
			break
		}
		if selected && tb.vm.CurrentViewIndex() != i {
			tb.vm.SwitchTab(i)
			tb.vm.Invalidate()
		}
	}

	// The views may have changed.
	views = tb.vm.OpenedViews()
	if len(tb.tabs) > len(views) {
		tabs := make(map[view.View]*tab, len(views))
		for _, vw := range views {
			if t := tb.tabs[vw]; t != nil {
				tabs[vw] = t
			}
		}
		tb.tabs = tabs
	}
	if len(views) == 0 {
		tb.current = nil
		return D{Size: size}
	}

	current := tb.vm.CurrentViewIndex()
	if views[current] != tb.current {
		tb.current = views[current]
		if pos := tb.list.Position; current <= pos.First || current >= pos.First+pos.Count-1 {
			tb.list.ScrollTo(current)
		}
	}

	names := make(map[string]int)
	for _, vw := range views {
		names[vw.Title()]++
	}
	gtx.Constraints.Min = image.Pt(0, size.Y)
	tb.list.Layout(gtx, len(views), func(gtx C, i int) D {
		t := tb.tabs[views[i]]
		if t == nil {
			t = &tab{}
			tb.tabs[views[i]] = t
		}
		return t.layout(gtx, th, views[i], i == current, names[views[i].Title()] > 1)
	})
	return D{Size: size}
}

func (t *tab) layout(gtx C, th *theme.Theme, vw view.View, selected, ambiguous bool) D {
	height := gtx.Constraints.Max.Y
	title := vw.Title()
	icon, iconColor := filetree.ChooseFileIcon(title), filetree.FileIconColor(th, title)
	location := vw.Location()
	path := location.Query().Get("path")
	if provider, ok := vw.(IconProvider); ok {
		icon, iconColor = provider.TabIcon(), widgets.MutedColor(th)
	} else if path == "" {
		icon = nil
	}

	fg := widgets.MutedColor(th)
	if selected || t.hovering {
		fg = th.Fg
	}

	macro := op.Record(gtx.Ops)
	gtx.Constraints = layout.Constraints{Min: image.Pt(0, height), Max: image.Pt(gtx.Dp(maxTabWidth), height)}
	dims := layout.Inset{Left: unit.Dp(12), Right: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if icon == nil {
					return D{}
				}
				return icon.Layout(gtx, iconColor, th.TextSize*1.05)
			}),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				// Leave space for the button.
				gtx.Constraints.Max.X = max(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(26)), 0)
				return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(unit.Dp(5))}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						lb := material.Label(th.Theme, th.TextSize, title)
						lb.Color = fg
						lb.MaxLines = 1
						return lb.Layout(gtx)
					}),
					layout.Rigid(func(gtx C) D {
						if !ambiguous || path == "" {
							return D{}
						}
						lb := material.Label(th.Theme, th.TextSize*0.85, filepath.Base(filepath.Dir(path)))
						lb.Color = widgets.FaintColor(th)
						lb.MaxLines = 1
						return lb.Layout(gtx)
					}),
				)
			}),
			layout.Rigid(func(gtx C) D { return t.layoutClose(gtx, th, selected || t.hovering) }),
		)
	})
	call := macro.Stop()

	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	line := max(1, gtx.Dp(unit.Dp(1)))
	switch {
	case selected:
		// The selected tab is connected with the content below.
		paint.Fill(gtx.Ops, th.Bg)
		paint.FillShape(gtx.Ops, th.ContrastBg, clip.Rect{Max: image.Pt(dims.Size.X, gtx.Dp(unit.Dp(2)))}.Op())
	case t.hovering:
		paint.FillShape(gtx.Ops, widgets.HoverColor(th), clip.Rect{Max: image.Pt(dims.Size.X, dims.Size.Y-line)}.Op())
	}
	paint.FillShape(gtx.Ops, widgets.LineColor(th), clip.Rect{Min: image.Pt(dims.Size.X-line, 0), Max: dims.Size}.Op())

	t.click.Add(gtx.Ops)
	event.Op(gtx.Ops, t)
	call.Add(gtx.Ops)
	return dims
}

func (t *tab) layoutClose(gtx C, th *theme.Theme, visible bool) D {
	size := image.Pt(gtx.Dp(unit.Dp(18)), gtx.Dp(unit.Dp(18)))
	if !visible {
		return D{Size: size}
	}
	gtx.Constraints = layout.Exact(size)
	return t.closeBtn.Layout(gtx, func(gtx C) D {
		fg := widgets.MutedColor(th)
		if t.closeBtn.Hovered() {
			fg = th.Fg
			widgets.FillRounded(gtx, size, unit.Dp(4), widgets.HoverColor(th))
		}
		return layout.Center.Layout(gtx, func(gtx C) D { return closeIcon.Layout(gtx, fg, th.TextSize) })
	})
}
