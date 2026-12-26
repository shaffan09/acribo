package search

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

	"acribo/i18n"
	"acribo/service"
	"acribo/service/history"
	"acribo/typst/markup"
	"acribo/utils"
	"acribo/widgets"
	"acribo/widgets/icons"
)

// ReplaceViewID identifies the view to replace text in the whole project.
var ReplaceViewID = view.NewViewID("ReplaceView")

var checkIcon = icons.NewSvgIcon(icons.Check)

const (
	replacePadding = unit.Dp(14)
	replaceDelay   = 250 * time.Millisecond
)

// failure is a file which could not be changed.
type failure struct{ path, message string }

// replaceRow is a file, or a match in it.
type replaceRow struct{ file, match int }

// ReplaceView finds text in all files of the project, and replaces the selected matches.
type ReplaceView struct {
	*view.BaseView
	srv *service.ServiceFacade
	// open shows a place in a file.
	open  func(path string, line, col int)
	queue utils.UIQueue

	find, replacement             widget.Editor
	caseBtn, wordBtn              widget.Clickable
	replaceBtn                    widget.Clickable
	matchCase, wholeWord          bool
	focus                         bool
	project                       string
	query                         Query // of files
	files                         []projectFile
	complete, searching, searched bool
	stale                         bool
	changedAt                     time.Time
	cancel                        context.CancelFunc
	rows                          []replaceRow
	rowClicks, checks             []widget.Clickable
	list                          widget.List

	// pending are the files which are changed next, one in each frame.
	pending                 []projectFile
	replacing               bool
	replaced, replacedFiles int
	failures                []failure
	finished                bool
}

// NewReplaceView returns the view. The function open shows a place in a file.
func NewReplaceView(srv *service.ServiceFacade, open func(path string, line, col int)) view.View {
	v := &ReplaceView{BaseView: &view.BaseView{}, srv: srv, open: open, focus: true}
	v.queue.Invalidate = srv.RefreshWindow
	v.list.Axis = layout.Vertical
	for _, ed := range []*widget.Editor{&v.find, &v.replacement} {
		ed.SingleLine, ed.Submit = true, true
	}
	return v
}

func (v *ReplaceView) ID() view.ViewID { return ReplaceViewID }

func (v *ReplaceView) Title() string { return i18n.Translate("Replace in Project") }

// TabIcon returns the icon of the tab.
func (v *ReplaceView) TabIcon() *icons.SvgIcon { return searchIcon }

func (v *ReplaceView) OnNavTo(intent view.Intent) error {
	v.BaseView.OnNavTo(intent)
	v.focus = true
	return nil
}

func (v *ReplaceView) OnResume() { v.stale, v.changedAt = true, time.Time{} } // The files may have been edited.

func (v *ReplaceView) OnFinish() {
	v.BaseView.OnFinish()
	if v.cancel != nil {
		v.cancel()
	}
}

func (v *ReplaceView) currentQuery() Query {
	return Query{Text: v.find.Text(), Replacement: v.replacement.Text(), MatchCase: v.matchCase, WholeWord: v.wholeWord}
}

// search looks for the text in the background.
func (v *ReplaceView) search() {
	if v.cancel != nil {
		v.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel = cancel
	query, root := v.currentQuery(), v.srv.CurrentProjectDir()
	v.stale, v.searching, v.project = false, true, root
	if query.Text == "" || root == "" {
		v.show(query, nil, true)
		v.searched = false
		return
	}
	texts := v.srv.OpenTexts()
	go func() {
		files, complete := query.searchProject(ctx, root, texts)
		v.queue.Post(func() {
			if ctx.Err() == nil {
				v.show(query, files, complete)
			}
		})
	}()
}

func (v *ReplaceView) show(query Query, files []projectFile, complete bool) {
	// Matches which were deselected stay deselected after another search.
	if query.Text == v.query.Text && query.MatchCase == v.query.MatchCase && query.WholeWord == v.query.WholeWord {
		type place struct {
			path, full string
			line, col  int
		}
		off := map[place]bool{}
		for _, f := range v.files {
			for _, m := range f.matches {
				if !m.selected {
					off[place{f.path, m.full, m.line, m.col}] = true
				}
			}
		}
		for _, f := range files {
			for i, m := range f.matches {
				f.matches[i].selected = !off[place{f.path, m.full, m.line, m.col}]
			}
		}
	}
	v.query, v.files, v.complete, v.searching, v.searched = query, files, complete, false, true
	v.rows = v.rows[:0]
	for i, f := range files {
		v.rows = append(v.rows, replaceRow{i, -1})
		for j := range f.matches {
			v.rows = append(v.rows, replaceRow{i, j})
		}
	}
	v.rowClicks = make([]widget.Clickable, len(v.rows))
	v.checks = make([]widget.Clickable, len(v.rows))
}

// selected returns the number of selected matches.
func (v *ReplaceView) selected() int {
	count := 0
	for i := range v.files {
		count += v.files[i].selected()
	}
	return count
}

// canReplace reports whether the displayed matches belong to the current input.
func (v *ReplaceView) canReplace() bool {
	query := v.currentQuery()
	query.Replacement = v.query.Replacement
	return !v.stale && !v.searching && !v.replacing && query == v.query && v.selected() > 0
}

// replace starts to change the files.
func (v *ReplaceView) replace() {
	if !v.canReplace() {
		return
	}
	v.query.Replacement = v.replacement.Text()
	v.pending, v.replacing, v.finished = nil, true, false
	v.replaced, v.replacedFiles, v.failures = 0, 0, nil
	for _, f := range v.files {
		if f.selected() > 0 {
			v.pending = append(v.pending, f)
		}
	}
	v.srv.RefreshWindow()
}

// replaceNext changes one file, so that the window stays responsive.
func (v *ReplaceView) replaceNext() {
	if !v.replacing {
		return
	}
	if len(v.pending) == 0 || v.srv.CurrentProjectDir() != v.project {
		v.pending, v.replacing, v.finished, v.stale = nil, false, true, true
		v.changedAt = time.Time{}
		v.srv.References().Refresh()
		return
	}
	file := v.pending[0]
	v.pending = v.pending[1:]
	if err := v.replaceFile(file); err != nil {
		v.failures = append(v.failures, failure{file.path, message(err)})
	} else {
		v.replaced += file.selected()
		v.replacedFiles++
	}
	v.srv.RefreshWindow()
}

func (v *ReplaceView) replaceFile(file projectFile) error {
	path := filepath.Join(v.project, filepath.FromSlash(file.path))
	if v.srv.References().IsSynced(path) {
		return errors.New(i18n.Translate("The file is synchronized with TPIX, which replaces all changes."))
	}
	var failed error
	err := v.srv.ChangeFile(path, history.Replace, func(src []rune) (markup.Change, bool) {
		c, err := v.query.replace(src, file)
		failed = err
		return c, err == nil
	})
	if failed != nil {
		return failed
	}
	return err
}

func (v *ReplaceView) update(gtx C) {
	v.queue.Run()
	v.replaceNext()
	if v.focus {
		v.focus = false
		gtx.Execute(key.FocusCmd{Tag: &v.find})
	}
	if v.srv.CurrentProjectDir() != v.project && !v.replacing {
		v.stale, v.finished, v.changedAt = true, false, time.Time{}
	}
	for {
		evt, ok := v.find.Update(gtx)
		if !ok {
			break
		}
		switch evt.(type) {
		case widget.ChangeEvent:
			v.stale, v.finished, v.changedAt = true, false, gtx.Now
		case widget.SubmitEvent:
			gtx.Execute(key.FocusCmd{Tag: &v.replacement})
		}
	}
	for {
		evt, ok := v.replacement.Update(gtx)
		if !ok {
			break
		}
		if _, ok := evt.(widget.ChangeEvent); ok {
			v.finished = false
		}
	}
	if v.caseBtn.Clicked(gtx) {
		v.matchCase = !v.matchCase
		v.stale, v.finished, v.changedAt = true, false, time.Time{}
	}
	if v.wordBtn.Clicked(gtx) {
		v.wholeWord = !v.wholeWord
		v.stale, v.finished, v.changedAt = true, false, time.Time{}
	}
	if v.replaceBtn.Clicked(gtx) {
		v.replace()
	}
	for i, row := range v.rows {
		if v.checks[i].Clicked(gtx) && !v.replacing {
			v.toggle(row)
		}
		if v.rowClicks[i].Clicked(gtx) {
			m := v.files[row.file].matches[max(row.match, 0)]
			v.open(filepath.Join(v.project, filepath.FromSlash(v.files[row.file].path)), m.line, m.col)
		}
	}

	if v.stale && !v.replacing {
		if next := v.changedAt.Add(replaceDelay); !v.changedAt.IsZero() && gtx.Now.Before(next) {
			gtx.Execute(op.InvalidateCmd{At: next})
		} else {
			v.search()
		}
	}
}

// toggle selects or deselects a match, or all matches of a file.
func (v *ReplaceView) toggle(row replaceRow) {
	matches := v.files[row.file].matches
	if row.match >= 0 {
		matches[row.match].selected = !matches[row.match].selected
		return
	}
	on := v.files[row.file].selected() < len(matches)
	for i := range matches {
		matches[i].selected = on
	}
}

func (v *ReplaceView) Layout(gtx C, th *theme.Theme) D {
	v.update(gtx)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			inset := layout.Inset{Top: replacePadding, Left: replacePadding, Right: replacePadding, Bottom: unit.Dp(8)}
			return inset.Layout(gtx, func(gtx C) D { return v.layoutInput(gtx, th) })
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: replacePadding, Right: replacePadding, Bottom: unit.Dp(8)}.Layout(gtx, func(gtx C) D { return v.layoutStatus(gtx, th) })
		}),
		layout.Rigid(func(gtx C) D { return widgets.HLine(gtx, th) }),
		layout.Flexed(1, func(gtx C) D {
			return material.List(th.Theme, &v.list).Layout(gtx, len(v.rows), func(gtx C, i int) D { return v.layoutRow(gtx, th, i) })
		}),
	)
}

func (v *ReplaceView) layoutInput(gtx C, th *theme.Theme) D {
	gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(760)))
	input := func(ed *widget.Editor, hint string) layout.FlexChild {
		return layout.Flexed(1, func(gtx C) D {
			card := widgets.CardStyle{Border: widgets.LineColor(th), Radius: widgets.Radius, Inset: layout.UniformInset(unit.Dp(8))}
			return card.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				style := material.Editor(th.Theme, ed, hint)
				style.HintColor = widgets.FaintColor(th)
				style.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
				return style.Layout(gtx)
			})
		})
	}
	row := func(gtx C, children ...layout.FlexChild) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx, children...)
	}
	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return row(gtx,
				input(&v.find, i18n.Translate("Find")),
				layout.Rigid(func(gtx C) D {
					return widgets.Choice(gtx, th, &v.caseBtn, i18n.Translate("Match Case"), v.matchCase)
				}),
				layout.Rigid(func(gtx C) D {
					return widgets.Choice(gtx, th, &v.wordBtn, i18n.Translate("Whole Word"), v.wholeWord)
				}),
			)
		}),
		layout.Rigid(func(gtx C) D {
			return row(gtx,
				input(&v.replacement, i18n.Translate("Replace with")),
				layout.Rigid(func(gtx C) D {
					if !v.canReplace() {
						gtx = gtx.Disabled()
					}
					return widgets.ButtonStyle{Text: i18n.Translate("Replace Selected"), Primary: gtx.Enabled()}.Layout(gtx, th, &v.replaceBtn)
				}),
			)
		}),
	)
}

// status is the text below the input.
func (v *ReplaceView) status() string {
	switch {
	case v.srv.CurrentProjectDir() == "":
		return i18n.Translate("Open a project first.")
	case v.replacing:
		return i18n.Translate("Replacing…")
	case v.finished:
		return i18n.Translate("Replaced: %s, in files: %s. Every file can be brought back with its version history.", strconv.Itoa(v.replaced), strconv.Itoa(v.replacedFiles))
	case !v.searched:
		return i18n.Translate("The text is replaced in the source code of all files, and also inside of commands.")
	case len(v.files) == 0:
		if v.searching {
			return ""
		}
		return i18n.Translate("Nothing was found.")
	case !v.complete:
		return i18n.Translate("There are too many matches. Only the first ones are shown.")
	}
	return i18n.Translate("Matches: %s, in files: %s, selected: %s", strconv.Itoa(len(v.rows)-len(v.files)), strconv.Itoa(len(v.files)), strconv.Itoa(v.selected()))
}

func (v *ReplaceView) layoutStatus(gtx C, th *theme.Theme) D {
	children := []layout.FlexChild{layout.Rigid(func(gtx C) D {
		lb := material.Label(th.Theme, th.TextSize*0.9, v.status())
		lb.Color = widgets.MutedColor(th)
		return lb.Layout(gtx)
	})}
	if v.finished {
		for _, f := range v.failures {
			children = append(children, layout.Rigid(func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.9, i18n.Translate("%s was not changed: %s", f.path, f.message))
				lb.Color = widgets.DangerColor
				return lb.Layout(gtx)
			}))
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (v *ReplaceView) layoutRow(gtx C, th *theme.Theme, i int) D {
	row := v.rows[i]
	file := &v.files[row.file]
	on := file.selected() > 0
	left := replacePadding
	if row.match >= 0 {
		on = file.matches[row.match].selected
		left += unit.Dp(20)
	}
	inset := layout.Inset{Left: left, Right: replacePadding}
	if row.match < 0 {
		inset.Top = unit.Dp(8)
	}
	return inset.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return layoutCheck(gtx, th, &v.checks[i], on) }),
			layout.Flexed(1, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				rowInset := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}
				return widgets.Row(gtx, th, &v.rowClicks[i], false, rowInset, func(gtx C) D {
					if row.match < 0 {
						lb := material.Label(th.Theme, th.TextSize, file.path)
						lb.Font.Weight = font.SemiBold
						lb.MaxLines = 1
						return lb.Layout(gtx)
					}
					return v.layoutMatch(gtx, th, file.matches[row.match])
				})
			}),
		)
	})
}

// layoutMatch shows the line with the old and the new text.
func (v *ReplaceView) layoutMatch(gtx C, th *theme.Theme, m projectMatch) D {
	part := func(text string) material.LabelStyle {
		lb := material.Label(th.Theme, th.TextSize*0.95, strings.ReplaceAll(text, "\n", " "))
		lb.MaxLines = 1
		return lb
	}
	rigid := func(lb material.LabelStyle) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			return lb.Layout(gtx)
		})
	}
	marked := func(text string, added bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			fill := widgets.DangerColor
			if added {
				fill = widgets.SuccessColor
			}
			macro := op.Record(gtx.Ops)
			dims := part(text).Layout(gtx)
			call := macro.Stop()
			widgets.FillRounded(gtx, dims.Size, unit.Dp(3), misc.WithAlpha(fill, 0x38))
			call.Add(gtx.Ops)
			return dims
		})
	}
	number := part(strconv.Itoa(m.line + 1))
	number.Color = widgets.FaintColor(th)
	children := []layout.FlexChild{
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min = image.Pt(gtx.Dp(unit.Dp(38)), 0)
			return number.Layout(gtx)
		}),
		rigid(part(m.text[:m.start])),
		marked(m.text[m.start:m.start+m.length], false),
	}
	if text := v.replacement.Text(); text != "" && m.selected {
		children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout), marked(text, true))
	}
	children = append(children, rigid(part(m.text[m.start+m.length:])))
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx, children...)
}

func layoutCheck(gtx C, th *theme.Theme, btn *widget.Clickable, on bool) D {
	return btn.Layout(gtx, func(gtx C) D {
		return layout.UniformInset(unit.Dp(5)).Layout(gtx, func(gtx C) D {
			size := image.Pt(gtx.Dp(unit.Dp(16)), gtx.Dp(unit.Dp(16)))
			gtx.Constraints = layout.Exact(size)
			if !on {
				widgets.StrokeRounded(gtx, size, unit.Dp(4), unit.Dp(1), widgets.FaintColor(th))
				return D{Size: size}
			}
			widgets.FillRounded(gtx, size, unit.Dp(4), th.ContrastBg)
			return layout.Center.Layout(gtx, func(gtx C) D { return checkIcon.Layout(gtx, th.ContrastFg, unit.Sp(12)) })
		})
	})
}
