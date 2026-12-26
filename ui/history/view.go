// Package history shows the older versions of a file, and restores them.
package history

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

	"acribo/i18n"
	"acribo/service"
	"acribo/service/bus"
	"acribo/service/history"
	"acribo/typst/markup"
	"acribo/ui/dialog"
	"acribo/ui/statusbar"
	"acribo/utils"
	"acribo/widgets"
	"acribo/widgets/icons"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

// ViewID identifies the view with the versions of a file.
var ViewID = view.NewViewID("HistoryView")

var historyIcon = icons.NewSvgIcon(icons.History)

const (
	listWidth = unit.Dp(260)
	padding   = unit.Dp(14)
)

// Intent opens the versions of a file in a tab.
func Intent(path string) view.Intent {
	return view.Intent{Target: ViewID, RequireNew: true, Params: map[string]any{"path": path}}
}

// View lists the versions of a file, and shows what is different in the selected one.
type View struct {
	*view.BaseView
	srv *service.ServiceFacade
	// open shows the file in its editor.
	open  func(path string)
	queue utils.UIQueue
	path  string

	versions []history.Version
	revision int // of the store, when the versions were read
	loading  bool
	stale    bool
	err      error
	rows     []widget.Clickable
	list     widget.List

	selected string
	// previous is set to compare with the version before instead of the current text.
	previous bool
	diff     *widgets.DiffView
	// comparison is raised with each one, so that the result of an older one is ignored.
	comparison int

	currentBtn, previousBtn      widget.Clickable
	saveBtn, nameBtn, restoreBtn widget.Clickable
}

// NewView returns the view. The function open shows a file in its editor.
func NewView(srv *service.ServiceFacade, open func(path string)) view.View {
	v := &View{BaseView: &view.BaseView{}, srv: srv, open: open, revision: -1}
	v.queue.Invalidate = srv.RefreshWindow
	v.list.Axis = layout.Vertical
	return v
}

func (v *View) ID() view.ViewID { return ViewID }

func (v *View) Title() string { return i18n.Translate("History: %s", filepath.Base(v.path)) }

// TabIcon returns the icon of the tab.
func (v *View) TabIcon() *icons.SvgIcon { return historyIcon }

func (v *View) OnNavTo(intent view.Intent) error {
	v.BaseView.OnNavTo(intent)
	path, ok := intent.Params["path"].(string)
	if !ok {
		return errors.New("missing parameters")
	}
	v.path, v.stale = path, true
	return nil
}

func (v *View) OnResume() { v.stale = true } // The file may have been edited.

func (v *View) notify(err error) {
	if err != nil {
		v.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: err.Error(), Level: 2})
	}
}

// load reads the versions if they have changed.
func (v *View) load() {
	store := v.srv.History()
	if revision := store.Revision(); revision != v.revision {
		v.revision, v.stale = revision, true
	}
	if !v.stale || v.loading {
		return
	}
	v.stale, v.loading = false, true
	path := v.path
	go func() {
		versions, err := store.List(path)
		v.queue.Post(func() {
			v.loading, v.versions, v.err = false, versions, err
			v.rows = make([]widget.Clickable, len(versions))
			if v.index() < 0 {
				v.selected = ""
				if len(versions) > 0 {
					v.selected = versions[0].ID
				}
			}
			v.compare()
		})
	}()
}

// index returns the index of the selected version, or -1.
func (v *View) index() int {
	for i := range v.versions {
		if v.versions[i].ID == v.selected {
			return i
		}
	}
	return -1
}

func normalize(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

// currentText returns a function which reads the text, as only the one of an open file can be
// read by the UI goroutine.
func (v *View) currentText() func() (string, error) {
	if doc := v.srv.Document(v.path); doc != nil {
		text := doc.Text()
		return func() (string, error) { return text, nil }
	}
	path := v.path
	return func() (string, error) {
		data, err := os.ReadFile(path)
		return string(data), err
	}
}

// compare updates the differences of the selected version.
func (v *View) compare() {
	v.comparison++
	i := v.index()
	if i < 0 {
		v.diff = nil
		return
	}
	id, path, comparison, store := v.selected, v.path, v.comparison, v.srv.History()
	version := func(id string) (string, error) {
		content, err := store.Content(path, id)
		return string(content), err
	}
	older := func() (string, error) { return version(id) }
	newer := v.currentText()
	if v.previous {
		older, newer = func() (string, error) { return "", nil }, older
		if i+1 < len(v.versions) {
			before := v.versions[i+1].ID
			older = func() (string, error) { return version(before) }
		}
	}
	go func() {
		from, err := older()
		to, err2 := newer()
		var diff *widgets.DiffView
		if err = errors.Join(err, err2); err == nil {
			diff = widgets.NewDiffView(normalize(from), normalize(to))
		}
		v.queue.Post(func() {
			if v.comparison == comparison {
				v.diff, v.err = diff, err
			}
		})
	}()
}

// restore replaces the text of the file with the selected version.
func (v *View) restore() {
	id, path, store := v.selected, v.path, v.srv.History()
	go func() {
		content, err := store.Content(path, id)
		v.queue.Post(func() {
			if err == nil {
				err = v.srv.ChangeFile(path, history.Restore, func(src []rune) (markup.Change, bool) {
					return restored(src, string(content)), true
				})
			}
			if err != nil {
				v.notify(err)
				return
			}
			v.stale = true
			v.open(path)
		})
	}()
}

// restored returns the change from the current text to an older one. The text of an editor
// never has the line endings of Windows, they are added when it is saved.
func restored(src []rune, content string) markup.Change {
	hasCR := false
	for _, r := range src {
		if r == '\r' {
			hasCR = true
			break
		}
	}
	if !hasCR {
		content = normalize(content)
	}
	return markup.Difference(src, []rune(content))
}

func (v *View) nameVersion() {
	i := v.index()
	if i < 0 {
		return
	}
	id, path, store := v.selected, v.path, v.srv.History()
	v.srv.RequestSwitch(dialog.TextIntent(i18n.Translate("Name of the Version"), i18n.Translate("For example: First draft. Empty to remove the name"), v.versions[i].Name, func(name string) {
		store.Go(func() {
			err := store.SetName(path, id, strings.TrimSpace(name))
			v.queue.Post(func() { v.notify(err) })
		})
	}))
}

// saveVersion keeps the current text with a name.
func (v *View) saveVersion() {
	path, store := v.path, v.srv.History()
	v.srv.RequestSwitch(dialog.TextIntent(i18n.Translate("Save Version"), i18n.Translate("The name of the version, for example: Sent to my supervisor"), "", func(name string) {
		if name = strings.TrimSpace(name); name == "" {
			return
		}
		text := v.currentText()
		store.Go(func() {
			content, err := text()
			if err == nil {
				err = store.AddNamed(path, []byte(content), name)
			}
			v.queue.Post(func() { v.selected = ""; v.notify(err) })
		})
	}))
}

func (v *View) update(gtx C) {
	v.queue.Run()
	v.load()
	for i := range v.rows {
		if v.rows[i].Clicked(gtx) && i < len(v.versions) && v.versions[i].ID != v.selected {
			v.selected = v.versions[i].ID
			v.compare()
		}
	}
	for btn, previous := range map[*widget.Clickable]bool{&v.currentBtn: false, &v.previousBtn: true} {
		if btn.Clicked(gtx) && v.previous != previous {
			v.previous = previous
			v.compare()
		}
	}
	if v.saveBtn.Clicked(gtx) {
		v.saveVersion()
	}
	if v.nameBtn.Clicked(gtx) {
		v.nameVersion()
	}
	if v.restoreBtn.Clicked(gtx) {
		v.restore()
	}
}

func (v *View) Layout(gtx C, th *theme.Theme) D {
	v.update(gtx)
	size := gtx.Constraints.Max
	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			width := min(gtx.Dp(listWidth), size.X/2)
			gtx.Constraints = layout.Exact(image.Pt(width, size.Y))
			line := max(1, gtx.Dp(unit.Dp(1)))
			paint.FillShape(gtx.Ops, widgets.LineColor(th), clip.Rect{Min: image.Pt(width-line, 0), Max: image.Pt(width, size.Y)}.Op())
			return v.layoutVersions(gtx, th)
		}),
		layout.Flexed(1, func(gtx C) D { return v.layoutChanges(gtx, th) }),
	)
}

func (v *View) layoutVersions(gtx C, th *theme.Theme) D {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return widgets.PanelHeader(gtx, th, th.Bg, layout.Inset{Left: padding, Right: unit.Dp(8)}, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						lb := material.Label(th.Theme, th.TextSize, i18n.Translate("Versions"))
						lb.Font.Weight = font.SemiBold
						lb.MaxLines = 1
						return lb.Layout(gtx)
					}),
					layout.Rigid(func(gtx C) D {
						return widgets.Choice(gtx, th, &v.saveBtn, i18n.Translate("Save Version")+"…", false)
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			if len(v.versions) == 0 {
				text := i18n.Translate("There are no versions yet. They are added while you edit the file.")
				if v.loading {
					text = ""
				}
				return message(gtx, th, text)
			}
			return material.List(th.Theme, &v.list).Layout(gtx, len(v.versions), func(gtx C, i int) D { return v.layoutVersion(gtx, th, i) })
		}),
	)
}

func message(gtx C, th *theme.Theme, text string) D {
	return layout.UniformInset(padding).Layout(gtx, func(gtx C) D {
		lb := material.Label(th.Theme, th.TextSize, text)
		lb.Color = widgets.MutedColor(th)
		return lb.Layout(gtx)
	})
}

// day returns the name of the day of a version.
func day(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	const date = "2006-01-02"
	switch at.Format(date) {
	case now.Format(date):
		return i18n.Translate("Today")
	case now.AddDate(0, 0, -1).Format(date):
		return i18n.Translate("Yesterday")
	}
	return at.Format(date)
}

func reason(v history.Version) string {
	switch v.Reason {
	case history.Opened:
		return i18n.Translate("Opened")
	case history.Closed:
		return i18n.Translate("Closed")
	case history.Shrunk:
		return i18n.Translate("Before text was removed")
	case history.Changed:
		return i18n.Translate("Changed by another program")
	case history.Restore:
		return i18n.Translate("Before a version was restored")
	case history.Replace:
		return i18n.Translate("Before text was replaced in the project")
	}
	return i18n.Translate("Edited")
}

func (v *View) layoutVersion(gtx C, th *theme.Theme, i int) D {
	version := v.versions[i]
	name := day(version.Time, gtx.Now)
	inset := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			if i > 0 && day(v.versions[i-1].Time, gtx.Now) == name {
				return D{}
			}
			return layout.Inset{Left: padding, Top: unit.Dp(10), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.85, name)
				lb.Color = widgets.FaintColor(th)
				return lb.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D {
			return inset.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return widgets.Row(gtx, th, &v.rows[i], version.ID == v.selected, layout.UniformInset(unit.Dp(6)), func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(2))}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							title := version.Time.Local().Format("15:04")
							if version.Name != "" {
								title += "  " + version.Name
							}
							lb := material.Label(th.Theme, th.TextSize, title)
							lb.MaxLines = 1
							if version.Name != "" {
								lb.Font.Weight = font.SemiBold
							}
							return lb.Layout(gtx)
						}),
						layout.Rigid(func(gtx C) D {
							if version.Reason == history.Named {
								return D{}
							}
							lb := material.Label(th.Theme, th.TextSize*0.85, reason(version))
							lb.Color = widgets.MutedColor(th)
							lb.MaxLines = 1
							return lb.Layout(gtx)
						}),
					)
				})
			})
		}),
	)
}

func (v *View) layoutChanges(gtx C, th *theme.Theme) D {
	if v.err != nil {
		return message(gtx, th, i18n.Translate("Error: %s", v.err.Error()))
	}
	if v.index() < 0 {
		return D{Size: gtx.Constraints.Max}
	}
	number := func(text string, added bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.9, text)
			lb.Color = widgets.DangerColor
			if added {
				lb.Color = widgets.SuccessColor
			}
			lb.MaxLines = 1
			return lb.Layout(gtx)
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return widgets.PanelHeader(gtx, th, th.Bg, layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}, func(gtx C) D {
				children := []layout.FlexChild{
					layout.Rigid(func(gtx C) D {
						return widgets.Choice(gtx, th, &v.currentBtn, i18n.Translate("Changes since then"), !v.previous)
					}),
					layout.Rigid(func(gtx C) D {
						return widgets.Choice(gtx, th, &v.previousBtn, i18n.Translate("Changes in this version"), v.previous)
					}),
				}
				if v.diff != nil && !v.diff.IsEmpty() {
					children = append(children, number("+"+strconv.Itoa(v.diff.Added), true), number("-"+strconv.Itoa(v.diff.Removed), false))
				}
				children = append(children,
					layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Max.X, 0)} }),
					layout.Rigid(func(gtx C) D { return widgets.Choice(gtx, th, &v.nameBtn, i18n.Translate("Name")+"…", false) }),
					layout.Rigid(func(gtx C) D { return widgets.Choice(gtx, th, &v.restoreBtn, i18n.Translate("Restore"), true) }),
				)
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx, children...)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			if v.diff == nil {
				return D{Size: gtx.Constraints.Max}
			}
			if v.diff.IsEmpty() {
				text := i18n.Translate("This version is the same as the current text.")
				if v.previous {
					text = i18n.Translate("Nothing was changed in this version.")
				}
				return message(gtx, th, text)
			}
			return layout.Inset{Top: unit.Dp(6), Left: unit.Dp(8)}.Layout(gtx, func(gtx C) D { return v.diff.LayoutScrollable(gtx, th) })
		}),
	)
}
