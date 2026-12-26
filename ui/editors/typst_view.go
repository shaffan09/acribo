package editors

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"acribo/editor"
	"acribo/i18n"
	"acribo/keymap"
	"acribo/lsp"
	lspProtocol "acribo/lsp/protocol"
	"acribo/service"
	"acribo/service/mcp"
	"acribo/service/settings"
	"acribo/ui/dialog"
	uipreview "acribo/ui/preview"
	"acribo/ui/references"
	"acribo/ui/viewer"
	"acribo/ui/visual"
	"acribo/utils"
	appIcons "acribo/widgets/icons"
	"github.com/inkeliz/giohyperlink"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"
	"github.com/oligo/gvcode"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var (
	TypstEditorViewID = view.NewViewID("TypstEditor")
	searchIcon        = appIcons.NewSvgIcon(appIcons.Search)
	citationIcon      = appIcons.NewSvgIcon(appIcons.BookOpen)
	formulaIcon       = appIcons.NewSvgIcon(appIcons.SquareFunction)
	visualIcon        = appIcons.NewSvgIcon(appIcons.PenLine)
)

// caretContextSize is the number of characters around the caret which are used to find
// it in the preview.
const caretContextSize = 200

type TypstEditor struct {
	*view.BaseView
	document
	srv *service.ServiceFacade
	// visual displays the text of srcEditor in the visual mode.
	visual     *visual.View
	visualMode bool
	styles     *references.StyleMenu
	focus      bool
	targetFile string
	header     *editorHeader
	// problemsBtn is the label of a failed compilation.
	problemsBtn widget.Clickable
	words       wordCounter
	lspReady    bool
	lspClient   *lsp.Client

	// The preview is shared by all views.
	uiPreviewer *uipreview.Previewer

	// Outline
	cachedSymbols   atomic.Pointer[[]lspProtocol.DocumentSymbol]
	symbolsDirty    atomic.Bool
	symbolDebouncer *utils.Debouncer
	lastCaretPos    gvcode.Position

	// laidOut is set after the first layout of srcEditor. Positions of the text are not
	// available before.
	laidOut bool
	// pendingGoTo resolves the requested caret position, see GoTo.
	pendingGoTo func(text string) (line, col int)
}

func (te *TypstEditor) ID() view.ViewID {
	return TypstEditorViewID
}

func (te *TypstEditor) Title() string {
	if te.targetFile == "" {
		return "Typst Editor"
	} else {
		return filepath.Base(te.targetFile)
	}
}

func (te *TypstEditor) OnNavTo(intent view.Intent) error {
	te.BaseView.OnNavTo(intent)
	path, ok := intent.Params["path"].(string)
	if !ok {
		return errors.New("missing parameters")
	}

	te.targetFile = path

	rootDir := te.srv.CurrentProjectDir()
	if rootDir == "" {
		rootDir = filepath.Dir(te.targetFile)
	}

	err := te.setupEditor(path)
	if err != nil {
		return err
	}

	te.header = newEditorHeader(rootDir, te.targetFile, te.headerActions())
	te.lspReady = false
	te.symbolsDirty.Store(true)

	return nil
}

func (te *TypstEditor) OnResume() {
	previewSrv := te.srv.PreviewService()
	if previewSrv == nil {
		return
	}

	serverAddr := previewSrv.Address()
	if serverAddr == "" {
		return
	}

	if te.uiPreviewer == nil || !te.uiPreviewer.IsVisible() {
		return
	}

	te.srcEditor.FocusLsp()
	if !te.uiPreviewer.KeepPage {
		te.uiPreviewer.Navigate(serverAddr)
	}
}

// File returns the path of the edited file.
func (te *TypstEditor) File() string {
	return te.targetFile
}

// GoTo moves the caret to the position returned by resolve, and focuses the editor.
// The position is resolved when the editor is ready, with its current text.
func (te *TypstEditor) GoTo(resolve func(text string) (line, col int)) {
	te.pendingGoTo = resolve
	te.srv.RefreshWindow()
}

func (te *TypstEditor) handleGoTo(gtx C) {
	if te.pendingGoTo == nil || !te.laidOut {
		return
	}

	line, col := te.pendingGoTo(te.srcEditor.Text())
	te.pendingGoTo = nil
	te.srcEditor.RevealLine(line, col)
	te.visual.Reveal()
	te.Focus(gtx)
	te.lastCaretPos = gvcode.Position{Line: line, Column: col}
}

// syncPreview shows the position of the caret in the preview.
func (te *TypstEditor) syncPreview(caret gvcode.Position) {
	previewSrv := te.srv.PreviewService()
	if previewSrv == nil {
		return
	}

	if te.uiPreviewer != nil && te.uiPreviewer.IsVisible() {
		te.uiPreviewer.SetCaret(te.srcEditor.TextAroundCaret(caretContextSize))
	}
	previewSrv.ScrollToSource(lsp.SourceJump{File: te.targetFile, Line: caret.Line, Column: caret.Column})
}

func (te *TypstEditor) setupEditor(path string) error {
	showDiff := te.srv.Workspace().GitRepo().Branch != ""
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
	te.srcEditor.ApplyOptions(
		editor.WithListeners(editor.EditorListeners{
			OnSelectChange: func(p gvcode.Position) {
				te.lastCaretPos = p
				te.syncPreview(p)
			},
			OnOpenLink: te.openLink,
			OnTextChange: func() {
				te.symbolsDirty.Store(true)
			},
			OnEditFormula: te.editFormula,
		}),
	)
	te.visual = visual.New(srcEditor, visual.Host{
		Keymap:      te.srv.Keymap(),
		Run:         te.runInVisual,
		EditFormula: te.editFormula,
		EditLink:    func(url string, apply func(string)) { te.srv.RequestSwitch(dialog.LinkIntent(url, apply)) },
		OpenLink:    func(url string) { te.openLink(url, false) },
		EditText: func(title, hint, text string, apply func(string)) {
			te.srv.RequestSwitch(dialog.TextIntent(title, hint, text, apply))
		},
		ChooseImage: te.chooseImage,
		ResolvePath: te.resolvePath,
		ShowSource:  te.showSource,
		References:  func() *service.References { return te.srv.References().Get() },
		Cite:        te.cite,
		Cited:       te.cited,
		AddNote:     te.AddNote,
		EditNote:    te.editNote,
		// The list is added to the main document, unless it exists already.
		AddBibliography: te.addBibliography,
		LayoutStyles:    te.styles.Layout,
		Invalidate:      te.srv.RefreshWindow,
	})
	te.visualMode = te.srv.Settings().Layout().EditorMode == settings.VisualMode

	return nil
}

func (te *TypstEditor) setupLsp(gtx layout.Context) {
	if te.lspReady {
		return
	}
	defer func() {
		te.lspReady = true
	}()

	client := lsp.GetLspClient(te.srv.CurrentProjectDir(), te.srv.Settings())
	if client == nil {
		log.Println("LSP client is not initialized!")
		return
	}

	te.lspClient = client
	te.srcEditor.SetupLsp(gtx, client)
}

func (te *TypstEditor) headerActions() []editorHeaderAction {
	return []editorHeaderAction{
		{
			Name:      i18n.Translate("Visual Editor"),
			Shortcut:  func() string { return te.srv.Keymap().Label(keymap.ToggleVisual) },
			Icon:      visualIcon,
			Active:    func() bool { return te.visualMode },
			OnClicked: func(gtx C) { te.ToggleVisual() },
		},
		{
			Name:     i18n.Translate("Insert or Edit Formula"),
			Shortcut: func() string { return te.srv.Keymap().Label(keymap.InsertFormula) },
			Icon:     formulaIcon,
			OnClicked: func(gtx C) {
				if te.srcEditor.CanEdit() {
					caret, _ := te.srcEditor.Selection()
					te.editFormula(caret)
				}
			},
		},
		{
			Name:      i18n.Translate("Insert or Edit Citation"),
			Shortcut:  func() string { return te.srv.Keymap().Label(keymap.InsertCitation) },
			Icon:      citationIcon,
			OnClicked: func(gtx C) { te.Cite() },
		},
		historyAction(te.srv, te.File),
		{
			Name:     i18n.Translate("Find & Replace"),
			Shortcut: func() string { return te.srv.Keymap().Label(keymap.Find) },
			Icon:     searchIcon,
			OnClicked: func(gtx C) {
				if te.visualMode {
					te.runInVisual(gtx, keymap.Find)
					return
				}
				te.srcEditor.ToggleSearchBar(gtx)
			},
		},
	}
}

// ToggleVisual switches between the source code and the visual editor. The position of the
// caret is kept.
func (te *TypstEditor) ToggleVisual() {
	te.visualMode = !te.visualMode
	te.focus = true
	te.visual.Reveal()
	te.srv.RefreshWindow()

	layout := te.srv.Settings().Layout()
	layout.EditorMode = settings.SourceMode
	if te.visualMode {
		layout.EditorMode = settings.VisualMode
	}
	if err := layout.Save(); err != nil {
		log.Println("save editor mode failed: ", err)
	}
}

// runInVisual executes a command of the text editor in the visual mode.
func (te *TypstEditor) runInVisual(gtx C, id keymap.ID) {
	switch id {
	case keymap.Find:
		te.visual.OpenFind()
		te.srv.RefreshWindow()
	case keymap.QuickFix, keymap.Suggest, keymap.ToggleWrap:
		// They are only available for the source code.
	default:
		te.srcEditor.Run(gtx, id)
	}
}

// showSource switches to the source code and selects a part of it.
func (te *TypstEditor) showSource(start, end int) {
	te.visualMode, te.focus = false, true
	te.srcEditor.SetSelection(end, start)
	te.srv.RefreshWindow()
}

func (te *TypstEditor) update(gtx C) {
	te.setupLsp(gtx)
	te.handleGoTo(gtx)
	if te.focus {
		te.focus = false
		te.Focus(gtx)
	}
}

func (te *TypstEditor) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	te.update(gtx)
	defer func() {
		te.laidOut = true
		if te.pendingGoTo != nil {
			gtx.Execute(op.InvalidateCmd{})
		}
	}()

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return te.header.Layout(gtx, th) }),
		layout.Flexed(1, func(gtx C) D {
			if !te.visualMode {
				return te.srcEditor.Layout(gtx, th, te.srv.Settings().Editor())
			}
			te.srcEditor.Prepare(gtx, th, te.srv.Settings().Editor())
			return te.visual.Layout(gtx, th)
		}),
	)
}

// Focus moves the keyboard focus to the text.
func (te *TypstEditor) Focus(gtx C) {
	if te.visualMode {
		te.visual.Focus()
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	te.srcEditor.Focus(gtx)
}

// ReplacesShortcuts returns the commands which replace global ones with the same shortcut.
func (te *TypstEditor) ReplacesShortcuts(gtx C) []keymap.Scope {
	if te.visualMode && te.visual.Focused(gtx) {
		return []keymap.Scope{keymap.Visual}
	}
	return nil
}

// SetPreviewer implements the previewable interface, to synchronize the
// preview with the caret.
func (te *TypstEditor) SetPreviewer(previewer *uipreview.Previewer) {
	te.uiPreviewer = previewer
}

// Implements StatusIndicator to let statusbar render it.
func (te *TypstEditor) LayoutStatus(gtx C, th *theme.Theme) D {
	return layout.Flex{
		Axis:      layout.Horizontal,
		Alignment: layout.Middle,
	}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return te.layoutCompileStatus(gtx, th)
		}),
		layout.Rigid(func(gtx C) D { return te.layoutWords(gtx, th) }),
		layout.Rigid(func(gtx C) D {
			return te.srcEditor.LayoutStatus(gtx, th, te.srv)
		}),
	)
}

// OutlineSymbols implements navpanel.OutlineProvider.
func (te *TypstEditor) OutlineSymbols() []lspProtocol.DocumentSymbol {
	if te.symbolsDirty.Load() {
		te.symbolDebouncer.Run(func() {
			client := lsp.GetLspClient(te.srv.CurrentProjectDir(), te.srv.Settings())
			if client != nil && client.IsReady() {
				symbols, err := client.DocumentSymbols(context.Background(), te.targetFile)
				if err == nil {
					te.cachedSymbols.Store(&symbols)
					te.symbolsDirty.Store(false)
				} else {
					log.Println("fetch symbol error: ", err)
				}
			}
		})

	}
	cachedSymbols := te.cachedSymbols.Load()
	if cachedSymbols == nil {
		return nil
	}

	return *cachedSymbols
}

// OnOutlineSymbolSelected implements navpanel.OutlineProvider.
func (te *TypstEditor) OnOutlineSymbolSelected(symbol lspProtocol.DocumentSymbol) {
	line := int(symbol.SelectionRange.Start.Line)
	col := int(symbol.SelectionRange.Start.Character)
	te.srcEditor.NavigateToLine(line, col)
}

// CaretLine returns the current caret line (0-indexed) for outline bi-directional sync.
func (te *TypstEditor) CaretLine() int {
	return te.lastCaretPos.Line
}

// GetActiveDocument implements mcp.ActiveDocProvider.
func (te *TypstEditor) GetActiveDocument() mcp.ActiveDocument {
	var doc mcp.ActiveDocument
	doc.File = te.targetFile

	if te.srcEditor != nil {
		start, end := te.srcEditor.Selection()
		doc.CursorPos = start
		doc.Selection.Start = start
		doc.Selection.End = end
		doc.Selection.Content = te.srcEditor.SelectedText()
	}
	return doc
}

func (te *TypstEditor) OnFinish() {
	te.BaseView.OnFinish()
	if te.srcEditor != nil {
		te.srcEditor.Close()
		te.visual.Close()
	}
}

func (te *TypstEditor) openLink(link string, external bool) {
	isHttpLink := strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://")
	if isHttpLink {
		if err := giohyperlink.Open(link); err != nil {
			log.Printf("error: opening hyperlink: %v, url: %s", err, link)
		}
		return
	}

	if external {
		utils.OpenInExternalApp(link)
		return
	}

	// Open using internal views.

	pattern := `(\.png|\.jpg|\.jpeg|\.gif|\.PNG|\.JPG|\.JPEG|\.GIF)$`
	matched, err := regexp.MatchString(pattern, link)

	if err == nil && matched {
		openIntent := view.Intent{
			Target:      viewer.ImgViewerViewID,
			ShowAsModal: false,
			RequireNew:  true,
			Params: map[string]interface{}{
				"path": link,
			},
		}
		te.srv.RequestSwitch(openIntent)
		return

	}

	if utils.IsTextFile(link) {
		target := ViewFor(link)
		// open as text
		intent := view.Intent{
			Target:      target,
			ShowAsModal: false,
			RequireNew:  true,
			Params: map[string]interface{}{
				"path": link,
			},
		}
		te.srv.RequestSwitch(intent)
		return
	} else {
		utils.OpenInExternalApp(link)
	}
}

func NewTypstEditor(srv *service.ServiceFacade) view.View {
	return &TypstEditor{
		BaseView: &view.BaseView{},
		srv:      srv,
		styles:   references.NewStyleMenu(srv),
		symbolDebouncer: &utils.Debouncer{
			Debounce: time.Millisecond * 300,
		},
	}
}
