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

	"acribo/i18n"
	"acribo/typst/bibtex"
	"acribo/utils"
	"acribo/widgets"
)

// Form edits an entry of a BibTeX file. The values are displayed as they are in the file.
type Form struct {
	// Apply changes the file. The changed file is passed to the next call of Layout.
	Apply func(edit bibtex.Edit) bool
	// Rename changes the key of an entry which is used elsewhere. If it is nil, the key is
	// changed while typing.
	Rename func(key string) error
	// IsUsed reports whether another entry has a key.
	IsUsed func(key string) bool
	// Uses is the number of citations.
	Uses     int
	ReadOnly bool

	entry  int
	inputs map[string]*input
	// extra are the fields which don't belong to the type.
	extra []string

	key       input
	renameBtn widget.Clickable
	renameErr error

	typeMenu widgets.DropMenu
	typeBtn  widget.Clickable

	newField widget.Editor
	addBtn   widget.Clickable
	list     widget.List
	focus    string
}

// input is the text field for a value.
type input struct {
	editor widget.Editor
	// synced is the value in the file, and text the content of the field which was handled.
	synced, text string
	message      string
}

func (in *input) sync(value string) {
	if value != in.synced {
		in.set(value)
	}
}

func (in *input) set(value string) {
	in.synced, in.message = value, ""
	if strings.TrimSpace(in.editor.Text()) != value {
		in.editor.SetText(value)
	}
	in.text = in.editor.Text()
}

// changed reports whether the user has changed the text.
func (in *input) changed(gtx C) bool {
	for {
		if _, ok := in.editor.Update(gtx); !ok {
			break
		}
	}
	return in.editor.Text() != in.text
}

// Reset shows the entry again, without texts which were not applied.
func (f *Form) Reset() {
	f.inputs, f.extra, f.renameErr = nil, nil, nil
	f.key = input{}
	f.newField.SetText("")
	f.list.Position = layout.Position{}
}

// FocusFirst moves the keyboard focus to the first empty field which is required.
func (f *Form) FocusFirst() { f.focus = "?" }

// Focused reports whether a field has the keyboard focus.
func (f *Form) Focused(gtx C) bool {
	if gtx.Focused(&f.key.editor) || gtx.Focused(&f.newField) {
		return true
	}
	for _, in := range f.inputs {
		if gtx.Focused(&in.editor) {
			return true
		}
	}
	return false
}

// fields returns the names of the displayed fields.
func (f *Form) fields(e *bibtex.Entry) (required, optional, other []string) {
	kind := bibtex.TypeOf(e.Type)
	known := map[string]bool{}
	names := func(list []string) (result []string) {
		for _, alternatives := range list {
			for _, name := range strings.Split(alternatives, "|") {
				known[name] = known[name] || e.FieldName(alternatives) == name
			}
			result = append(result, e.FieldName(alternatives))
		}
		return result
	}
	required, optional = names(kind.Required), names(kind.Optional)
	for _, field := range e.Fields {
		if !known[field.Name] && !slices.Contains(f.extra, field.Name) {
			f.extra = append(f.extra, field.Name)
		}
	}
	for _, name := range f.extra {
		if !known[name] {
			other = append(other, name)
		}
	}
	return required, optional, other
}

func (f *Form) input(name string) *input {
	in := f.inputs[name]
	if in == nil {
		if f.inputs == nil {
			f.inputs = map[string]*input{}
		}
		in = new(input)
		// The enter key does not start a new line, as it has no meaning.
		in.editor.Submit = true
		in.editor.SingleLine = fieldWidth(name) < 6 || name == "url"
		f.inputs[name] = in
	}
	return in
}

func (f *Form) update(gtx C, file *bibtex.File, entry int) {
	if entry != f.entry {
		f.entry = entry
		f.Reset()
	}
	e := &file.Entries[entry]
	required, optional, other := f.fields(e)
	names := slices.Concat(required, optional, other)
	for _, name := range names {
		in := f.input(name)
		in.editor.ReadOnly = f.ReadOnly
		in.sync(strings.TrimSpace(e.Get(name)))
	}
	f.key.editor.ReadOnly = f.ReadOnly
	f.key.editor.SingleLine, f.key.editor.Submit = true, true
	f.key.sync(e.Key)

	if f.focus == "?" {
		f.focus = names[0]
		for _, name := range required {
			if e.Get(name) == "" {
				f.focus = name
				break
			}
		}
	}
	if in := f.inputs[f.focus]; in != nil {
		gtx.Execute(key.FocusCmd{Tag: &in.editor})
		f.focus = ""
	}

	// The offsets are not valid anymore after a change, so others wait for the next frame.
	applied := false
	apply := func(edit bibtex.Edit, ok bool) bool {
		if !ok || !edit.Changes() {
			return ok
		}
		applied = true
		gtx.Execute(op.InvalidateCmd{})
		return f.Apply(edit.Shorten(file.Src))
	}
	for _, name := range names {
		in := f.inputs[name]
		if !in.changed(gtx) || applied {
			continue
		}
		in.text = in.editor.Text()
		value := strings.TrimSpace(in.text)
		switch {
		case !bibtex.IsBalanced(value):
			in.message = i18n.Translate("Not saved, as the curly brackets are not balanced.")
		case value != "" && !bibtex.IsValidValue(name, value) && name == "year":
			in.message = i18n.Translate("Not saved, as Typst needs a number with up to four digits.")
		case value != "" && !bibtex.IsValidValue(name, value):
			in.message = i18n.Translate("Not saved, as a dollar sign is missing. Write \\$ for the sign itself.")
		default:
			in.message = ""
			if apply(file.SetField(entry, name, value)) {
				in.synced = value
			}
		}
	}

	if !applied {
		f.updateKey(gtx, file, entry, apply)
	}
	f.updateNewField(gtx)
}

func (f *Form) updateKey(gtx C, file *bibtex.File, entry int, apply func(bibtex.Edit, bool) bool) {
	submit := f.renameBtn.Clicked(gtx)
	for {
		evt, ok := f.key.editor.Update(gtx)
		if !ok {
			break
		}
		if _, ok := evt.(widget.SubmitEvent); ok {
			submit = true
		}
	}
	name := strings.TrimSpace(f.key.editor.Text())
	if text := f.key.editor.Text(); text != f.key.text {
		f.key.text, f.key.message, f.renameErr = text, "", nil
		switch {
		case name == "" || name == f.key.synced:
		case !bibtex.IsValidKey(name):
			f.key.message = i18n.Translate("The key must not contain spaces or special characters.")
		case f.IsUsed(name):
			f.key.message = i18n.Translate("Another reference has this key.")
		}
		if f.Rename == nil && f.canRename() && apply(file.SetKey(entry, name)) {
			f.key.synced = name
		}
	}
	if submit && f.canRename() && f.Rename != nil {
		if f.renameErr = f.Rename(name); f.renameErr == nil {
			f.key.synced = name
		}
	}
}

// canRename reports whether the text is a new key which can be used.
func (f *Form) canRename() bool {
	name := strings.TrimSpace(f.key.editor.Text())
	return name != "" && name != f.key.synced && f.key.message == "" && !f.ReadOnly
}

func (f *Form) updateNewField(gtx C) {
	f.newField.SingleLine, f.newField.Submit = true, true
	add := f.addBtn.Clicked(gtx)
	for {
		evt, ok := f.newField.Update(gtx)
		if !ok {
			break
		}
		if _, ok := evt.(widget.SubmitEvent); ok {
			add = true
		}
	}
	name := strings.ToLower(strings.TrimSpace(f.newField.Text()))
	if add && bibtex.IsValidKey(name) {
		if f.inputs[name] == nil {
			f.extra = append(f.extra, name)
		}
		f.focus = name
		f.newField.SetText("")
		gtx.Execute(op.InvalidateCmd{})
	}
}

// Layout lays out the form below header, which is scrolled with it and can be nil.
func (f *Form) Layout(gtx C, th *theme.Theme, file *bibtex.File, entry int, header layout.Widget) D {
	f.update(gtx, file, entry)
	e := &file.Entries[entry]
	required, optional, other := f.fields(e)

	var rows []layout.Widget
	if header != nil {
		rows = append(rows, header)
	}
	rows = append(rows, func(gtx C) D { return f.layoutHead(gtx, th, file, entry) })
	narrow := gtx.Constraints.Max.X < gtx.Dp(unit.Dp(360))
	addRows := func(names []string) {
		for len(names) > 0 {
			count, width := 0, 0
			for _, name := range names {
				w := fieldWidth(name)
				if narrow && w == 2 {
					w = 3
				}
				if width+w > 6 {
					break
				}
				width += w
				count++
			}
			row := names[:count]
			names = names[count:]
			rows = append(rows, func(gtx C) D {
				children := make([]layout.FlexChild, count, count+1)
				for i, name := range row {
					// The fields fill the row.
					children[i] = layout.Flexed(1, func(gtx C) D { return f.layoutField(gtx, th, e, name, slices.Contains(required, name)) })
				}
				if count == 1 && width < 6 {
					children = append(children, layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Max.X, 0)} }))
				}
				return layout.Flex{Gap: gtx.Dp(unit.Dp(10))}.Layout(gtx, children...)
			})
		}
	}
	addRows(slices.Concat(required, optional))
	if len(other) > 0 {
		rows = append(rows, func(gtx C) D {
			return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, mutedLabel(th, i18n.Translate("Other Fields")).Layout)
		})
		addRows(other)
	}
	if !f.ReadOnly {
		rows = append(rows, func(gtx C) D { return f.layoutNewField(gtx, th) })
	}

	f.list.Axis = layout.Vertical
	list := material.List(th.Theme, &f.list)
	list.AnchorStrategy = material.Overlay
	list.ScrollbarStyle = utils.MakeScrollbar(th.Theme, list.Scrollbar, misc.WithAlpha(th.Fg, 0x30))
	return list.Layout(gtx, len(rows), func(gtx C, i int) D {
		return layout.Inset{Bottom: unit.Dp(10), Right: unit.Dp(12)}.Layout(gtx, rows[i])
	})
}

// labelled lays out a text field below its title, and a message below of it.
func labelled(gtx C, th *theme.Theme, title, note, message string, w layout.Widget) D {
	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(3))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					lb := mutedLabel(th, title)
					lb.MaxLines = 1
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					if note == "" {
						return D{}
					}
					lb := mutedLabel(th, note)
					lb.Color = warningColor
					lb.MaxLines = 1
					return lb.Layout(gtx)
				}),
			)
		}),
		layout.Rigid(w),
		layout.Rigid(func(gtx C) D {
			if message == "" {
				return D{}
			}
			lb := mutedLabel(th, message)
			lb.Color = widgets.DangerColor
			return lb.Layout(gtx)
		}),
	)
}

func (f *Form) layoutField(gtx C, th *theme.Theme, e *bibtex.Entry, name string, required bool) D {
	in := f.inputs[name]
	if in == nil {
		// It is new in this frame.
		in = f.input(name)
		in.set(strings.TrimSpace(e.Get(name)))
	}
	note, message := "", in.message
	if required && in.editor.Len() == 0 && e.Get("crossref", "xdata") == "" {
		note = i18n.Translate("Missing")
	}
	if i := slices.IndexFunc(e.Fields, func(field bibtex.Field) bool { return field.Name == name }); message == "" && i >= 0 && e.Fields[i].Invalid {
		message = i18n.Translate("Typst can't read this value, and doesn't show any reference of this file.")
	}
	return labelled(gtx, th, FieldTitle(name), note, message, func(gtx C) D {
		if name == "abstract" {
			gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(140)))
		}
		return layoutInput(gtx, th, &in.editor, fieldHint(name), message != "")
	})
}

func (f *Form) layoutHead(gtx C, th *theme.Theme, file *bibtex.File, entry int) D {
	e := &file.Entries[entry]
	if f.typeBtn.Clicked(gtx) {
		f.typeMenu.Toggle(gtx)
	}
	message := f.key.message
	if f.renameErr != nil {
		message = f.renameErr.Error()
	}

	kind := func(gtx C) D {
		return labelled(gtx, th, i18n.Translate("Type"), "", "", func(gtx C) D {
			button := func(gtx C) D {
				if f.ReadOnly {
					gtx = gtx.Disabled()
				}
				// The height is the same as that of a text field.
				inset := layout.Inset{Top: unit.Dp(1), Bottom: unit.Dp(1)}
				return widgets.CardStyle{Border: widgets.LineColor(th), Radius: widgets.Radius, Inset: inset}.Layout(gtx, func(gtx C) D {
					width := gtx.Constraints.Max.X
					dims := layoutMenuButton(gtx, th, &f.typeBtn, TypeTitle(strings.ToLower(e.Type)))
					dims.Size.X = max(dims.Size.X, width)
					return dims
				})
			}
			f.typeMenu.Width = unit.Dp(240)
			return f.typeMenu.Layout(gtx, th, button, f.typeItems(file, entry))
		})
	}
	name := func(gtx C) D {
		return labelled(gtx, th, i18n.Translate("Key"), "", message, func(gtx C) D {
			children := []layout.FlexChild{layout.Flexed(1, func(gtx C) D { return layoutInput(gtx, th, &f.key.editor, "", message != "") })}
			if f.Rename != nil && f.canRename() {
				children = append(children, layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min = image.Point{}
					return widgets.ButtonStyle{Text: i18n.Translate("Rename"), Primary: true}.Layout(gtx, th, &f.renameBtn)
				}))
			}
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx, children...)
		})
	}
	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(3))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(unit.Dp(10))}.Layout(gtx, layout.Flexed(1, kind), layout.Flexed(1, name))
		}),
		layout.Rigid(func(gtx C) D {
			if f.Rename == nil || !f.canRename() || f.Uses == 0 {
				return D{}
			}
			return mutedLabel(th, i18n.Translate("Renaming also changes the citations in the project: %d", f.Uses)).Layout(gtx)
		}),
	)
}

func (f *Form) typeItems(file *bibtex.File, entry int) []widgets.MenuItem {
	current := strings.ToLower(file.Entries[entry].Type)
	var items []widgets.MenuItem
	known := false
	for _, kind := range bibtex.Types {
		known = known || kind.Name == current
		items = append(items, widgets.MenuItem{Label: TypeTitle(kind.Name), Detail: "@" + kind.Name, Checked: kind.Name == current, OnClick: func() {
			if edit, ok := file.SetType(entry, kind.Name); ok && kind.Name != current {
				f.Apply(edit)
			}
		}})
	}
	if !known {
		items = append(items, widgets.MenuItem{Label: TypeTitle(current), Checked: true, OnClick: func() {}})
	}
	return items
}

func (f *Form) layoutNewField(gtx C, th *theme.Theme) D {
	return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(240)))
				gtx.Constraints.Min.X = 0
				return layoutInput(gtx, th, &f.newField, i18n.Translate("Name of another field"), false)
			}),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				if !bibtex.IsValidKey(strings.TrimSpace(f.newField.Text())) {
					gtx = gtx.Disabled()
				}
				return widgets.ButtonStyle{Text: i18n.Translate("Add Field"), Icon: addIcon}.Layout(gtx, th, &f.addBtn)
			}),
		)
	})
}

// heading returns a bold label.
func heading(th *theme.Theme, text string) material.LabelStyle {
	lb := material.Label(th.Theme, th.TextSize, text)
	lb.Font.Weight = font.SemiBold
	return lb
}
