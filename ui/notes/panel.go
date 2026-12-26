// Package notes lists the comments in the documents of the project.
package notes

import (
	"image"
	"image/color"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/service"
	"acribo/service/bus"
	"acribo/typst/markup"
	"acribo/ui/dialog"
	"acribo/ui/statusbar"
	"acribo/widgets"
	"acribo/widgets/icons"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var (
	addIcon     = icons.NewSvgIcon(icons.Plus)
	editIcon    = icons.NewSvgIcon(icons.Pencil)
	resolveIcon = icons.NewSvgIcon(icons.Check)
)

// Host connects the panel with the window.
type Host struct {
	// Open shows a position of a file.
	Open func(file string, offset int)
	// Run executes a command.
	Run func(id keymap.ID)
}

// Panel is the section of the sidebar with the comments and to-dos.
type Panel struct {
	srv  *service.ServiceFacade
	host Host

	refs   *service.References
	notes  []service.NoteUse
	rows   []row
	list   widget.List
	addBtn widgets.IconButton
}

type row struct {
	click         widget.Clickable
	edit, resolve widgets.IconButton
}

func NewPanel(srv *service.ServiceFacade, host Host) *Panel {
	p := &Panel{srv: srv, host: host}
	p.list.Axis = layout.Vertical
	return p
}

func (p *Panel) Title() string { return i18n.Translate("Comments") }

func (p *Panel) OnClose() {}

func (p *Panel) update(gtx C) {
	if refs := p.srv.References().Get(); refs != p.refs {
		p.refs = refs
		if len(p.rows) != len(refs.Notes) {
			p.rows = make([]row, len(refs.Notes))
		}
		p.notes = refs.Notes
	}
	if p.addBtn.Clicked(gtx) {
		p.host.Run(keymap.AddComment)
	}
	for i := range p.rows {
		r, note := &p.rows[i], p.notes[i]
		if r.edit.Clicked(gtx) {
			Edit(p.srv, note)
		}
		if r.resolve.Clicked(gtx) {
			p.resolve(note)
		}
		if r.click.Clicked(gtx) {
			p.host.Open(note.File, note.Start)
		}
	}
}

func notify(srv *service.ServiceFacade, err error) {
	if err != nil {
		srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: err.Error(), Level: 2})
	}
}

func (p *Panel) resolve(note service.NoteUse) {
	notify(p.srv, p.srv.References().ChangeNote(note, func(src []rune, n markup.Note) markup.Change { return n.Remove(src) }))
}

// Edit opens the dialog for the text of a comment.
func Edit(srv *service.ServiceFacade, note service.NoteUse) {
	srv.RequestSwitch(dialog.TextIntent(i18n.Translate("Edit Comment"), i18n.Translate("Your comment"), strings.Join(strings.Fields(note.Text), " "), func(text string) {
		if strings.TrimSpace(text) == "" {
			return // It is only removed with the button for that.
		}
		notify(srv, srv.References().ChangeNote(note, func(src []rune, n markup.Note) markup.Change {
			n.Text = text
			return markup.Change{Start: n.Start, End: n.End, Text: n.Source()}
		}))
	}))
}

func (p *Panel) LayoutHeader(gtx C, th *theme.Theme) D {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
				title := p.Title()
				if len(p.notes) > 0 {
					title += "  " + strconv.Itoa(len(p.notes))
				}
				lb := material.Label(th.Theme, th.TextSize, title)
				lb.Font.Weight, lb.MaxLines = font.SemiBold, 1
				return lb.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D {
			if p.srv.References().ActiveDocument() == "" {
				gtx = gtx.Disabled()
			}
			return p.addBtn.Layout(gtx, th, widgets.IconButtonStyle{Icon: addIcon, Tip: i18n.Translate("Add Comment"), Shortcut: p.srv.Keymap().Label(keymap.AddComment), TipSide: layout.W})
		}),
	)
}

func (p *Panel) Layout(gtx C, th *theme.Theme) D {
	p.update(gtx)
	if len(p.notes) == 0 {
		return layout.UniformInset(unit.Dp(12)).Layout(gtx, label(th, i18n.Translate("Select some words, and add a comment to them. Comments are saved in the document, but are not a part of the PDF. Texts like /* TODO: check this */ are listed here too."), widgets.MutedColor(th), 0, 0.95))
	}
	return material.List(th.Theme, &p.list).Layout(gtx, len(p.notes), func(gtx C, i int) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if i > 0 && p.notes[i-1].File == p.notes[i].File {
					return D{}
				}
				return layout.Inset{Left: unit.Dp(12), Top: unit.Dp(8), Bottom: unit.Dp(4)}.Layout(gtx, label(th, p.fileName(p.notes[i].File), widgets.MutedColor(th), 1, 0.9))
			}),
			layout.Rigid(func(gtx C) D { return p.layoutNote(gtx, th, i) }),
		)
	})
}

func (p *Panel) fileName(file string) string {
	if name, err := filepath.Rel(p.srv.CurrentProjectDir(), file); err == nil && filepath.IsLocal(name) {
		return filepath.ToSlash(name)
	}
	return filepath.Base(file)
}

func label(th *theme.Theme, text string, fg color.NRGBA, lines int, size float32) layout.Widget {
	lb := material.Label(th.Theme, th.TextSize*unit.Sp(size), text)
	lb.Color, lb.MaxLines = fg, lines
	return lb.Layout
}

func (p *Panel) layoutNote(gtx C, th *theme.Theme, i int) D {
	r, note := &p.rows[i], p.notes[i]
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(10), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
		card := widgets.CardStyle{Fill: misc.WithAlpha(th.Bg, 0xff), Border: widgets.LineColor(th), Radius: widgets.Radius}
		return card.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return widgets.Row(gtx, th, &r.click, false, layout.Inset{Left: unit.Dp(9), Right: unit.Dp(4), Top: unit.Dp(3), Bottom: unit.Dp(8)}, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return p.layoutTitle(gtx, th, r, note) }),
					layout.Rigid(func(gtx C) D {
						if note.Context == "" {
							return D{}
						}
						return layout.Inset{Right: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx C) D { return layoutContext(gtx, th, note.Context) })
					}),
					layout.Rigid(func(gtx C) D {
						return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, label(th, strings.Join(strings.Fields(note.Text), " "), th.Fg, 0, 1))
					}),
				)
			})
		})
	})
}

// layoutTitle lays out who has written the comment, and the buttons.
func (p *Panel) layoutTitle(gtx C, th *theme.Theme, r *row, note service.NoteUse) D {
	button := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, TipSide: layout.W, Size: unit.Dp(24)})
		})
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			title, fg := note.Author, widgets.MutedColor(th)
			if note.Keyword != "" {
				title, fg = note.Keyword, th.ContrastBg
			}
			if note.Date != "" {
				title = strings.TrimPrefix(title+" · "+note.Date, " · ")
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return label(th, title, fg, 1, 0.85)(gtx)
		}),
		button(&r.edit, editIcon, i18n.Translate("Edit Comment")),
		button(&r.resolve, resolveIcon, i18n.Translate("Resolve (Removes the Comment)")),
	)
}

// layoutContext displays the text before the comment with a line at its left.
func layoutContext(gtx C, th *theme.Theme, text string) D {
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(8)}.Layout(gtx, label(th, text, widgets.FaintColor(th), 2, 0.88))
	call := macro.Stop()
	paint.FillShape(gtx.Ops, widgets.LineColor(th), clip.Rect{Max: image.Pt(gtx.Dp(unit.Dp(2)), dims.Size.Y)}.Op())
	call.Add(gtx.Ops)
	return dims
}
