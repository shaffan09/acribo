package editors

import (
	"looz.ws/typstify/editor"
	"looz.ws/typstify/ui/visual"
)

// SourceEditorForTest gives access to the text of a view.
func SourceEditorForTest(te *TypstEditor) *editor.TextEditor { return te.srcEditor }

// VisualForTest returns the visual editor of a view, and whether it is displayed.
func VisualForTest(te *TypstEditor) (*visual.View, bool) { return te.visual, te.visualMode }
