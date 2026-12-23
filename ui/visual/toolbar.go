package visual

import (
	"image"

	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/typst/markup"
	"looz.ws/typstify/typst/richdoc"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

var (
	boldIcon     = icons.NewSvgIcon(icons.Bold)
	italicIcon   = icons.NewSvgIcon(icons.Italic)
	codeIcon     = icons.NewSvgIcon(icons.Code)
	linkIcon     = icons.NewSvgIcon(icons.Link)
	bulletIcon   = icons.NewSvgIcon(icons.List)
	numberedIcon = icons.NewSvgIcon(icons.ListOrdered)
	formulaIcon  = icons.NewSvgIcon(icons.SquareFunction)
	undoIcon     = icons.NewSvgIcon(icons.Undo)
	redoIcon     = icons.NewSvgIcon(icons.Redo)
	downIcon     = icons.NewSvgIcon(icons.ChevronDown)
)

type toolbar struct {
	kindBtn widget.Clickable
	kinds   widgets.DropMenu

	bold, italic, code, link, bullet, numbered, formula, undo, redo widgets.IconButton
}

const maxHeadingLevel = 4

func (v *View) kindName() string {
	switch b := &v.doc.Blocks[v.doc.PosAt(v.caret).Block]; b.Kind {
	case richdoc.Heading:
		return i18n.Translate("Heading %d", b.Level)
	case richdoc.Bullet:
		return i18n.Translate("Bullet List")
	case richdoc.Numbered:
		return i18n.Translate("Numbered List")
	case richdoc.Math:
		return i18n.Translate("Formula")
	case richdoc.Source:
		return i18n.Translate("Typst Code")
	}
	return i18n.Translate("Text")
}

func (v *View) kindItems() []widgets.MenuItem {
	b := &v.doc.Blocks[v.doc.PosAt(v.caret).Block]
	item := func(title string, kind richdoc.Kind, level int) widgets.MenuItem {
		active := b.Kind == kind && (kind != richdoc.Heading || b.Level == level) || kind == richdoc.Paragraph && b.Kind == richdoc.Empty
		return widgets.MenuItem{Label: title, Checked: active, OnClick: func() {
			if !active {
				v.setKind(kind, level)
			}
			v.focus = true
		}}
	}
	items := []widgets.MenuItem{item(i18n.Translate("Text"), richdoc.Paragraph, 0)}
	for level := 1; level <= maxHeadingLevel; level++ {
		items = append(items, item(i18n.Translate("Heading %d", level), richdoc.Heading, level))
	}
	return append(items, item(i18n.Translate("Bullet List"), richdoc.Bullet, 0), item(i18n.Translate("Numbered List"), richdoc.Numbered, 0))
}

func (v *View) updateToolbar(gtx C) {
	t := &v.toolbar
	for _, action := range []struct {
		btn *widgets.IconButton
		run func()
	}{
		{&t.bold, func() { v.toggleStyle(markup.Bold) }},
		{&t.italic, func() { v.toggleStyle(markup.Italic) }},
		{&t.code, func() { v.toggleStyle(markup.Code) }},
		{&t.link, v.editLink},
		{&t.bullet, func() { v.setKind(richdoc.Bullet, 0) }},
		{&t.numbered, func() { v.setKind(richdoc.Numbered, 0) }},
		{&t.formula, func() { v.host.EditFormula(v.caret) }},
		{&t.undo, v.undo},
		{&t.redo, v.redo},
	} {
		if action.btn.Clicked(gtx) {
			v.focus = true
			action.run()
		}
	}
	if t.kindBtn.Clicked(gtx) {
		t.kinds.Toggle(gtx)
	}
}

func (v *View) layoutToolbar(gtx C, th *theme.Theme) D {
	if !v.editor.CanEdit() {
		gtx = gtx.Disabled()
	}
	v.updateToolbar(gtx)
	t := &v.toolbar
	km := v.host.Keymap
	kind := v.doc.Blocks[v.doc.PosAt(v.caret).Block].Kind

	button := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string, id keymap.ID, active bool) layout.Widget {
		return func(gtx C) D {
			shortcut := ""
			if id != "" {
				shortcut = km.Label(id)
			}
			return btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, Shortcut: shortcut, TipSide: layout.S, Active: active})
		}
	}
	separator := func(gtx C) D {
		size := image.Pt(gtx.Dp(unit.Dp(9)), gtx.Dp(unit.Dp(18)))
		x := float32(size.X) / 2
		fillRect(gtx.Ops, x-0.5, 0, x+0.5, float32(size.Y), 0, widgets.LineColor(th))
		return D{Size: size}
	}

	dims := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(5), Left: unit.Dp(14), Right: unit.Dp(10)}.Layout(gtx, func(gtx C) D {
		return widgets.Flow{Gap: unit.Dp(2)}.Layout(gtx,
			func(gtx C) D { return v.layoutKindButton(gtx, th) },
			separator,
			button(&t.bold, boldIcon, i18n.Translate("Bold"), keymap.Bold, v.hasStyle(markup.Bold)),
			button(&t.italic, italicIcon, i18n.Translate("Italic"), keymap.Italic, v.hasStyle(markup.Italic)),
			button(&t.code, codeIcon, i18n.Translate("Code"), "", v.hasStyle(markup.Code)),
			button(&t.link, linkIcon, i18n.Translate("Link"), "", v.hasStyle(markup.Link)),
			separator,
			button(&t.bullet, bulletIcon, i18n.Translate("Bullet List"), "", kind == richdoc.Bullet),
			button(&t.numbered, numberedIcon, i18n.Translate("Numbered List"), "", kind == richdoc.Numbered),
			separator,
			button(&t.formula, formulaIcon, i18n.Translate("Insert or Edit Formula"), keymap.InsertFormula, false),
			separator,
			button(&t.undo, undoIcon, i18n.Translate("Undo"), "", false),
			button(&t.redo, redoIcon, i18n.Translate("Redo"), "", false),
		)
	})
	line := float32(max(1, gtx.Dp(unit.Dp(1))))
	fillRect(gtx.Ops, 0, float32(dims.Size.Y)-line, float32(gtx.Constraints.Max.X), float32(dims.Size.Y), 0, widgets.LineColor(th))
	return D{Size: image.Pt(gtx.Constraints.Max.X, dims.Size.Y)}
}

func (v *View) layoutKindButton(gtx C, th *theme.Theme) D {
	t := &v.toolbar
	return t.kinds.Layout(gtx, th, func(gtx C) D {
		gtx.Constraints.Min = image.Pt(gtx.Dp(unit.Dp(132)), 0)
		gtx.Constraints.Max.X = gtx.Constraints.Min.X
		inset := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(6)}
		return widgets.Row(gtx, th, &t.kindBtn, t.kinds.IsOpen(), inset, func(gtx C) D {
			semantic.Button.Add(gtx.Ops)
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize, v.kindName())
					lb.MaxLines = 1
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D { return downIcon.Layout(gtx, widgets.MutedColor(th), th.TextSize) }),
			)
		})
	}, v.kindItems())
}
