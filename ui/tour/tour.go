// Package tour introduces the window to new users. It highlights one part of the window
// after the other, and explains it in a card next to it.
package tour

import (
	"fmt"
	"image"
	"image/color"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/widgets"
	"gioui.org/f32"
	"gioui.org/font"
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
)

type (
	C = layout.Context
	D = layout.Dimensions
)

// Target is a part of the window.
type Target int

const (
	// Window is shown without a highlight.
	Window Target = iota
	Sidebar
	Editor
	EditorHeader
	Preview
	// PreviewButton is used instead of Preview if that is not shown in the window.
	PreviewButton
	SearchButton
	// Actions are the buttons for the export and the assistant.
	Actions
	SettingsButton
)

// Host is the window which is explained.
type Host interface {
	// HasTarget reports whether a target exists. The steps of missing ones are skipped.
	HasTarget(target Target) bool
	// ShowTarget is called before a target is highlighted.
	ShowTarget(target Target)
	// TourFinished is called after the last step, or if the tour is skipped.
	TourFinished()
}

const (
	cardWidth  = unit.Dp(340)
	cardGap    = unit.Dp(14)
	cardMargin = unit.Dp(12)
)

var scrimColor = color.NRGBA{A: 0x90}

// Tour is the overlay of the window.
type Tour struct {
	host   Host
	keymap *keymap.Keymap

	visible bool
	current int // index of steps
	// card is the area which was covered in the last frame.
	card image.Rectangle

	next, back, skip widget.Clickable
}

func New(host Host, km *keymap.Keymap) *Tour { return &Tour{host: host, keymap: km} }

func (t *Tour) IsVisible() bool { return t.visible }

// Target returns the part of the window which is explained now.
func (t *Tour) Target() Target { return steps[t.current].target }

// Covers reports whether the card is drawn above of the area.
func (t *Tour) Covers(area image.Rectangle) bool { return t.visible && t.card.Overlaps(area) }

// Start shows the first step.
func (t *Tour) Start() {
	t.visible = true
	t.current = 0
	t.card = image.Rectangle{}
	t.host.ShowTarget(t.Target())
}

func (t *Tour) finish() {
	t.visible = false
	t.host.TourFinished()
}

// move goes to the next available step in the direction of delta. The tour is finished after
// the last one.
func (t *Tour) move(delta int) {
	for i := t.current + delta; i >= 0; i += delta {
		if i >= len(steps) {
			t.finish()
			return
		}
		if t.host.HasTarget(steps[i].target) {
			t.current = i
			t.card = image.Rectangle{}
			t.host.ShowTarget(t.Target())
			return
		}
	}
}

// progress returns the number of the current step, and the number of available ones.
func (t *Tour) progress() (current, count int) {
	for i, s := range steps {
		if i != t.current && !t.host.HasTarget(s.target) {
			continue
		}
		count++
		if i <= t.current {
			current++
		}
	}
	return current, count
}

// Update handles events. It has to be called in every frame before other widgets.
func (t *Tour) Update(gtx C) {
	if !t.visible {
		return
	}
	// The text below must not be edited.
	if !gtx.Focused(t) {
		gtx.Execute(key.FocusCmd{Tag: t})
	}

	delta := 0
	for {
		e, ok := gtx.Event(
			key.FocusFilter{Target: t},
			pointer.Filter{Target: t, Kinds: pointer.Press | pointer.Release | pointer.Scroll,
				ScrollX: pointer.ScrollRange{Min: -1e6, Max: 1e6}, ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6}},
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: key.NameReturn},
			key.Filter{Name: key.NameEnter},
			key.Filter{Name: key.NameRightArrow},
			key.Filter{Name: key.NameLeftArrow},
		)
		if !ok {
			break
		}
		ke, ok := e.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		switch ke.Name {
		case key.NameEscape:
			t.finish()
			return
		case key.NameLeftArrow:
			delta = -1
		default:
			delta = 1
		}
	}
	switch {
	case t.skip.Clicked(gtx):
		t.finish()
		return
	case t.next.Clicked(gtx):
		delta = 1
	case t.back.Clicked(gtx):
		delta = -1
	}
	if delta != 0 {
		t.move(delta)
		gtx.Execute(op.InvalidateCmd{})
	}
}

// Layout draws the current step on top of the window. The areas of the targets are relative
// to the window.
func (t *Tour) Layout(gtx C, th *theme.Theme, areas map[Target]image.Rectangle) {
	if !t.visible {
		return
	}
	size := gtx.Constraints.Max
	target := areas[t.Target()].Intersect(image.Rectangle{Max: size})

	macro := op.Record(gtx.Ops)
	t.layoutScrim(gtx, th, size, target)

	cardMacro := op.Record(gtx.Ops)
	cgtx := gtx
	width := min(gtx.Dp(cardWidth), size.X-2*gtx.Dp(cardMargin))
	cgtx.Constraints = layout.Constraints{Min: image.Pt(width, 0), Max: image.Pt(width, size.Y)}
	dims := t.layoutCard(cgtx, th)
	card := cardMacro.Stop()

	pos := place(size, target, dims.Size, gtx.Dp(cardGap), gtx.Dp(cardMargin))
	t.card = image.Rectangle{Max: dims.Size}.Add(pos)
	func() {
		defer op.Offset(pos).Push(gtx.Ops).Pop()
		widgets.Shadow(gtx, dims.Size, widgets.RadiusLarge)
		widgets.FillRounded(gtx, dims.Size, widgets.RadiusLarge, misc.WithAlpha(th.Bg, 0xff))
		card.Add(gtx.Ops)
		widgets.StrokeRounded(gtx, dims.Size, widgets.RadiusLarge, unit.Dp(1), widgets.LineColor(th))
	}()
	// Open menus and tooltips are deferred too, and have to be below.
	op.Defer(gtx.Ops, macro.Stop())
}

// layoutScrim darkens everything but the target, and blocks all of it.
func (t *Tour) layoutScrim(gtx C, th *theme.Theme, size image.Point, target image.Rectangle) {
	func() {
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, t)
		pointer.CursorDefault.Add(gtx.Ops)
	}()
	if target.Empty() {
		paint.FillShape(gtx.Ops, scrimColor, clip.Rect{Max: size}.Op())
		return
	}

	var path clip.Path
	path.Begin(gtx.Ops)
	w, h := float32(size.X), float32(size.Y)
	path.MoveTo(f32.Pt(0, 0))
	path.LineTo(f32.Pt(w, 0))
	path.LineTo(f32.Pt(w, h))
	path.LineTo(f32.Pt(0, h))
	path.Close()
	// The other direction makes a hole.
	r := float32(gtx.Dp(widgets.Radius))
	x0, y0, x1, y1 := float32(target.Min.X), float32(target.Min.Y), float32(target.Max.X), float32(target.Max.Y)
	path.MoveTo(f32.Pt(x0+r, y0))
	path.QuadTo(f32.Pt(x0, y0), f32.Pt(x0, y0+r))
	path.LineTo(f32.Pt(x0, y1-r))
	path.QuadTo(f32.Pt(x0, y1), f32.Pt(x0+r, y1))
	path.LineTo(f32.Pt(x1-r, y1))
	path.QuadTo(f32.Pt(x1, y1), f32.Pt(x1, y1-r))
	path.LineTo(f32.Pt(x1, y0+r))
	path.QuadTo(f32.Pt(x1, y0), f32.Pt(x1-r, y0))
	path.Close()
	paint.FillShape(gtx.Ops, scrimColor, clip.Outline{Path: path.End()}.Op())

	defer op.Offset(target.Min).Push(gtx.Ops).Pop()
	widgets.StrokeRounded(gtx, target.Size(), widgets.Radius, unit.Dp(2), th.ContrastBg)
}

// place returns the position of the card: below of a small target, next to a large one, or inside of it if there is no
// space left. It is centered without a target.
func place(window image.Point, target image.Rectangle, card image.Point, gap, margin int) image.Point {
	if target.Empty() {
		return window.Sub(card).Div(2)
	}
	clamp := func(pos image.Point) image.Point {
		return image.Pt(
			max(margin, min(pos.X, window.X-margin-card.X)),
			max(margin, min(pos.Y, window.Y-margin-card.Y)),
		)
	}
	center := target.Min.Add(target.Max).Sub(card).Div(2)
	fitsBelow := target.Max.Y+gap+card.Y+margin <= window.Y
	switch {
	case fitsBelow && target.Dy() < card.Y/2:
		// Next to a button are other ones.
		return clamp(image.Pt(center.X, target.Max.Y+gap))
	case target.Max.X+gap+card.X+margin <= window.X:
		return clamp(image.Pt(target.Max.X+gap, center.Y))
	case target.Min.X-gap-card.X >= margin:
		return clamp(image.Pt(target.Min.X-gap-card.X, center.Y))
	case fitsBelow:
		return clamp(image.Pt(center.X, target.Max.Y+gap))
	case target.Min.Y-gap-card.Y >= margin:
		return clamp(image.Pt(center.X, target.Min.Y-gap-card.Y))
	}
	// The end of the target is most likely empty.
	return clamp(image.Pt(center.X, target.Max.Y-card.Y-2*gap))
}

func (t *Tour) layoutCard(gtx C, th *theme.Theme) D {
	current, count := t.progress()
	s := steps[t.current]
	return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*1.2, s.title())
				lb.Font.Weight = font.SemiBold
				return lb.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx C) D { return t.layoutTexts(gtx, th, s.texts) }),
			layout.Rigid(layout.Spacer{Height: unit.Dp(16)}.Layout),
			layout.Rigid(func(gtx C) D { return t.layoutButtons(gtx, th, current, count) }),
		)
	})
}

// layoutTexts lays out the paragraphs, each with the keys of its command.
func (t *Tour) layoutTexts(gtx C, th *theme.Theme, texts []paragraph) D {
	children := make([]layout.FlexChild, 0, len(texts))
	for _, p := range texts {
		children = append(children, layout.Rigid(func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize, p.text())
					lb.Color = widgets.MutedColor(th)
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					chords := t.keymap.Bindings(p.command)
					if len(chords) == 0 {
						return D{}
					}
					return widgets.KeyCaps(gtx, th, chords[0].Keys())
				}),
			)
		}))
	}
	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(12))}.Layout(gtx, children...)
}

func (t *Tour) layoutButtons(gtx C, th *theme.Theme, current, count int) D {
	button := func(click *widget.Clickable, text string, primary bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			return widgets.ButtonStyle{Text: text, Primary: primary}.Layout(gtx, th, click)
		})
	}
	children := []layout.FlexChild{
		layout.Flexed(1, func(gtx C) D {
			return widgets.Expand(gtx, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.9, fmt.Sprintf("%d / %d", current, count))
				lb.Color = widgets.FaintColor(th)
				lb.MaxLines = 1
				return lb.Layout(gtx)
			})
		}),
	}
	if current < count {
		children = append(children, button(&t.skip, i18n.Translate("Skip"), false))
	}
	if current > 1 {
		children = append(children, button(&t.back, i18n.Translate("Back"), false))
	}
	next := i18n.Translate("Next")
	switch {
	case current == count:
		next = i18n.Translate("Start Writing")
	case current == 1:
		next = i18n.Translate("Show Me Around")
	}
	children = append(children, button(&t.next, next, true))
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx, children...)
}
