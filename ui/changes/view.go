package changes

import (
	"bytes"
	"errors"
	"image"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

	"acribo/i18n"
	"acribo/service"
	"acribo/utils"
	"acribo/widgets"
	"acribo/widgets/icons"
)

// maxComparedFile is the size up to which files are compared.
const maxComparedFile = 2 << 20

// errBinary is the error for a file which has no text, or is too large.
var errBinary = errors.New("binary")

// ViewID identifies the view with the differences of a file to the last commit.
var ViewID = view.NewViewID("ChangesView")

// Intent opens the differences of a file in a tab.
func Intent(change utils.GitFileChange) view.Intent {
	return view.Intent{Target: ViewID, RequireNew: true, Params: map[string]any{"path": change.File, "old": change.OldFile}}
}

// View shows the differences of a file to the last commit.
type View struct {
	*view.BaseView
	srv *service.ServiceFacade
	// open shows the file in its editor.
	open  func(path string)
	queue utils.UIQueue

	project, file, old string
	revision           int
	stale              bool
	diff               *widgets.DiffView
	err                error
	// comparison is raised with each one, so that the result of an older one is ignored.
	comparison int
	openBtn    widget.Clickable
}

// NewView returns the view. The function open shows a file in its editor.
func NewView(srv *service.ServiceFacade, open func(path string)) view.View {
	v := &View{BaseView: &view.BaseView{}, srv: srv, open: open, project: srv.CurrentProjectDir()}
	v.queue.Invalidate = srv.RefreshWindow
	return v
}

func (v *View) ID() view.ViewID { return ViewID }

func (v *View) Title() string { return i18n.Translate("Changes: %s", path.Base(v.file)) }

// TabIcon returns the icon of the tab.
func (v *View) TabIcon() *icons.SvgIcon { return changesIcon }

func (v *View) OnNavTo(intent view.Intent) error {
	v.BaseView.OnNavTo(intent)
	file, ok := intent.Params["path"].(string)
	if !ok {
		return errors.New("missing parameters")
	}
	v.file, v.stale = file, true
	v.old, _ = intent.Params["old"].(string)
	return nil
}

func (v *View) OnResume() { v.stale = true } // The file may have been edited.

func (v *View) path() string { return filepath.Join(v.project, filepath.FromSlash(v.file)) }

// textOf returns the text of a file with the line endings of the editor.
func textOf(content []byte) (string, error) {
	if len(content) > maxComparedFile || bytes.IndexByte(content, 0) >= 0 || !utf8.Valid(content) {
		return "", errBinary
	}
	return strings.ReplaceAll(string(content), "\r\n", "\n"), nil
}

func (v *View) compare() {
	v.comparison++
	comparison, project, file, name := v.comparison, v.project, v.path(), v.file
	if v.old != "" {
		name = v.old
	}
	text, open := "", false
	if doc := v.srv.Document(file); doc != nil {
		text, open = doc.Text(), true
	}
	go func() {
		diff, err := func() (*widgets.DiffView, error) {
			// There is no old content of a new file.
			content, _ := utils.GitCommittedContent(project, name)
			from, err := textOf(content)
			if err != nil {
				return nil, err
			}
			if !open {
				info, err := os.Stat(file)
				if err == nil && info.Size() > maxComparedFile {
					return nil, errBinary
				}
				data, err := os.ReadFile(file)
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					return nil, err
				}
				if text, err = textOf(data); err != nil {
					return nil, err
				}
			}
			return widgets.NewDiffView(from, text), nil
		}()
		v.queue.Post(func() {
			if comparison == v.comparison {
				v.diff, v.err = diff, err
			}
		})
	}()
}

func (v *View) Layout(gtx C, th *theme.Theme) D {
	v.queue.Run()
	if revision := v.srv.Workspace().GitRepo().Revision; v.stale || revision != v.revision {
		v.stale, v.revision = false, revision
		v.compare()
	}
	if v.openBtn.Clicked(gtx) {
		v.open(v.path())
	}
	number := func(text string, added bool) layout.FlexChild {
		fg := widgets.DangerColor
		if added {
			fg = widgets.SuccessColor
		}
		return layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			lb := material.Label(th.Theme, th.TextSize*0.9, text)
			lb.Color = fg
			return lb.Layout(gtx)
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return widgets.PanelHeader(gtx, th, th.Bg, layout.Inset{Left: unit.Dp(14), Right: unit.Dp(8)}, func(gtx C) D {
				name := v.file
				if v.old != "" {
					name = v.old + " → " + v.file
				}
				children := []layout.FlexChild{layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min = image.Point{}
					lb := material.Label(th.Theme, th.TextSize, name)
					lb.MaxLines = 1
					return lb.Layout(gtx)
				})}
				if v.diff != nil && !v.diff.IsEmpty() {
					children = append(children, number("+"+strconv.Itoa(v.diff.Added), true), number("-"+strconv.Itoa(v.diff.Removed), false))
				}
				children = append(children,
					layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Max.X, 0)} }),
					layout.Rigid(func(gtx C) D {
						return widgets.Choice(gtx, th, &v.openBtn, i18n.Translate("Open File"), false)
					}),
				)
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx, children...)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			hint := ""
			switch {
			case errors.Is(v.err, errBinary):
				hint = i18n.Translate("The changes of this file can't be displayed.")
			case v.err != nil:
				hint = i18n.Translate("Error: %s", v.err.Error())
			case v.diff == nil:
				return D{Size: gtx.Constraints.Max}
			case v.diff.IsEmpty():
				hint = i18n.Translate("The text is the same as in the last commit.")
			}
			if hint != "" {
				return layout.UniformInset(unit.Dp(14)).Layout(gtx, text(th, hint, widgets.MutedColor(th)))
			}
			return layout.Inset{Top: unit.Dp(6), Left: unit.Dp(8)}.Layout(gtx, func(gtx C) D { return v.diff.LayoutScrollable(gtx, th) })
		}),
	)
}
