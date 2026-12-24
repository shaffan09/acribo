package references

import (
	"strings"

	"acribo/typst/bibtex"
)

// The functions in this file must not be used by other code than tests.

// ItemsForTest returns the displayed rows.
func (l *List) ItemsForTest() []Item { return l.visible }

// ClickForTest clicks a row.
func (l *List) ClickForTest(id string) { l.clicks[id].Click() }

func (p *Panel) ListForTest() *List { return &p.list }

// PressForTest clicks a button of the panel, or a filter with its number.
func (p *Panel) PressForTest(name string) {
	switch name {
	case "cite":
		p.citeBtn.Click()
	case "open":
		p.openBtn.Click()
	case "add":
		p.addBtn.Click()
	case "add missing":
		p.moreBtn.Click()
	case "problems":
		p.filterBtns[filterProblems].Click()
	case "cited":
		p.filterBtns[filterCited].Click()
	case "all":
		p.filterBtns[filterAll].Click()
	}
}

// SetStyleForTest selects a style in the menu.
func (p *Panel) SetStyleForTest(title string) {
	for _, item := range p.styles.items(p.srv.References().Get().Style) {
		if item.Label == title {
			item.OnClick()
			return
		}
	}
	panic("no style " + title)
}

// UseStyleFileForTest does what follows after a file was chosen.
func (p *Panel) UseStyleFileForTest(path string) error { return p.styles.useFile(path) }

// FocusForTest focuses a field.
func (f *Form) FocusForTest(name string) { f.focus = name }

// TextForTest returns the text of a field, and the message below it.
func (f *Form) TextForTest(name string) (text, message string) {
	if name == "key" {
		return f.key.editor.Text(), f.key.message
	}
	in := f.inputs[name]
	if in == nil {
		return "", ""
	}
	return in.editor.Text(), in.message
}

// SetKeyForTest types a key, and clicks the button to rename it.
func (f *Form) SetKeyForTest(key string) {
	f.key.editor.SetText(key)
	f.renameBtn.Click()
}

// SetTypeForTest selects a type in the menu.
func (f *Form) SetTypeForTest(file *bibtex.File, name string) {
	for _, item := range f.typeItems(file, f.entry) {
		if strings.TrimPrefix(item.Detail, "@") == name {
			item.OnClick()
		}
	}
}

func (d *CiteDialog) ListForTest() *List { return &d.list }

// SetForTest changes the form and the supplement of a selected reference.
func (d *CiteDialog) SetForTest(index int, supplement, form string) {
	d.selected[index].supplement.SetText(supplement)
	d.form = form
}

func (d *CiteDialog) SelectedForTest() []string {
	var keys []string
	for _, s := range d.selected {
		keys = append(keys, s.key+"["+s.supplement.Text()+"]"+d.form)
	}
	return keys
}

func (d *CiteDialog) ConfirmForTest() { d.confirmBtn.Click() }

// SetInputForTest replaces the text in the field for numbers and BibTeX.
func (d *AddDialog) SetInputForTest(text string) {
	d.input.SetText("")
	d.input.Insert(text)
}

func (d *AddDialog) FormForTest() *Form { return &d.form }

func (d *AddDialog) SourceForTest() string { return string(d.file.Src) }

func (d *AddDialog) MessageForTest() string { return d.message }

func (d *AddDialog) ConfirmForTest() { d.confirmBtn.Click() }

// ImportForTest does what follows after a file was chosen.
func (d *AddDialog) ImportForTest(path string) error {
	source, err := readImport(path)
	if err == nil {
		d.use(source, false)
	}
	return err
}

// ReadyForTest reports whether the reference is rendered.
func (p *Preview) ReadyForTest() bool { return p.hasImage }
