package editors

import (
	"acribo/editor"
	"acribo/ui/references"
	"acribo/ui/visual"
)

// SourceEditorForTest gives access to the text of a view.
func SourceEditorForTest(te *TypstEditor) *editor.TextEditor { return te.srcEditor }

// VisualForTest returns the visual editor of a view, and whether it is displayed.
func VisualForTest(te *TypstEditor) (*visual.View, bool) { return te.visual, te.visualMode }

// BibForTest is the visual editor of a bibliography.
type BibForTest struct{ *BibEditor }

func (b BibForTest) Form() *references.Form     { return &b.form }
func (b BibForTest) List() *references.List     { return &b.list }
func (b BibForTest) Keys() []string             { return b.keys() }
func (b BibForTest) IsVisual() bool             { return b.visualMode }
func (b BibForTest) Selected() string           { return b.selectedKey }
func (b BibForTest) Source() *editor.TextEditor { return b.srcEditor }
func (b BibForTest) SetType(name string)        { b.form.SetTypeForTest(b.file, name) }
func (b BibForTest) Remove()                    { b.removeBtn.Click() }

func (b BibForTest) HasPreview() bool { return b.preview.ReadyForTest() }
