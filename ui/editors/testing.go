package editors

import "looz.ws/typstify/editor"

// SourceEditorForTest gives access to the text of a view.
func SourceEditorForTest(te *TypstEditor) *editor.TextEditor { return te.srcEditor }
