package editor

import (
	"image"
	"math"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/op/clip"
)

const (
	// swipeTimeout is the pause after which another swipe begins.
	swipeTimeout = 150 * time.Millisecond
	// swipeDecay is the weight of the previous distances of a swipe, so that its direction
	// can change without a pause.
	swipeDecay = 0.8
)

// swipe scrolls the editor horizontally with a touchpad or a tilting mouse wheel. The
// gvcode editor ignores the horizontal distance unless the shift key is pressed.
//
// A swipe is rarely straight, so only the main direction is scrolled.
type swipe struct {
	// distance of the current swipe.
	x, y float32
	// rest is the part of a pixel which is not scrolled yet.
	rest float32
	last time.Time
	// unusedY is the vertical distance the editor did not use, as the start or the end of
	// the text is reached.
	unusedY float32
}

// layoutSwipe registers the area of the editor for horizontal scrolling. It has to be on top
// of the editor to receive the events first, other events are passed through.
func (me *TextEditor) layoutSwipe(gtx C, size image.Point) {
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &me.swipe)
}

// updateSwipe scrolls horizontally. scrolledY is the vertical distance which has been
// scrolled by the editor for the events of the same frame.
func (me *TextEditor) updateSwipe(gtx C, scrolledY int) {
	s := &me.swipe
	view := me.state.TextView()
	offset := view.ScrollOff().X

	var x float32
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  s,
			Kinds:   pointer.Scroll,
			ScrollX: pointer.ScrollRange{Min: -offset, Max: max(0, view.ScrollBounds().Max.X-offset)},
		})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Scroll {
			x += e.Scroll.X
		}
	}

	y := float32(scrolledY) + s.unusedY
	s.unusedY = 0
	if x == 0 && y == 0 {
		return
	}

	if gtx.Now.Sub(s.last) > swipeTimeout {
		s.x, s.y, s.rest = 0, 0, 0
	}
	s.last = gtx.Now
	s.x = s.x*swipeDecay + float32(math.Abs(float64(x)))
	s.y = s.y*swipeDecay + float32(math.Abs(float64(y)))
	if s.x <= s.y {
		s.rest = 0
		return
	}

	s.rest += x
	dist := int(s.rest)
	s.rest -= float32(dist)
	view.ScrollRel(dist, -scrolledY)
}
