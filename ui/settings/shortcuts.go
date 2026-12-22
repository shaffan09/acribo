package settings

import (
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	gvwidget "github.com/oligo/gioview/widget"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

var (
	addIcon    = icons.NewSvgIcon(icons.Plus)
	removeIcon = icons.NewSvgIcon(icons.X)
	resetIcon  = icons.NewSvgIcon(icons.RotateCcw)
)

// ShortcutsView lists the commands, and lets the user change their keyboard shortcuts.
type ShortcutsView struct {
	keymap *keymap.Keymap
	filter gvwidget.TextField
	rows   map[keymap.ID]*shortcutRow

	resetAll, confirmReset, cancelReset widget.Clickable
	confirming                          bool

	recorder recorder
	err      error
}

// shortcutRow is the state of the widgets of a command.
type shortcutRow struct {
	chords  []chordState
	add     widgets.IconButton
	reset   widgets.IconButton
	replace widget.Clickable
	cancel  widget.Clickable
}

type chordState struct {
	edit   widget.Clickable
	remove widget.Clickable
}

// recorder waits for a new shortcut.
type recorder struct {
	active  bool
	started bool
	focused bool
	command keymap.ID
	// index is the shortcut to replace, or -1 to add one.
	index int
	// chord is the new shortcut, which is used by the commands in conflicts.
	chord keymap.Chord
	// until is the time to wait for a second key. It is zero if none is expected.
	until     time.Time
	conflicts []keymap.Command
	err       error
}

// secondKeyDelay is the time to press the second key of a shortcut like Cmd+K F.
const secondKeyDelay = 1200 * time.Millisecond

func NewShortcutsView(km *keymap.Keymap) *ShortcutsView {
	return &ShortcutsView{keymap: km, rows: make(map[keymap.ID]*shortcutRow)}
}

func (v *ShortcutsView) Title() string { return i18n.Translate("Keyboard Shortcuts") }

func (v *ShortcutsView) row(id keymap.ID) *shortcutRow {
	row := v.rows[id]
	if row == nil {
		row = &shortcutRow{}
		v.rows[id] = row
	}
	return row
}

func (v *ShortcutsView) record(id keymap.ID, index int) {
	v.recorder = recorder{active: true, command: id, index: index}
	v.err = nil
}

// bind saves the recorded shortcut.
func (v *ShortcutsView) bind() {
	r := v.recorder
	chords := v.keymap.Bindings(r.command)
	if r.index >= 0 && r.index < len(chords) {
		chords[r.index] = r.chord
	} else {
		chords = append(chords, r.chord)
	}
	// The same shortcut may be entered twice.
	unique := chords[:0:0]
	seen := make(map[keymap.Chord]bool)
	for _, chord := range chords {
		if !seen[chord] {
			seen[chord] = true
			unique = append(unique, chord)
		}
	}
	v.err = v.keymap.Bind(r.command, unique...)
	v.recorder = recorder{}
}

// finish saves the recorded shortcut, unless it is already used.
func (v *ShortcutsView) finish() {
	r := &v.recorder
	r.until = time.Time{}
	if r.err = r.chord.Validate(); r.err != nil {
		return
	}
	if r.conflicts = v.keymap.Conflicts(r.command, r.chord); len(r.conflicts) == 0 {
		v.bind()
	}
}

// updateRecorder handles the keys pressed while recording.
func (v *ShortcutsView) updateRecorder(gtx C) {
	r := &v.recorder
	if !r.active {
		return
	}
	defer func() {
		if v.recorder.active {
			// Otherwise the shortcuts would be executed instead of recorded.
			v.keymap.Suspend()
		} else {
			// The new shortcut is active after the next frame.
			gtx.Execute(op.InvalidateCmd{})
		}
	}()
	if !r.started {
		r.started = true
		gtx.Execute(key.FocusCmd{Tag: r})
		gtx.Execute(op.InvalidateCmd{})
	}

	const anyModifier = key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper
	filters := []event.Filter{key.FocusFilter{Target: r}, key.Filter{Focus: r, Optional: anyModifier}}
	// These keys move the focus if they are not requested by name.
	for _, name := range []key.Name{key.NameTab, key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow} {
		filters = append(filters, key.Filter{Focus: r, Name: name, Optional: anyModifier})
	}
	for {
		e, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		switch e := e.(type) {
		case key.Event:
			if e.State != key.Press {
				continue
			}
			if e.Name == key.NameEscape && e.Modifiers == 0 {
				v.recorder = recorder{}
				return
			}
			if e.Name == key.NameReturn && e.Modifiers == 0 && len(r.conflicts) > 0 {
				v.bind()
				return
			}
			if e.Name == key.NameReturn && e.Modifiers == 0 && !r.until.IsZero() {
				v.finish()
				return
			}
			chord, ok := keymap.ChordOf(e)
			if !ok {
				continue
			}
			if !r.until.IsZero() {
				r.chord = r.chord.Followed(chord)
				v.finish()
				return
			}
			r.chord = chord
			r.conflicts = nil
			if r.err = chord.Validate(); r.err == nil {
				r.until = gtx.Now.Add(secondKeyDelay)
			}
		}
	}
	if !r.until.IsZero() {
		if !gtx.Now.Before(r.until) {
			v.finish()
			return
		}
		gtx.Execute(op.InvalidateCmd{At: r.until})
	}

	// A new handler gets an event that it is not focused, so the events are not used here.
	focused := gtx.Focused(r)
	if r.focused && !focused && len(r.conflicts) == 0 {
		v.recorder = recorder{}
		return
	}
	r.focused = focused
}

func (v *ShortcutsView) update(gtx C) {
	v.updateRecorder(gtx)

	if v.resetAll.Clicked(gtx) {
		v.confirming = true
	}
	if v.cancelReset.Clicked(gtx) {
		v.confirming = false
	}
	if v.confirmReset.Clicked(gtx) {
		v.confirming = false
		v.recorder = recorder{}
		v.err = v.keymap.ResetAll()
	}

	for _, cmd := range keymap.Commands() {
		row := v.row(cmd.ID)
		chords := v.keymap.Bindings(cmd.ID)
		if row.add.Clicked(gtx) {
			v.record(cmd.ID, -1)
		}
		if row.reset.Clicked(gtx) {
			v.recorder = recorder{}
			v.err = v.keymap.Reset(cmd.ID)
		}
		if row.replace.Clicked(gtx) && v.recorder.command == cmd.ID && len(v.recorder.conflicts) > 0 {
			v.bind()
		}
		if row.cancel.Clicked(gtx) {
			v.recorder = recorder{}
		}
		for i := range min(len(row.chords), len(chords)) {
			if row.chords[i].remove.Clicked(gtx) {
				v.recorder = recorder{}
				v.err = v.keymap.Bind(cmd.ID, append(chords[:i:i], chords[i+1:]...)...)
				break
			}
			if row.chords[i].edit.Clicked(gtx) {
				v.record(cmd.ID, i)
			}
		}
	}
}

// matches reports whether the title or a shortcut of the command contains the filter.
func (v *ShortcutsView) matches(cmd keymap.Command, filter string) bool {
	texts := []string{i18n.Translate(cmd.Title), i18n.Translate(cmd.Category), cmd.Title}
	for _, chord := range v.keymap.Bindings(cmd.ID) {
		texts = append(texts, chord.String(), chord.Label())
	}
	for _, t := range texts {
		if strings.Contains(strings.ToLower(t), filter) {
			return true
		}
	}
	return false
}

func (v *ShortcutsView) Layout(gtx C, th *theme.Theme) D {
	v.update(gtx)

	children := []layout.FlexChild{
		layout.Rigid(func(gtx C) D { return v.layoutToolbar(gtx, th) }),
		layout.Rigid(func(gtx C) D {
			if v.err == nil {
				return D{}
			}
			return misc.LayoutErrorLabel(gtx, th, v.err)
		}),
	}

	filter := strings.ToLower(strings.TrimSpace(v.filter.Text()))
	category := ""
	for _, cmd := range keymap.Commands() {
		if filter != "" && !v.matches(cmd, filter) {
			continue
		}
		if cmd.Category != category {
			category = cmd.Category
			children = append(children, layout.Rigid(func(gtx C) D {
				return layout.Inset{Top: unit.Dp(18), Bottom: unit.Dp(4), Left: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize*0.9, i18n.Translate(cmd.Category))
					lb.Font.Weight = font.SemiBold
					lb.Color = widgets.MutedColor(th)
					return lb.Layout(gtx)
				})
			}))
		}
		children = append(children, layout.Rigid(func(gtx C) D { return v.layoutRow(gtx, th, cmd) }))
	}
	if category == "" {
		children = append(children, layout.Rigid(func(gtx C) D {
			return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize, i18n.Translate("No results"))
				lb.Color = widgets.MutedColor(th)
				return lb.Layout(gtx)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (v *ShortcutsView) layoutToolbar(gtx C, th *theme.Theme) D {
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			v.filter.SingleLine = true
			v.filter.Alignment = text.Start
			v.filter.Padding = unit.Dp(6)
			return v.filter.Layout(gtx, th, i18n.Translate("Search by name or shortcut"))
		}),
		layout.Rigid(func(gtx C) D {
			if !v.confirming {
				return widgets.ButtonStyle{Text: i18n.Translate("Reset All"), Icon: resetIcon}.Layout(gtx, th, &v.resetAll)
			}
			return layout.Flex{Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return widgets.ButtonStyle{Text: i18n.Translate("Reset All"), Danger: true}.Layout(gtx, th, &v.confirmReset)
				}),
				layout.Rigid(func(gtx C) D {
					return widgets.ButtonStyle{Text: i18n.Translate("Cancel")}.Layout(gtx, th, &v.cancelReset)
				}),
			)
		}),
	)
}

func (v *ShortcutsView) layoutRow(gtx C, th *theme.Theme, cmd keymap.Command) D {
	row := v.row(cmd.ID)
	recording := v.recorder.active && v.recorder.command == cmd.ID

	card := widgets.CardStyle{
		Radius: widgets.Radius,
		Inset:  layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(4)},
	}
	if recording {
		card.Fill = widgets.ActiveColor(th)
	}
	return card.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.Y = 0
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						return material.Label(th.Theme, th.TextSize, i18n.Translate(cmd.Title)).Layout(gtx)
					}),
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Min = image.Point{}
						return v.layoutChords(gtx, th, cmd, row, recording)
					}),
					layout.Rigid(func(gtx C) D {
						return row.add.Layout(gtx, th, widgets.IconButtonStyle{
							Icon: addIcon, Tip: i18n.Translate("Add Shortcut"), TipSide: layout.W, Size: unit.Dp(24),
						})
					}),
					layout.Rigid(func(gtx C) D {
						if !v.keymap.IsCustomized(cmd.ID) {
							return D{Size: image.Pt(gtx.Dp(unit.Dp(24)), 0)}
						}
						return row.reset.Layout(gtx, th, widgets.IconButtonStyle{
							Icon: resetIcon, Tip: i18n.Translate("Reset to Default"), TipSide: layout.W, Size: unit.Dp(24),
						})
					}),
				)
			}),
			layout.Rigid(func(gtx C) D {
				if !recording {
					return D{}
				}
				return v.layoutProblem(gtx, th, row)
			}),
		)
	})
}

// layoutChords shows the shortcuts of a command, or the place for the new one.
func (v *ShortcutsView) layoutChords(gtx C, th *theme.Theme, cmd keymap.Command, row *shortcutRow, recording bool) D {
	chords := v.keymap.Bindings(cmd.ID)
	for len(row.chords) < len(chords) {
		row.chords = append(row.chords, chordState{})
	}

	var children []layout.FlexChild
	for i, chord := range chords {
		if recording && v.recorder.index == i {
			children = append(children, layout.Rigid(func(gtx C) D { return v.layoutRecorder(gtx, th) }))
			continue
		}
		children = append(children, layout.Rigid(func(gtx C) D { return layoutChord(gtx, th, &row.chords[i], chord) }))
	}
	if recording && v.recorder.index < 0 {
		children = append(children, layout.Rigid(func(gtx C) D { return v.layoutRecorder(gtx, th) }))
	}
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx, children...)
}

func layoutChord(gtx C, th *theme.Theme, state *chordState, chord keymap.Chord) D {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			inset := layout.UniformInset(unit.Dp(2))
			return widgets.Row(gtx, th, &state.edit, false, inset, func(gtx C) D { return widgets.KeyCaps(gtx, th, chord.Keys()) })
		}),
		layout.Rigid(func(gtx C) D {
			return state.remove.Layout(gtx, func(gtx C) D {
				size := image.Pt(gtx.Dp(unit.Dp(16)), gtx.Dp(unit.Dp(20)))
				gtx.Constraints = layout.Exact(size)
				fg := color.NRGBA{}
				if state.remove.Hovered() || state.edit.Hovered() {
					fg = widgets.MutedColor(th)
				}
				if state.remove.Hovered() {
					fg = widgets.DangerColor
				}
				if fg.A == 0 {
					return D{Size: size}
				}
				return layout.Center.Layout(gtx, func(gtx C) D { return removeIcon.Layout(gtx, fg, th.TextSize*0.85) })
			})
		}),
	)
}

func (v *ShortcutsView) layoutRecorder(gtx C, th *theme.Theme) D {
	r := &v.recorder
	card := widgets.CardStyle{
		Fill: th.Bg, Border: th.ContrastBg, Radius: unit.Dp(4),
		Inset: layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(8), Right: unit.Dp(8)},
	}
	macro := op.Record(gtx.Ops)
	dims := card.Layout(gtx, func(gtx C) D {
		hint := func(gtx C, text string) D {
			lb := material.Label(th.Theme, th.TextSize*0.9, text)
			lb.Color = widgets.MutedColor(th)
			lb.MaxLines = 1
			return lb.Layout(gtx)
		}
		if r.chord.Name == "" {
			return hint(gtx, i18n.Translate("Press the new shortcut, or Esc to cancel"))
		}
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return widgets.KeyCaps(gtx, th, r.chord.Keys()) }),
			layout.Rigid(func(gtx C) D {
				if r.until.IsZero() {
					return D{}
				}
				return hint(gtx, i18n.Translate("Enter to save, or press a second key"))
			}),
		)
	})
	call := macro.Stop()

	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, r)
	call.Add(gtx.Ops)
	return dims
}

// layoutProblem explains why the recorded shortcut is not used yet.
func (v *ShortcutsView) layoutProblem(gtx C, th *theme.Theme, row *shortcutRow) D {
	r := &v.recorder
	if r.err == nil && len(r.conflicts) == 0 {
		return D{}
	}

	message, fg := "", widgets.DangerColor
	if r.err != nil {
		message = r.err.Error()
	} else {
		var titles []string
		for _, cmd := range r.conflicts {
			titles = append(titles, i18n.Translate(cmd.Title))
		}
		message, fg = i18n.Translate("Already used by: %s", strings.Join(titles, ", ")), th.Fg
	}

	return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.95, message)
				lb.Color = fg
				lb.Alignment = text.End
				return lb.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				if r.err != nil {
					return D{}
				}
				return widgets.ButtonStyle{Text: i18n.Translate("Replace"), Primary: true}.Layout(gtx, th, &row.replace)
			}),
			layout.Rigid(func(gtx C) D {
				return widgets.ButtonStyle{Text: i18n.Translate("Cancel")}.Layout(gtx, th, &row.cancel)
			}),
		)
	})
}
