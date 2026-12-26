// Package changes shows what was changed since the last commit, and commits it with Git.
package changes

import (
	"image"
	"image/color"
	"path"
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

	"acribo/i18n"
	"acribo/service"
	"acribo/service/bus"
	"acribo/ui/statusbar"
	"acribo/utils"
	"acribo/widgets"
	"acribo/widgets/icons"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

// refreshInterval is the time after which the files are checked again while the panel is
// visible. Only the open files are watched.
const refreshInterval = 5 * time.Second

var changesIcon = icons.NewSvgIcon(icons.GitBranch)

// Host connects the panel with the window.
type Host struct {
	// Show shows the differences of a file.
	Show func(change utils.GitFileChange)
}

// Panel is the section of the sidebar with the changed files.
type Panel struct {
	srv   *service.ServiceFacade
	host  Host
	queue utils.UIQueue

	project string
	files   []utils.GitFileChange
	// off are the files which are not committed.
	off      map[string]bool
	revision int

	message   widget.Editor
	focus     bool
	commitBtn widget.Clickable
	createBtn widget.Clickable
	allBtn    widget.Clickable
	rows      []widget.Clickable
	checks    []widget.Clickable
	list      widget.List

	// running is set while Git changes the repository.
	running     bool
	err         error
	refreshing  bool
	refreshedAt time.Time
}

func NewPanel(srv *service.ServiceFacade, host Host) *Panel {
	p := &Panel{srv: srv, host: host, off: map[string]bool{}, revision: -1}
	p.queue.Invalidate = func() { srv.RefreshWindow() }
	p.list.Axis = layout.Vertical
	return p
}

func (p *Panel) Title() string { return i18n.Translate("Changes") }

func (p *Panel) OnClose() {}

// Focus moves the keyboard focus to the message.
func (p *Panel) Focus() { p.focus = true }

func (p *Panel) canCommit(c utils.GitFileChange) bool { return c.Status != utils.StatusConflict }

// selected returns the files which are committed.
func (p *Panel) selected() []utils.GitFileChange {
	var list []utils.GitFileChange
	for _, c := range p.files {
		if p.canCommit(c) && !p.off[c.File] {
			list = append(list, c)
		}
	}
	return list
}

// ready reports whether something can be committed.
func (p *Panel) ready() bool {
	return !p.running && strings.TrimSpace(p.message.Text()) != "" && len(p.selected()) > 0
}

// run executes a change of the repository in the background.
func (p *Panel) run(change func() error, done func()) {
	p.running, p.err = true, nil
	project := p.project
	go func() {
		err := change()
		p.srv.Workspace().RefreshGitRepo()
		p.queue.Post(func() {
			p.running = false
			if p.project != project {
				return
			}
			if p.err = err; err == nil {
				done()
			}
		})
	}()
}

func (p *Panel) commit() {
	if !p.ready() {
		return
	}
	message, files, dir := strings.TrimSpace(p.message.Text()), p.selected(), p.project
	save := p.srv.SaveDocuments()
	p.run(func() error {
		if err := save(); err != nil {
			return err
		}
		return utils.GitCommit(dir, message, files)
	}, func() {
		p.message.SetText("")
		p.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: i18n.Translate("Committed files: %s", strconv.Itoa(len(files)))})
	})
}

func (p *Panel) update(gtx C) {
	p.queue.Run()
	repository := p.srv.Workspace().GitRepo()
	if project := p.srv.CurrentProjectDir(); project != p.project {
		p.project, p.err, p.revision, p.refreshedAt = project, nil, -1, time.Time{}
		p.off = map[string]bool{}
		p.message.SetText("")
	}
	if repository.Revision != p.revision {
		p.revision, p.files = repository.Revision, repository.Changes
		p.rows, p.checks = make([]widget.Clickable, len(p.files)), make([]widget.Clickable, len(p.files))
	}
	if next := p.refreshedAt.Add(refreshInterval); p.project != "" && repository.Branch != "" {
		if gtx.Now.Before(next) {
			gtx.Execute(op.InvalidateCmd{At: next})
		} else if !p.refreshing && !p.running {
			p.refreshing = true
			go func() {
				p.srv.Workspace().RefreshGitRepo()
				p.queue.Post(func() { p.refreshing = false })
			}()
			p.refreshedAt = gtx.Now
		}
	}

	if p.focus {
		p.focus = false
		gtx.Execute(key.FocusCmd{Tag: &p.message})
	}
	for {
		evt, ok := gtx.Event(key.Filter{Focus: &p.message, Name: key.NameReturn, Required: key.ModShortcut})
		if !ok {
			break
		}
		if evt, ok := evt.(key.Event); ok && evt.State == key.Press {
			p.commit()
		}
	}
	if p.commitBtn.Clicked(gtx) {
		p.commit()
	}
	if p.createBtn.Clicked(gtx) && !p.running {
		p.run(p.srv.Workspace().CreateGitRepo, func() {})
	}
	if p.allBtn.Clicked(gtx) {
		p.toggleAll()
	}
	for i := range p.files {
		if p.checks[i].Clicked(gtx) && p.canCommit(p.files[i]) {
			p.off[p.files[i].File] = !p.off[p.files[i].File]
		}
		if p.rows[i].Clicked(gtx) {
			p.host.Show(p.files[i])
		}
	}
}

// allSelected reports whether every file which can be committed is selected.
func (p *Panel) allSelected() bool {
	for _, c := range p.files {
		if p.canCommit(c) && p.off[c.File] {
			return false
		}
	}
	return true
}

func (p *Panel) toggleAll() {
	all := p.allSelected()
	for _, c := range p.files {
		p.off[c.File] = all
	}
}

func (p *Panel) LayoutHeader(gtx C, th *theme.Theme) D {
	return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
		title := p.Title()
		if branch := p.srv.Workspace().GitRepo().Branch; branch != "" {
			title += "  " + branch
		}
		lb := material.Label(th.Theme, th.TextSize, title)
		lb.Font.Weight = font.SemiBold
		lb.MaxLines = 1
		return lb.Layout(gtx)
	})
}

func text(th *theme.Theme, text string, fg color.NRGBA) layout.Widget {
	lb := material.Label(th.Theme, th.TextSize*0.92, text)
	lb.Color = fg
	return lb.Layout
}

func (p *Panel) Layout(gtx C, th *theme.Theme) D {
	p.update(gtx)
	if p.srv.Workspace().GitRepo().Branch == "" {
		return p.layoutStart(gtx, th)
	}
	side := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Bottom: unit.Dp(8)}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			inset := side
			inset.Top = unit.Dp(4)
			return inset.Layout(gtx, func(gtx C) D { return p.layoutMessage(gtx, th) })
		}),
		layout.Rigid(func(gtx C) D {
			return side.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						if !p.ready() {
							gtx = gtx.Disabled()
						}
						return widgets.ButtonStyle{Text: i18n.Translate("Commit"), Primary: gtx.Enabled()}.Layout(gtx, th, &p.commitBtn)
					}),
					layout.Flexed(1, text(th, p.status(), widgets.MutedColor(th))),
				)
			})
		}),
		layout.Rigid(func(gtx C) D {
			if p.err == nil {
				return D{}
			}
			return side.Layout(gtx, func(gtx C) D {
				// A script of the repository can print a lot. The files have to stay visible.
				gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(280)))
				lb := material.Label(th.Theme, th.TextSize*0.92, p.err.Error())
				lb.Color, lb.MaxLines = widgets.DangerColor, 16
				return lb.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D {
			if len(p.files) < 2 {
				return D{}
			}
			return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return widgets.Check(gtx, th, &p.allBtn, p.allSelected()) }),
					layout.Rigid(text(th, i18n.Translate("All"), widgets.MutedColor(th))),
				)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			return material.List(th.Theme, &p.list).Layout(gtx, len(p.files), func(gtx C, i int) D { return p.layoutFile(gtx, th, i) })
		}),
	)
}

func (p *Panel) status() string {
	switch {
	case p.running:
		return i18n.Translate("Please wait…")
	case len(p.files) == 0:
		return i18n.Translate("Nothing was changed since the last commit.")
	}
	return i18n.Translate("%s of %s files", strconv.Itoa(len(p.selected())), strconv.Itoa(len(p.files)))
}

func (p *Panel) layoutMessage(gtx C, th *theme.Theme) D {
	card := widgets.CardStyle{Fill: misc.WithAlpha(th.Bg, 0xff), Border: widgets.LineColor(th), Radius: widgets.Radius, Inset: layout.UniformInset(unit.Dp(8))}
	return card.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(44)))
		gtx.Constraints.Max.Y = gtx.Dp(unit.Dp(120))
		ed := material.Editor(th.Theme, &p.message, i18n.Translate("What did you change?"))
		ed.HintColor = widgets.FaintColor(th)
		ed.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
		return ed.Layout(gtx)
	})
}

// statusName returns the text and the color for the state of a file.
func statusName(th *theme.Theme, status utils.Status) (string, color.NRGBA) {
	switch status {
	case utils.StatusUntracked, utils.StatusAdded:
		return i18n.Translate("New"), widgets.SuccessColor
	case utils.StatusDeleted:
		return i18n.Translate("Deleted"), widgets.DangerColor
	case utils.StatusRenamed:
		return i18n.Translate("Renamed"), widgets.MutedColor(th)
	case utils.StatusConflict:
		return i18n.Translate("Conflict"), widgets.DangerColor
	}
	return i18n.Translate("Changed"), widgets.MutedColor(th)
}

func (p *Panel) layoutFile(gtx C, th *theme.Theme, i int) D {
	c := p.files[i]
	return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if !p.canCommit(c) {
					gtx = gtx.Disabled()
				}
				return widgets.Check(gtx, th, &p.checks[i], p.canCommit(c) && !p.off[c.File])
			}),
			layout.Flexed(1, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return widgets.Row(gtx, th, &p.rows[i], false, layout.UniformInset(unit.Dp(5)), func(gtx C) D {
					return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							gtx.Constraints.Min.X = 0
							lb := material.Label(th.Theme, th.TextSize, path.Base(c.File))
							lb.MaxLines = 1
							return lb.Layout(gtx)
						}),
						layout.Flexed(1, func(gtx C) D {
							dir := path.Dir(c.File)
							if dir == "." {
								dir = ""
							}
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							lb := material.Label(th.Theme, th.TextSize*0.85, dir)
							lb.Color, lb.MaxLines = widgets.FaintColor(th), 1
							return lb.Layout(gtx)
						}),
						layout.Rigid(func(gtx C) D {
							gtx.Constraints.Min.X = 0
							name, fg := statusName(th, c.Status)
							lb := material.Label(th.Theme, th.TextSize*0.85, name)
							lb.Color, lb.MaxLines = fg, 1
							return lb.Layout(gtx)
						}),
					)
				})
			}),
		)
	})
}

// layoutStart explains what is missing.
func (p *Panel) layoutStart(gtx C, th *theme.Theme) D {
	hint, canCreate := i18n.Translate("Git keeps the steps of your work, and lets you share them with others. Create a repository for this project to commit its files."), true
	switch {
	case p.project == "":
		hint, canCreate = i18n.Translate("Open a project to see its changes."), false
	case !hasGit():
		hint, canCreate = i18n.Translate("Git is not installed. Get it from git-scm.com, and start Acribo again."), false
	}
	return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(12))}.Layout(gtx,
			layout.Rigid(text(th, hint, widgets.MutedColor(th))),
			layout.Rigid(func(gtx C) D {
				if !canCreate {
					return D{}
				}
				if p.running {
					gtx = gtx.Disabled()
				}
				gtx.Constraints.Min = image.Point{}
				return widgets.ButtonStyle{Text: i18n.Translate("Create Repository"), Icon: changesIcon}.Layout(gtx, th, &p.createBtn)
			}),
			layout.Rigid(func(gtx C) D {
				if p.err == nil {
					return D{}
				}
				return text(th, p.err.Error(), widgets.DangerColor)(gtx)
			}),
		)
	})
}

var gitFound *bool

// hasGit remembers the result, as it is asked for in every frame.
func hasGit() bool {
	if gitFound == nil {
		found := utils.HasGit()
		gitFound = &found
	}
	return *gitFound
}
