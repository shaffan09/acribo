package editors

import (
	"errors"
	"path/filepath"

	"gioui.org/layout"
	"gioui.org/op"
	"looz.ws/typstify/editor"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/service"

	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"
)

var (
	GenericTextEditorViewID = view.NewViewID("GenericTextEditor")
)

type GenericTextEditor struct {
	*view.BaseView
	srv *service.ServiceFacade

	srcEditor   *editor.TextEditor
	header      *editorHeader
	currentFile string

	// laidOut and pendingGoTo are used like in TypstEditor.
	laidOut     bool
	pendingGoTo func(text string) (line, col int)
}

func (te *GenericTextEditor) ID() view.ViewID {
	return GenericTextEditorViewID
}

func (te *GenericTextEditor) Title() string {
	if te.currentFile == "" {
		return "Text Editor"
	} else {
		return filepath.Base(te.currentFile)
	}
}

func (te *GenericTextEditor) OnNavTo(intent view.Intent) error {
	te.BaseView.OnNavTo(intent)
	path, ok := intent.Params["path"].(string)
	if !ok {
		return errors.New("missing parameters")
	}

	rootDir := te.srv.CurrentProjectDir()

	showDiff := te.srv.Workspace().GitRepo().Branch != ""

	te.currentFile = path
	srcEditor, err := editor.NewTextEditor(path, showDiff, te.srv.Settings().Editor())
	if err != nil {
		return err
	}
	if err := srcEditor.BindWorkspaceWatcher(te.srv); err != nil {
		srcEditor.Close()
		return err
	}

	te.srcEditor = srcEditor
	te.laidOut = false
	te.srcEditor.SetupGrammar(te.srv.Grammar(), te.srv.RefreshWindow)
	te.header = newEditorHeader(rootDir, te.currentFile, te.headerActions())
	return nil
}

func (te *GenericTextEditor) headerActions() []editorHeaderAction {
	return []editorHeaderAction{
		{
			Name:     i18n.Translate("Find & Replace"),
			Shortcut: func() string { return te.srv.Keymap().Label(keymap.Find) },
			Icon:     searchIcon,
			OnClicked: func(gtx C) {
				te.srcEditor.ToggleSearchBar(gtx)
			},
		},
	}
}

func (te *GenericTextEditor) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if te.pendingGoTo != nil && te.laidOut {
		line, col := te.pendingGoTo(te.srcEditor.Text())
		te.pendingGoTo = nil
		te.srcEditor.RevealLine(line, col)
		te.srcEditor.Focus(gtx)
	}
	defer func() {
		te.laidOut = true
		if te.pendingGoTo != nil {
			gtx.Execute(op.InvalidateCmd{})
		}
	}()

	te.header.SetCurrentPath(te.currentFile)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return te.header.Layout(gtx, th) }),
		layout.Flexed(1, func(gtx C) D { return te.srcEditor.Layout(gtx, th, te.srv.Settings().Editor()) }),
	)
}

// Focus moves the keyboard focus to the text.
func (te *GenericTextEditor) Focus(gtx C) { te.srcEditor.Focus(gtx) }

// File returns the path of the edited file.
func (te *GenericTextEditor) File() string { return te.currentFile }

// GoTo moves the caret to the position returned by resolve, and focuses the editor.
func (te *GenericTextEditor) GoTo(resolve func(text string) (line, col int)) {
	te.pendingGoTo = resolve
	te.srv.RefreshWindow()
}

// Implements StatusIndicator to let statusbar render it.
func (te *GenericTextEditor) LayoutStatus(gtx C, th *theme.Theme) D {
	return te.srcEditor.LayoutStatus(gtx, th, te.srv)
}

func (va *GenericTextEditor) OnFinish() {
	va.BaseView.OnFinish()
	// Put your cleanup code here.
	if va.srcEditor != nil {
		va.srcEditor.Close()
	}
}

func NewGenericTextEditor(srv *service.ServiceFacade) view.View {
	return &GenericTextEditor{
		BaseView: &view.BaseView{},
		srv:      srv,
	}
}
