package references

import (
	"image"
	"slices"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"acribo/typst/bibtex"
	"acribo/utils"
	"acribo/widgets"
)

// Item is a row of a List.
type Item struct {
	// ID identifies the item after a change.
	ID string
	// Title is the author and the year of a reference, and Detail its title.
	Title, Detail string
	Key           string
	// Search is the text which is searched.
	Search string
	// Uses is the number of citations.
	Uses int
	// Problem is set if something is wrong with the reference.
	Problem string
	Checked bool
}

// NewItem returns the item for a reference.
func NewItem(id string, r bibtex.Reference) Item {
	return Item{ID: id, Title: r.Label(), Detail: r.Title, Key: r.Key, Search: r.Text()}
}

// EventKind is what the user does with an item of a List.
type EventKind uint8

const (
	// Selected is reported for the arrow keys.
	Selected EventKind = iota
	Clicked
	// Opened is reported for a double click, after Clicked.
	Opened
	// Confirmed is reported for the enter key.
	Confirmed
)

type Event struct {
	Kind EventKind
	ID   string
}

// List is a list of references which can be searched.
type List struct {
	// Selected is the ID of the selected item.
	Selected string

	search  widget.Editor
	needle  string
	items   []Item
	visible []Item
	clicks  map[string]*widget.Clickable
	list    widget.List
	focus   bool
}

// SetItems changes the content. It has to be called only if something has changed.
func (l *List) SetItems(items []Item) {
	l.items = items
	clicks := map[string]*widget.Clickable{}
	for _, item := range items {
		if clicks[item.ID] = l.clicks[item.ID]; clicks[item.ID] == nil {
			clicks[item.ID] = new(widget.Clickable)
		}
	}
	l.clicks = clicks
	l.filter()
}

func (l *List) filter() {
	words := strings.Fields(strings.ToLower(l.needle))
	l.visible = l.visible[:0]
	for _, item := range l.items {
		text := strings.ToLower(item.Search)
		if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
			l.visible = append(l.visible, item)
		}
	}
}

// Focus moves the keyboard focus to the search field.
func (l *List) Focus() { l.focus = true }

// Focused reports whether the list has the keyboard focus.
func (l *List) Focused(gtx C) bool { return gtx.Focused(&l.search) }

// Len returns the number of items which match the search.
func (l *List) Len() int { return len(l.visible) }

func (l *List) index() int {
	return slices.IndexFunc(l.visible, func(item Item) bool { return item.ID == l.Selected })
}

// Reveal scrolls to the selected item.
func (l *List) Reveal() {
	if i := l.index(); i >= 0 {
		l.list.ScrollTo(i)
	}
}

// Update returns what the user has done.
func (l *List) Update(gtx C) []Event {
	l.search.SingleLine = true
	if l.focus {
		l.focus = false
		gtx.Execute(key.FocusCmd{Tag: &l.search})
	}
	var events []Event
	for {
		// The keys have to be read before the search field gets them.
		evt, ok := gtx.Event(
			key.Filter{Focus: &l.search, Name: key.NameUpArrow}, key.Filter{Focus: &l.search, Name: key.NameDownArrow},
			key.Filter{Focus: &l.search, Name: key.NameReturn}, key.Filter{Focus: &l.search, Name: key.NameEnter},
			key.Filter{Focus: &l.search, Name: key.NameEscape},
		)
		if !ok {
			break
		}
		e, ok := evt.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		at := l.index()
		switch e.Name {
		case key.NameEscape:
			l.search.SetText("")
		case key.NameUpArrow, key.NameDownArrow:
			next := at + 1
			if e.Name == key.NameUpArrow {
				next = max(at-1, 0)
			}
			if next < len(l.visible) {
				l.Selected = l.visible[next].ID
				l.list.ScrollTo(next)
				events = append(events, Event{Selected, l.Selected})
			}
		default:
			if at < 0 && len(l.visible) > 0 {
				at = 0
				l.Selected = l.visible[0].ID
			}
			if at >= 0 {
				events = append(events, Event{Confirmed, l.Selected})
			}
		}
	}
	for {
		if _, ok := l.search.Update(gtx); !ok {
			break
		}
	}
	if text := l.search.Text(); text != l.needle {
		l.needle = text
		l.filter()
		l.list.Position = layout.Position{}
	}

	for _, item := range l.visible {
		for {
			click, ok := l.clicks[item.ID].Update(gtx)
			if !ok {
				break
			}
			l.Selected = item.ID
			kind := Clicked
			if click.NumClicks == 2 {
				kind = Opened
			}
			events = append(events, Event{kind, item.ID})
			// The arrow keys continue to work.
			gtx.Execute(key.FocusCmd{Tag: &l.search})
		}
	}
	return events
}

// LayoutSearch lays out the search field.
func (l *List) LayoutSearch(gtx C, th *theme.Theme, hint string) D {
	return layoutInput(gtx, th, &l.search, hint, false)
}

// Layout lays out the items. actions are displayed at the end of a row, and can be nil.
func (l *List) Layout(gtx C, th *theme.Theme, actions func(gtx C, item Item) D) D {
	l.list.Axis = layout.Vertical
	list := material.List(th.Theme, &l.list)
	list.AnchorStrategy = material.Overlay
	list.ScrollbarStyle = utils.MakeScrollbar(th.Theme, list.Scrollbar, misc.WithAlpha(th.Fg, 0x30))
	return list.Layout(gtx, len(l.visible), func(gtx C, i int) D {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx C) D {
			return l.layoutItem(gtx, th, l.visible[i], actions)
		})
	})
}

func (l *List) layoutItem(gtx C, th *theme.Theme, item Item, actions func(gtx C, item Item) D) D {
	click := l.clicks[item.ID]
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	inset := layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(8), Right: unit.Dp(8)}
	active := item.ID == l.Selected || item.Checked

	// The buttons cover the end of the row.
	var buttons image.Point
	var call op.CallOp
	pad := gtx.Dp(unit.Dp(4))
	covered := 0
	if actions != nil && (item.ID == l.Selected || click.Hovered()) {
		gtx := gtx
		gtx.Constraints.Min = image.Point{}
		macro := op.Record(gtx.Ops)
		buttons = actions(gtx, item).Size
		call = macro.Stop()
		if buttons.X > 0 {
			covered = max(buttons.X+pad-gtx.Dp(inset.Right), 0)
		}
	}
	dims := widgets.Row(gtx, th, click, active, inset, func(gtx C) D {
		children := []layout.FlexChild{layout.Flexed(1, func(gtx C) D { return l.layoutText(gtx, th, item, covered) })}
		if item.Checked {
			children = slices.Insert(children, 0, layout.Rigid(func(gtx C) D { return checkIcon.Layout(gtx, th.ContrastBg, th.TextSize*1.1) }))
		}
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx, children...)
	})
	if buttons.X > 0 {
		stack := op.Offset(image.Pt(dims.Size.X-buttons.X-pad, (dims.Size.Y-buttons.Y)/2)).Push(gtx.Ops)
		widgets.FillRounded(gtx, buttons, widgets.Radius, misc.WithAlpha(th.Bg2, 0xff))
		call.Add(gtx.Ops)
		stack.Pop()
	}
	return dims
}

// layoutText lays out the two lines of a row. covered is the width at the end which is covered
// by buttons.
func (l *List) layoutText(gtx C, th *theme.Theme, item Item, covered int) D {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = 0
					lb := material.Label(th.Theme, th.TextSize, item.Title)
					lb.Font.Weight = font.Medium
					lb.MaxLines = 1
					return lb.Layout(gtx)
				}),
				layout.Flexed(1, func(gtx C) D {
					if item.Key == item.Title {
						return D{Size: image.Pt(gtx.Constraints.Max.X, 0)}
					}
					return layout.E.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min.X = 0
						lb := material.Label(th.Theme, th.TextSize*0.85, item.Key)
						lb.Color = widgets.FaintColor(th)
						lb.MaxLines = 1
						return lb.Layout(gtx)
					})
				}),
			)
		}),
		layout.Rigid(func(gtx C) D {
			detail := item.Detail
			var children []layout.FlexChild
			if item.Problem != "" {
				detail = item.Problem
				children = append(children, layout.Rigid(func(gtx C) D { return problemIcon.Layout(gtx, warningColor, th.TextSize*0.95) }))
			}
			children = append(children, layout.Flexed(1, func(gtx C) D {
				lb := mutedLabel(th, detail)
				lb.MaxLines = 1
				return lb.Layout(gtx)
			}))
			if covered > 0 {
				children = append(children, layout.Rigid(func(gtx C) D { return D{Size: image.Pt(covered, 0)} }))
			} else if item.Uses > 0 {
				children = append(children, layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = 0
					lb := mutedLabel(th, itoa(item.Uses)+"×")
					lb.Color = widgets.FaintColor(th)
					return lb.Layout(gtx)
				}))
			}
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(5))}.Layout(gtx, children...)
		}),
	)
}
