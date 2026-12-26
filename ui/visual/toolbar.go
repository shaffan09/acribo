package visual

import (
	"image"

	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/typst/markup"
	"acribo/typst/richdoc"
	"acribo/widgets"
	"acribo/widgets/icons"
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

	underlineIcon   = icons.NewSvgIcon(icons.Underline)
	strikeIcon      = icons.NewSvgIcon(icons.Strikethrough)
	highlightIcon   = icons.NewSvgIcon(icons.Highlighter)
	superIcon       = icons.NewSvgIcon(icons.Superscript)
	subIcon         = icons.NewSvgIcon(icons.Subscript)
	tableIcon       = icons.NewSvgIcon(icons.Table)
	imageIcon       = icons.NewSvgIcon(icons.Image)
	alignStartIcon  = icons.NewSvgIcon(icons.AlignStart)
	alignCenterIcon = icons.NewSvgIcon(icons.AlignCenter)
	alignEndIcon    = icons.NewSvgIcon(icons.AlignEnd)
	headerIcon      = icons.NewSvgIcon(icons.PanelTop)
	captionIcon     = icons.NewSvgIcon(icons.Captions)
	languageIcon    = icons.NewSvgIcon(icons.Tag)
	sourceIcon      = icons.NewSvgIcon(icons.FileCode)
	removeIcon      = icons.NewSvgIcon(icons.Trash)
	mergeIcon       = icons.NewSvgIcon(icons.MergeCells)
	splitIcon       = icons.NewSvgIcon(icons.SplitCells)

	headingIcon    = icons.NewSvgIcon(icons.Heading)
	quoteIcon      = icons.NewSvgIcon(icons.Quote)
	citationIcon   = icons.NewSvgIcon(icons.BookOpen)
	noteIcon       = icons.NewSvgIcon(icons.MessageSquareText)
	caseIcon       = icons.NewSvgIcon(icons.CaseSensitive)
	upIcon         = icons.NewSvgIcon(icons.ArrowUp)
	nextIcon       = icons.NewSvgIcon(icons.ArrowDown)
	replaceIcon    = icons.NewSvgIcon(icons.Replace)
	replaceAllIcon = icons.NewSvgIcon(icons.ReplaceAll)
	closeIcon      = icons.NewSvgIcon(icons.X)
)

type toolbar struct {
	kindBtn, insertBtn textButton
	kinds, inserts     widgets.DropMenu
	picker             tablePicker
	element            elementMenus

	underline, strike, highlight, super, sub, table                       widgets.IconButton
	bold, italic, code, link, bullet, numbered, formula, cite, undo, redo widgets.IconButton
}

const maxHeadingLevel = 4

func (v *View) kindName() string {
	b := &v.doc.Blocks[v.doc.PosAt(v.caret).Block]
	if e := b.Element; e != nil && b.Kind != richdoc.Quote {
		switch {
		case b.Kind == richdoc.Caption && e.Kind != markup.QuoteElement:
			return i18n.Translate("Caption")
		case e.Kind == markup.TableElement:
			return i18n.Translate("Table")
		case e.Kind == markup.ImageElement:
			return i18n.Translate("Image")
		case e.Kind == markup.CodeElement:
			return i18n.Translate("Code Block")
		case e.Kind == markup.DividerElement:
			return i18n.Translate("Divider")
		case e.Kind == markup.BibliographyElement:
			return i18n.Translate("References")
		}
	}
	switch b.Kind {
	case richdoc.Quote, richdoc.Caption:
		return i18n.Translate("Quote")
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
	items = append(items, item(i18n.Translate("Bullet List"), richdoc.Bullet, 0), item(i18n.Translate("Numbered List"), richdoc.Numbered, 0))
	return append(items, widgets.MenuItem{Label: i18n.Translate("Quote"), Checked: b.Kind == richdoc.Quote, OnClick: func() { v.applyAndFocus(v.doc.ToggleQuote(v.caret)) }})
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
		{&t.underline, func() { v.toggleStyle(markup.Underline) }},
		{&t.strike, func() { v.toggleStyle(markup.Strike) }},
		{&t.highlight, func() { v.toggleStyle(markup.Highlight) }},
		{&t.super, func() { v.toggleStyle(markup.Super) }},
		{&t.sub, func() { v.toggleStyle(markup.Sub) }},
		{&t.link, v.editLink},
		{&t.bullet, func() { v.setKind(richdoc.Bullet, 0) }},
		{&t.numbered, func() { v.setKind(richdoc.Numbered, 0) }},
		{&t.formula, func() { v.host.EditFormula(v.caret) }},
		{&t.cite, v.insertCitation},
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
	if t.insertBtn.Clicked(gtx) {
		t.inserts.Toggle(gtx)
	}
	if t.table.Clicked(gtx) {
		t.picker.toggle(gtx)
	}
}

func (v *View) layoutToolbar(gtx C, th *theme.Theme) D {
	if !v.editor.CanEdit() {
		gtx = gtx.Disabled()
	}
	v.updateToolbar(gtx)
	t := &v.toolbar
	kind := v.doc.Blocks[v.doc.PosAt(v.caret).Block].Kind

	button := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string, id keymap.ID, active bool) layout.Widget {
		return v.iconButton(th, btn, icon, tip, id, active)
	}
	separator := func(gtx C) D { return layoutSeparator(gtx, th) }

	dims := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(5), Left: unit.Dp(14), Right: unit.Dp(10)}.Layout(gtx, func(gtx C) D {
		return widgets.Flow{Gap: unit.Dp(2)}.Layout(gtx,
			func(gtx C) D {
				return t.kindBtn.layoutMenu(gtx, th, &t.kinds, v.kindName(), unit.Dp(132), v.kindItems())
			},
			separator,
			button(&t.bold, boldIcon, i18n.Translate("Bold"), keymap.Bold, v.hasStyle(markup.Bold)),
			button(&t.italic, italicIcon, i18n.Translate("Italic"), keymap.Italic, v.hasStyle(markup.Italic)),
			button(&t.underline, underlineIcon, i18n.Translate("Underline"), keymap.Underline, v.hasStyle(markup.Underline)),
			button(&t.strike, strikeIcon, i18n.Translate("Strikethrough"), "", v.hasStyle(markup.Strike)),
			button(&t.highlight, highlightIcon, i18n.Translate("Highlight"), "", v.hasStyle(markup.Highlight)),
			button(&t.super, superIcon, i18n.Translate("Superscript"), "", v.hasStyle(markup.Super)),
			button(&t.sub, subIcon, i18n.Translate("Subscript"), "", v.hasStyle(markup.Sub)),
			button(&t.code, codeIcon, i18n.Translate("Code"), "", v.hasStyle(markup.Code)),
			button(&t.link, linkIcon, i18n.Translate("Link"), "", v.hasStyle(markup.Link)),
			separator,
			button(&t.bullet, bulletIcon, i18n.Translate("Bullet List"), "", kind == richdoc.Bullet),
			button(&t.numbered, numberedIcon, i18n.Translate("Numbered List"), "", kind == richdoc.Numbered),
			separator,
			button(&t.formula, formulaIcon, i18n.Translate("Insert or Edit Formula"), keymap.InsertFormula, false),
			button(&t.cite, citationIcon, i18n.Translate("Insert or Edit Citation"), keymap.InsertCitation, false),
			func(gtx C) D {
				return t.picker.layout(gtx, th, button(&t.table, tableIcon, i18n.Translate("Insert Table"), "", false), func(rows, columns int) {
					v.insertBlock(richdoc.TableSource(rows, columns, true))
				})
			},
			func(gtx C) D {
				return t.insertBtn.layoutMenu(gtx, th, &t.inserts, i18n.Translate("Insert"), 0, v.insertItems())
			},
			separator,
			button(&t.undo, undoIcon, i18n.Translate("Undo"), "", false),
			button(&t.redo, redoIcon, i18n.Translate("Redo"), "", false),
		)
	})
	if v.doc.Blocks[v.doc.PosAt(v.caret).Block].Element != nil {
		stack := op.Offset(image.Pt(0, dims.Size.Y)).Push(gtx.Ops)
		dims.Size.Y += v.layoutElementBar(gtx, th).Size.Y
		stack.Pop()
	}
	line := float32(max(1, gtx.Dp(unit.Dp(1))))
	fillRect(gtx.Ops, 0, float32(dims.Size.Y)-line, float32(gtx.Constraints.Max.X), float32(dims.Size.Y), 0, widgets.LineColor(th))
	return D{Size: image.Pt(gtx.Constraints.Max.X, dims.Size.Y)}
}

func (v *View) iconButton(th *theme.Theme, btn *widgets.IconButton, icon *icons.SvgIcon, tip string, id keymap.ID, active bool) layout.Widget {
	return func(gtx C) D {
		shortcut := ""
		if id != "" {
			shortcut = v.host.Keymap.Label(id)
		}
		return btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, Shortcut: shortcut, TipSide: layout.S, Active: active})
	}
}

func layoutSeparator(gtx C, th *theme.Theme) D {
	size := image.Pt(gtx.Dp(unit.Dp(9)), gtx.Dp(unit.Dp(18)))
	x := float32(size.X) / 2
	fillRect(gtx.Ops, x-0.5, 0, x+0.5, float32(size.Y), 0, widgets.LineColor(th))
	return D{Size: size}
}

// layoutElementBar displays the buttons for the element with the caret.
func (v *View) layoutElementBar(gtx C, th *theme.Theme) D {
	m := &v.toolbar.element
	at := v.doc.PosAt(v.caret).Block
	b := &v.doc.Blocks[at]
	e := b.Element
	separator := func(gtx C) D { return layoutSeparator(gtx, th) }
	var children []layout.Widget
	add := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string, active bool, run func()) {
		if btn.Clicked(gtx) {
			run()
			v.focus = true
		}
		children = append(children, v.iconButton(th, btn, icon, tip, "", active))
	}
	addIf := func(enabled bool, btn *widgets.IconButton, icon *icons.SvgIcon, tip string, run func()) {
		if enabled && btn.Clicked(gtx) {
			run()
		}
		button := v.iconButton(th, btn, icon, tip, "", false)
		children = append(children, func(gtx C) D {
			if !enabled {
				gtx = gtx.Disabled()
			}
			return button(gtx)
		})
	}
	menu := func(btn *textButton, menu *widgets.DropMenu, label string, items []widgets.MenuItem) {
		if btn.Clicked(gtx) {
			menu.Toggle(gtx)
		}
		children = append(children, func(gtx C) D { return btn.layoutMenu(gtx, th, menu, label, 0, items) })
	}

	if e.Table != nil && b.Part.RowSpan > 0 {
		row, col := b.Part.Row, b.Part.Col
		menu(&m.rowBtn, &m.rows, i18n.Translate("Row"), v.rowItems(at, row))
		menu(&m.columnBtn, &m.columns, i18n.Translate("Column"), v.columnItems(at, col))
		canMerge, canSplit := v.doc.CanMerge(v.anchor, v.caret), b.Part.RowSpan*b.Part.ColSpan > 1
		addIf(canMerge, &m.merge, mergeIcon, i18n.Translate("Merge Cells"), v.mergeCells)
		addIf(canSplit, &m.split, splitIcon, i18n.Translate("Split Cell"), v.splitCell)
		children = append(children, separator)
		current := horizontal(e.Align(col))
		align := func(name string) func() { return func() { v.apply(v.doc.SetAlign(at, col, name)) } }
		add(&m.start, alignStartIcon, i18n.Translate("Align Column Left"), current == 0, align("left"))
		add(&m.center, alignCenterIcon, i18n.Translate("Center Column"), current == 0.5, align("center"))
		add(&m.end, alignEndIcon, i18n.Translate("Align Column Right"), current == 1, align("right"))
		children = append(children, separator)
		add(&m.header, headerIcon, i18n.Translate("Header Row"), e.HasHeader(), func() { v.apply(v.doc.ToggleHeader(at)) })
	}
	if object := v.objectOf(e); object >= 0 {
		label := v.doc.Blocks[object].Part.Width
		if label == "" {
			label = i18n.Translate("Original Size")
		}
		menu(&m.widthBtn, &m.widths, i18n.Translate("Width: %s", label), v.widthItems(object))
	}
	if e.Kind == markup.CodeElement {
		add(&m.language, languageIcon, i18n.Translate("Language"), false, func() { v.editLanguage(e.First) })
	}
	if e.Bibliography != nil {
		if v.host.LayoutStyles != nil {
			children = append(children, func(gtx C) D { return v.host.LayoutStyles(gtx, th) })
		}
		menu(&m.filesBtn, &m.files, i18n.Translate("Open Bibliography"), v.bibliographyItems(e.Bibliography))
	} else if e.Kind != markup.QuoteElement && e.Kind != markup.DividerElement {
		add(&m.caption, captionIcon, i18n.Translate("Caption"), e.Caption.End > 0, func() { v.apply(v.doc.ToggleCaption(at)) })
	}
	children = append(children, separator)
	add(&m.source, sourceIcon, i18n.Translate("Edit Typst Code"), false, func() { v.apply(v.doc.ShowSource(at)) })
	add(&m.remove, removeIcon, i18n.Translate("Delete"), false, func() { v.apply(v.doc.RemoveElement(at)) })

	return layout.Inset{Bottom: unit.Dp(5), Left: unit.Dp(14), Right: unit.Dp(10)}.Layout(gtx, func(gtx C) D {
		return widgets.Flow{Gap: unit.Dp(2)}.Layout(gtx, children...)
	})
}

// textButton opens a menu.
type textButton struct{ widget.Clickable }

// layoutMenu displays the button with its menu. Its width is the one of the label if it is 0.
func (b *textButton) layoutMenu(gtx C, th *theme.Theme, menu *widgets.DropMenu, label string, width unit.Dp, items []widgets.MenuItem) D {
	return menu.Layout(gtx, th, func(gtx C) D {
		text := func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize, label)
			lb.MaxLines = 1
			return lb.Layout(gtx)
		}
		gtx.Constraints.Min = image.Point{}
		if width == 0 {
			macro := op.Record(gtx.Ops)
			width = unit.Dp(float32(text(gtx).Size.X)/gtx.Metric.PxPerDp) + 36
			macro.Stop()
		}
		gtx.Constraints = layout.Constraints{Min: image.Pt(gtx.Dp(width), 0), Max: image.Pt(gtx.Dp(width), gtx.Constraints.Max.Y)}
		inset := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(6)}
		return widgets.Row(gtx, th, &b.Clickable, menu.IsOpen(), inset, func(gtx C) D {
			semantic.Button.Add(gtx.Ops)
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, text),
				layout.Rigid(func(gtx C) D { return downIcon.Layout(gtx, widgets.MutedColor(th), th.TextSize) }),
			)
		})
	}, items)
}
