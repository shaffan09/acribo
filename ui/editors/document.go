package editors

import (
	"path/filepath"
	"strings"

	"github.com/oligo/gioview/view"

	"acribo/editor"
	"acribo/service"
	"acribo/typst/markup"
)

// document gives the services access to the text of a view.
type document struct {
	srcEditor *editor.TextEditor
}

var (
	_ service.OpenDocument = (*TypstEditor)(nil)
	_ service.OpenDocument = (*BibEditor)(nil)
	_ service.OpenDocument = (*GenericTextEditor)(nil)
)

// ViewFor returns the editor for a text file.
func ViewFor(path string) view.ViewID {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".typ":
		return TypstEditorViewID
	case ".bib":
		return BibEditorViewID
	}
	return GenericTextEditorViewID
}

func (d *document) Text() string  { return d.srcEditor.Text() }
func (d *document) Revision() int { return d.srcEditor.Revision() }
func (d *document) IsReady() bool { return d.srcEditor != nil && d.srcEditor.IsReady() }
func (d *document) CanEdit() bool { return d.srcEditor.CanEdit() }

// Save writes the changes which are not saved yet.
func (d *document) Save() error {
	if d.srcEditor == nil {
		return nil
	}
	return d.srcEditor.SavePending()
}

// ApplyChange changes the text. The caret stays at the same text.
func (d *document) ApplyChange(c markup.Change) bool {
	caret, _ := d.srcEditor.Selection()
	size := len([]rune(c.Text))
	switch {
	case caret >= c.End && c.End > c.Start, caret > c.End:
		caret += size - (c.End - c.Start)
	case caret > c.Start:
		caret = c.Start + size
	}
	return d.srcEditor.ApplyEdit(c.Start, c.End, c.Text, caret)
}
