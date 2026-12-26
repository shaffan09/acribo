package editor

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/x/component"
	"github.com/fsnotify/fsnotify"
	"github.com/oligo/gioview/menu"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gvcode"
	"github.com/oligo/gvcode/addons/completion"
	gvcolor "github.com/oligo/gvcode/color"
	"github.com/oligo/gvcode/gutter/providers"
	"github.com/oligo/gvcode/textstyle/decoration"
	"github.com/oligo/gvcode/textstyle/syntax"

	"acribo/keymap"
	"acribo/lsp"
	"acribo/lsp/protocol"
	"acribo/service"
	"acribo/service/bus"
	"acribo/service/history"
	"acribo/service/settings"
	"acribo/typst"
	"acribo/utils"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var errHighlightColor, _ = gvcolor.Hex2Color("#e74c3c")

type TextEditor struct {
	state *gvcode.Editor
	// originalHash is the digest of the file when it was read or saved last. It is
	// guarded by autoSaver.Exclusive.
	originalHash string
	// initial is the content of the file when it was opened. It is only set until the editor
	// is bound to a workspace.
	initial []byte
	// saveErr is the reason why the file could not be saved or reloaded, if any.
	saveErr     atomic.Pointer[error]
	filename    string // for syntax highlight
	autoSaver   *AutoSaver
	highlighter *Highlighter
	colorScheme *syntax.ColorScheme
	wrapLine    bool

	contextMenu *menu.ContextMenu
	//editorConf  *editor.EditorConf
	status    *EditorStatus
	searchbar *TextSearchBar
	xScroll   widget.Scrollbar
	yScroll   widget.Scrollbar
	swipe     swipe

	// features relying on LSP.
	lspClient *lsp.Client
	hoverTips *HoverTips
	popup     *completion.CompletionPopup
	// completion was set up with the shortcuts of keymapVersion.
	completion    *completion.DefaultCompletion
	keymapVersion int
	// diagnostics decorations
	diagnosticsDecos []decoration.Decoration
	overviewRuler    OverviewRuler

	// grammar checking, nil if it is not supported for the file.
	grammar *grammarChecker
	// position of the last right click, relative to the editor.
	contextClickPos f32.Point
	searchbarHeight int

	diffProvider          *providers.VCSDiffProvider
	differ                *GitDiff
	pendingExternalChange atomic.Bool
	srv                   *service.ServiceFacade

	listeners EditorListeners

	// revision is raised with every change of the text.
	revision int
	// laidOut is set after the first layout. The text can't be edited before.
	laidOut bool
}

func (me *TextEditor) File() string {
	return me.filename
}

func (me *TextEditor) Layout(gtx layout.Context, th *theme.Theme, settings *settings.EditorSettings) layout.Dimensions {
	if me.contextMenu == nil {
		me.contextMenu = menu.NewContextMenu(EditorMenuOptions(gtx, me), false)
		// me.contextMenu.Background = misc.WithAlpha(th.Fg, th.HoverAlpha)
		me.contextMenu.MaxWidth = min(unit.Dp(230), unit.Dp(gtx.Constraints.Max.X/int(gtx.Metric.PxPerDp)))
	}

	me.update(gtx, th)
	dims := me.layoutEditor(gtx, th, settings)
	me.contextMenu.Layout(gtx, th)
	return dims
}

// layout the editor with a background layer to handle shortcut key events
func (me *TextEditor) layoutEditor(gtx C, th *theme.Theme, settings *settings.EditorSettings) D {
	var editorDims D

	scrollIndicatorColor := me.colorScheme.Foreground.MulAlpha(0x30)

	editorOps := func() op.CallOp {
		macro := op.Record(gtx.Ops)
		editorDims = func(gtx C) D {
			return layout.Flex{
				Axis: layout.Vertical,
			}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					// Layout search bar on top of the editor
					return layout.Inset{Right: unit.Dp(16)}.Layout(gtx, func(gtx C) D {
						dims := me.layoutSearchBar(gtx, th)
						me.searchbarHeight = dims.Size.Y
						return dims
					})
				}),
				layout.Flexed(1, func(gtx C) D {
					return layout.Flex{
						Axis: layout.Horizontal,
					}.Layout(gtx,
						layout.Flexed(1.0, func(gtx layout.Context) layout.Dimensions {
							me.state.WithOptions(
								gvcode.WithFont(font.Font{Typeface: font.Typeface(settings.TypeFace), Weight: font.Weight(settings.Weight)}),
								gvcode.WithTextSize(unit.Sp(settings.TextSize)),
								gvcode.WithLineHeight(0, settings.LineHeightScale),
							)

							dims := me.state.Layout(gtx, th.Shaper)
							me.laidOut = true
							me.layoutSwipe(gtx, dims.Size)

							// draw overlay
							me.state.PaintOverlay(gtx, me.hoverTips.Pos(), func(gtx layout.Context) layout.Dimensions {
								return me.hoverTips.Layout(gtx, th)
							})
							me.layoutQuickFixMenu(gtx, th, dims.Size)

							macro := op.Record(gtx.Ops)
							scrollbarDims := func(gtx C) D {
								return layout.Inset{
									Left: gtx.Metric.PxToDp(me.state.GutterWidth()),
								}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									minX, maxX, _, _ := me.state.ScrollRatio()
									bar := utils.MakeScrollbar(th.Theme, &me.xScroll, scrollIndicatorColor.NRGBA())
									return bar.Layout(gtx, layout.Horizontal, minX, maxX)
								})
							}(gtx)

							scrollbarOp := macro.Stop()
							defer op.Offset(image.Point{Y: dims.Size.Y - scrollbarDims.Size.Y}).Push(gtx.Ops).Pop()
							scrollbarOp.Add(gtx.Ops)

							return dims
						}),

						layout.Rigid(func(gtx C) D {
							me.overviewRuler.Layout(gtx, th)

							_, _, minY, maxY := me.state.ScrollRatio()
							bar := utils.MakeScrollbar(th.Theme, &me.yScroll, scrollIndicatorColor.NRGBA())
							return bar.Layout(gtx, layout.Vertical, minY, maxY)
						}),
					)

				}),
			)
		}(gtx)

		return macro.Stop()
	}()

	defer clip.Rect(image.Rectangle{Max: editorDims.Size}).Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, me)
	editorOps.Add(gtx.Ops)

	return editorDims
}

func (me *TextEditor) layoutSearchBar(gtx C, th *theme.Theme) D {
	gtx.Constraints.Min = image.Point{}
	marco := op.Record(gtx.Ops)
	dims := me.searchbar.Layout(gtx, th)
	callOp := marco.Stop()

	if !me.searchbar.Visible() {
		return D{}
	}

	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	paint.FillShape(gtx.Ops, th.Bg, clip.Rect{Max: gtx.Constraints.Max}.Op())

	// surface return zero dimensions, so we have to use the inner widget's dims here.
	defer op.Offset(image.Point{X: gtx.Constraints.Max.X - dims.Size.X}).Push(gtx.Ops).Pop()
	surface := component.Surface(th.Theme)
	surface.CornerRadius = unit.Dp(4)
	surface.Layout(gtx, func(gtx C) D {
		callOp.Add(gtx.Ops)
		return dims
	})

	return dims
}

func (me *TextEditor) ToggleSearchBar(gtx C) {
	if me.searchbar.Visible() {
		me.searchbar.Hide(gtx)
	} else {
		me.searchbar.Show(gtx)
	}
}

func (me *TextEditor) LayoutStatus(gtx C, th *theme.Theme, srv *service.ServiceFacade) D {
	return layout.Flex{
		Axis:      layout.Horizontal,
		Alignment: layout.Middle,
	}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return me.layoutGrammarStatus(gtx, th)
		}),
		layout.Rigid(func(gtx C) D {
			// It can be laid out before the first update of the editor.
			return me.ensureStatus().Layout(gtx, th, me, srv)
		}),
	)
}

func (me *TextEditor) update(gtx layout.Context, th *theme.Theme) {
	if me.pendingExternalChange.Swap(false) {
		me.autoSaver.Exclusive(me.checkExternalChanges)
	}

	colorScheme := th.Get("codeColorScheme").(string)

	colorSchemeChanged := me.colorScheme == nil || me.colorScheme.Name != colorScheme
	if colorSchemeChanged {
		me.colorScheme = buildColorScheme(colorScheme)
		me.colorScheme.Background = gvcolor.MakeColor(th.Bg) // overwrite with global palette color.
		me.colorScheme.SelectColor = gvcolor.MakeColor(th.ContrastBg).MulAlpha(0x60)
		me.colorScheme.LineColor = me.colorScheme.Foreground.MulAlpha(0x20)
		me.colorScheme.LineNumberColor = me.colorScheme.Foreground.MulAlpha(0xb6)
		me.state.WithOptions(gvcode.WithColorScheme(*me.colorScheme))

		me.highlighter.Highlight(me.state)
		me.hoverTips.SetColorScheme(colorScheme)
	}

	if me.completion != nil && me.keymapVersion != me.keymap().Version() {
		me.setupCompletion(me.popup.Size)
	}
	if me.popup != nil {
		me.popup.TextSize = th.TextSize - 1
		me.popup.Theme = th.Theme
	}

	xScrollDist := me.xScroll.ScrollDistance()
	yScrollDist := me.yScroll.ScrollDistance()
	if xScrollDist != 0.0 || yScrollDist != 0.0 {
		me.state.Scroll(gtx, xScrollDist, yScrollDist)
	}

	scrollY := me.state.TextView().ScrollOff().Y
	me.handleEvents(gtx)
	me.updateSwipe(gtx, me.state.TextView().ScrollOff().Y-scrollY)

	me.overviewRuler.SetLines(me.state.Lines())
	me.updateDiagnostics()
	me.updateGrammar(gtx)
	me.updateStatusBar()

	// process events from hover tip window
	link, external := me.hoverTips.Update(gtx, th)
	if strings.HasPrefix(link, grammarLinkPrefix) {
		me.onGrammarLink(gtx, link)
	} else if link != "" && me.listeners.OnOpenLink != nil {
		me.listeners.OnOpenLink(link, external)
	}

	if me.differ != nil {
		if hunks := me.differ.PendingHunks(); hunks != nil {
			me.diffProvider.UpdateDiff(hunks)
			me.overviewRuler.UpdateDiffMarkers(hunks)
		}
	}

	if tokens := me.highlighter.PendingTokens(me.state.Len()); tokens != nil {
		me.state.SetSyntaxTokens(tokens...)
	}

}

func (me *TextEditor) handleEvents(gtx layout.Context) {
	// handle editor events
	for {
		event, ok := me.state.Update(gtx)
		if !ok {
			break
		}

		switch evt := event.(type) {
		case gvcode.ChangeEvent:
			me.handleTextChange()

		case gvcode.HoverEvent:
			if me.lspClient == nil && me.grammar == nil {
				continue
			}
			me.onHover(gtx, evt)

		case gvcode.SelectEvent:
			me.hoverTips.Clear(gtx)
			if me.grammar != nil {
				me.grammar.hover = nil
			}

			if me.listeners.OnSelectChange != nil {
				start, end := me.state.Selection()
				if start != end {
					return
				}

				line, col := me.state.CaretPos()
				me.listeners.OnSelectChange(gvcode.Position{Line: line, Column: col})
			}
		}
	}

	for _, id := range me.keymap().Pressed(gtx, keymap.Editor, me.state) {
		me.run(gtx, id)
	}

	// key and pointer handler
	for {
		e, ok := gtx.Event(
			pointer.Filter{
				Target:  me,
				Kinds:   pointer.Press | pointer.Scroll,
				ScrollY: pointer.ScrollRange{Min: math.MinInt32, Max: math.MaxInt32},
			},
			key.Filter{Focus: me.state, Name: key.NameEscape},
		)
		if !ok {
			break
		}

		switch event := e.(type) {
		case pointer.Event:
			if event.Kind == pointer.Scroll {
				me.swipe.unusedY += event.Scroll.Y
			} else if event.Buttons.Contain(pointer.ButtonSecondary) {
				me.contextClickPos = event.Position
			}
		case key.Event:
			if event.Name == key.NameEscape {
				me.searchbar.Hide(gtx)
			}
		}
	}

}

// handleTextChange updates everything which depends on the text.
func (me *TextEditor) handleTextChange() {
	me.revision++
	me.onTextChanged()
	me.highlighter.Highlight(me.state)
	me.searchbar.ReSearch()
	if me.lspClient != nil {
		me.lspClient.OnEditorUpdated(me.filename, me.state.GetReader())
	}
	me.onGrammarTextChanged()
	me.updateDiff()
}

// defaultKeymap is used by editors which are not bound to the services of the application.
var defaultKeymap = keymap.New(nil)

func (me *TextEditor) keymap() *keymap.Keymap {
	if me.srv == nil {
		return defaultKeymap
	}
	return me.srv.Keymap()
}

// Run executes a command of the editor scope.
func (me *TextEditor) Run(gtx layout.Context, id keymap.ID) { me.run(gtx, id) }

func (me *TextEditor) run(gtx layout.Context, id keymap.ID) {
	switch id {
	case keymap.Save:
		if me.state.Mode() != gvcode.ModeReadOnly {
			me.onTextChanged()
			me.autoSaver.Save()
		}
	case keymap.Find:
		me.searchbar.Show(gtx)
	case keymap.QuickFix:
		caret, _ := me.state.Selection()
		me.ShowQuickFix(caret)
	case keymap.ToggleLock:
		me.toggleLock()
	case keymap.ToggleWrap:
		me.toggleWrap()
	case keymap.InsertFormula:
		caret, _ := me.state.Selection()
		me.editFormula(caret)
	}
}

// editFormula edits the formula at the offset, or inserts a new one.
func (me *TextEditor) editFormula(offset int) {
	if me.listeners.OnEditFormula != nil && me.CanEdit() {
		me.listeners.OnEditFormula(offset)
	}
}

func (me *TextEditor) toggleLock() {
	me.state.WithOptions(gvcode.ReadOnlyMode(me.state.Mode() != gvcode.ModeReadOnly))
}

func (me *TextEditor) toggleWrap() {
	me.wrapLine = !me.wrapLine
	me.state.WithOptions(gvcode.WrapLine(me.wrapLine))
}

func (me *TextEditor) queryDocOnHover(pos gvcode.Position) (string, f32.Point) {
	if me.lspClient == nil {
		return "", f32.Point{}
	}

	result0, err := me.lspClient.Hover(context.Background(), me.filename, pos.Line, pos.Column)
	if err != nil {
		log.Printf("run lsp hover failed: %v", err)
		return "", f32.Point{}
	} else if result0 != nil {
		pixelPos := f32.Point{}

		if result0.Range != nil {
			_, pixelPos = me.state.ConvertPos(int(result0.Range.Start.Line), int(result0.Range.Start.Character))
		}

		return string(result0.Contents), pixelPos
	}

	return "", f32.Point{}
}

func (me *TextEditor) queryDiagnosticsOnHover(pos gvcode.Position) (string, f32.Point) {
	if me.lspClient == nil {
		return "", f32.Point{}
	}

	diagnostics := me.lspClient.Diagnostics(me.filename)
	if diagnostics == nil {
		return "", f32.Point{}
	}

	ppos := protocol.Position{Line: uint32(pos.Line), Character: uint32(pos.Column)}
	for _, diag := range diagnostics.Diagnostics {
		if protocol.ComparePosition(diag.Range.Start, ppos) <= 0 && protocol.ComparePosition(diag.Range.End, ppos) >= 0 {
			_, pixelPos := me.state.ConvertPos(int(diag.Range.Start.Line), int(diag.Range.Start.Character))

			return diag.Message, pixelPos
		}
	}

	return "", f32.Point{}
}

func (me *TextEditor) updateDiagnostics() {
	if me.lspClient == nil {
		return
	}

	// Add decorations to virsualize LSP diagnostics information.
	diagnostics := me.lspClient.Diagnostics(me.filename)
	if diagnostics != nil && diagnostics.Refreshed() {
		me.state.ClearDecorations(me.filename)
		me.diagnosticsDecos = me.diagnosticsDecos[:0]
		lineMarkers := make([]int, 0)
		for _, diag := range diagnostics.Diagnostics {
			start, _ := me.state.ConvertPos(int(diag.Range.Start.Line), int(diag.Range.Start.Character))
			end, _ := me.state.ConvertPos(int(diag.Range.End.Line), int(diag.Range.End.Character))
			me.diagnosticsDecos = append(me.diagnosticsDecos,
				decoration.Decoration{
					Source:   me.filename,
					Start:    start,
					End:      end,
					Squiggle: &decoration.Squiggle{Color: errHighlightColor},
				},
			)
			lineMarkers = append(lineMarkers, int(diag.Range.Start.Line))
		}

		me.overviewRuler.UpdateDiagnosticMarkers(lineMarkers...)

		if len(me.diagnosticsDecos) > 0 {
			err := me.state.AddDecorations(me.diagnosticsDecos...)
			if err != nil {
				log.Println("Failed to add decorations for linter error: ", err)
			}
		}
	}
}

func (me *TextEditor) updateStatusBar() {
	me.ensureStatus()

	me.status.Pos.Y, me.status.Pos.X = me.state.CaretPos()
	me.status.SelectedChars = me.state.SelectionLen()
	if indent, size := me.state.TabStyle(); indent == gvcode.Spaces {
		me.status.Indentation = fmt.Sprintf("Spaces: %d", size)
	} else {
		me.status.Indentation = fmt.Sprintf("Tab: %d", size)
	}
	me.status.SaveErr = nil
	if err := me.saveErr.Load(); err != nil {
		me.status.SaveErr = *err
	}
	me.status.ReadOnly = me.state.Mode() == gvcode.ModeReadOnly

	if me.status.Encoding == "" {
		me.status.Encoding = fileEncoding(me.filename)
	}

	if me.status.EndOfLine == "" {
		lineEnding := me.state.DetectedLineEnding()
		if lineEnding == gvcode.CRLF {
			me.status.EndOfLine = "CRLF"
		} else {
			me.status.EndOfLine = "LF"
		}
	}

	me.status.Language = me.highlighter.Language()

	if strings.EqualFold(me.status.Language, "Typst") {
		me.status.CompilerVer = strings.TrimSpace(typst.CurrentVersion())
	}
}

func (me *TextEditor) onTextChanged() {
	me.autoSaver.Update(me.state.PrepareForSave(me.state.Text()))

	if me.listeners.OnTextChange != nil {
		me.listeners.OnTextChange()
	}
}

func (me *TextEditor) setSaveErr(err error) {
	if err == nil {
		me.saveErr.Store(nil)
		return
	}
	me.saveErr.Store(&err)
}

// SavePending saves the changes which are not saved yet. It can be called by any goroutine.
func (me *TextEditor) SavePending() error {
	if me.autoSaver == nil {
		return nil
	}
	return me.autoSaver.Save()
}

func (me *TextEditor) hasPendingChanges() bool {
	return me.autoSaver != nil && me.autoSaver.HasPendingChanges()
}

func (me *TextEditor) BindWorkspaceWatcher(srv *service.ServiceFacade) error {
	me.srv = srv
	srv.History().AddLater(me.filename, me.initial, history.Opened)
	me.initial = nil

	if err := srv.Workspace().WatchFile(me.filename); err != nil {
		return err
	}

	srv.EventBus().Subscribe(me, "editor.file.changed", `workspace\.file\.changed`, func(topic string, data interface{}) {
		evt, ok := data.(bus.FileChangedEvent)
		if !ok || filepath.Clean(evt.Path) != filepath.Clean(me.filename) {
			return
		}

		me.pendingExternalChange.Store(true)
		me.srv.RefreshWindow()
	})

	// watch git branch switch
	if me.differ != nil {
		srv.EventBus().Subscribe(me, "editor.gitbranch.changed", `git\.branch\.changed`, func(topic string, data interface{}) {
			me.differ.ReloadBaseline(false) // blocking call, can be optimized.
			me.updateDiff()
			me.srv.RefreshWindow()
		})

		srv.EventBus().Subscribe(me, "editor.git.staged", `git\.file\.staged`, func(topic string, data interface{}) {
			me.differ.ReloadBaseline(true)
			me.updateDiff()
			me.srv.RefreshWindow()

		})
	}

	return nil
}

func (me *TextEditor) ensureStatus() *EditorStatus {
	if me.status == nil {
		me.status = &EditorStatus{}
	}

	return me.status
}

// checkExternalChanges reloads the file if it was modified by another program. It must not
// run during a save, which would look like such a modification.
func (me *TextEditor) checkExternalChanges() {
	content, err := os.ReadFile(me.filename)
	if err != nil {
		me.setSaveErr(err)
		return
	}

	newHash := calcDigest(content)
	if newHash == me.originalHash {
		me.setSaveErr(nil)
		return
	}

	if me.hasPendingChanges() {
		me.setSaveErr(errors.New("file changed on disk while editor has unsaved changes"))
		return
	}

	if err := me.reloadContent(content, newHash); err != nil {
		me.setSaveErr(err)
		return
	}

	me.setSaveErr(nil)
}

func (me *TextEditor) reloadContent(content []byte, hash string) error {
	if me.srv != nil {
		me.srv.History().AddLater(me.filename, []byte(me.state.PrepareForSave(me.state.Text())), history.Edited)
		me.srv.History().AddLater(me.filename, content, history.Changed)
	}
	start, end := me.state.Selection()
	me.state.SetText(string(content))

	textLen := me.state.Len()
	if start > textLen {
		start = textLen
	}
	if end > textLen {
		end = textLen
	}
	me.state.SetCaret(start, end)

	me.revision++
	me.originalHash = hash
	me.highlighter.Highlight(me.state)
	me.searchbar.ReSearch()
	me.updateDiff()

	if me.lspClient != nil {
		me.lspClient.OnEditorUpdated(me.filename, me.state.GetReader())
		me.lspClient.OnEditorSaved(me.filename)
	}
	if me.grammar != nil {
		me.onGrammarTextChanged()
		me.locateGrammarIssues(true) // SetText has removed the decorations
	}

	return nil
}

// Selection returns the current selection range as rune offsets.
func (me *TextEditor) Selection() (start, end int) {
	return me.state.Selection()
}

// SelectedText returns the currently selected text.
func (me *TextEditor) SelectedText() string {
	return me.state.SelectedText()
}

// NavigateToLine moves the editor caret to the given line and column (0-indexed).
func (me *TextEditor) NavigateToLine(line, col int) {
	off, _ := me.state.ConvertPos(line, col)
	me.state.SetCaret(off, off)
}

// RevealLine moves the caret like NavigateToLine. If the caret is outside of the visible
// text, it is scrolled to one third of the height of the editor, or as close as the start
// and the end of the text allow, so that the text around it can be read.
func (me *TextEditor) RevealLine(line, col int) {
	me.NavigateToLine(line, col)

	view := me.state.TextView()
	height := view.Viewport().Dy()
	pos, ascent, descent := view.CaretInfo()
	if pos.Y-ascent < 0 || pos.Y+descent > height {
		view.ScrollRel(0, pos.Y-height/3)
	}
}

// Text returns the content of the editor.
func (me *TextEditor) Text() string {
	return me.state.Text()
}

// TextAroundCaret returns up to size characters before and after the caret.
func (me *TextEditor) TextAroundCaret(size int) (before, after string) {
	caret, _ := me.state.Selection()
	return me.state.ReadTextBetween(max(caret-size, 0), caret),
		me.state.ReadTextBetween(caret, min(caret+size, me.state.Len()))
}

// Focus requests the keyboard focus for the editor.
func (me *TextEditor) Focus(gtx layout.Context) {
	gtx.Execute(key.FocusCmd{Tag: me.state})
}

// Let the LSP server(tinymist) detect the focused file.
func (me *TextEditor) FocusLsp() {
	if me.lspClient != nil {
		me.lspClient.OnEditorUpdated(me.filename, me.state.GetReader())
	}
}

func (me *TextEditor) convertIndentation(kind gvcode.TabStyle, tabWidth int, text string) string {
	reader := bufio.NewReader(strings.NewReader(text))
	buf := &bytes.Buffer{}

	tabIndent := "\t"
	spaceIndent := strings.Repeat(" ", tabWidth)

	for {
		line, readErr := reader.ReadBytes('\n')
		if strings.TrimSpace(string(line)) == "" && readErr == nil {
			buf.Write(line)
			continue // Ignore empty lines
		}

		tabs := 0
		spaces := 0
		spaceCnt := 0
		for _, r := range line {
			if r == '\t' {
				tabs++
			} else if r == ' ' {
				spaceCnt++
				if spaceCnt == tabWidth {
					spaces++
					spaceCnt = 0
					continue
				}
			} else {
				// other chars
				break
			}
		}

		if tabs > 0 {
			if kind == gvcode.Tabs {
				buf.Write(line)
			} else {
				buf.WriteString(strings.Replace(string(line), tabIndent, spaceIndent, tabs))
			}
		} else if spaces > 0 {
			if kind == gvcode.Spaces {
				buf.Write(line)
			} else {
				buf.WriteString(strings.Replace(string(line), spaceIndent, tabIndent, spaces))
			}
		} else {
			buf.Write(line)
		}

		if readErr != nil {
			break
		}
	}

	return buf.String()

}

func (me *TextEditor) Close() error {
	me.autoSaver.Stop() // logs its error
	me.highlighter.Close()
	if me.srv != nil {
		if me.revision > 0 {
			// Also if it could not be saved.
			me.srv.History().AddLater(me.filename, []byte(me.state.PrepareForSave(me.state.Text())), history.Closed)
		}
		me.srv.EventBus().Unsubscribe(me)
		if err := me.srv.Workspace().UnwatchFile(me.filename); err != nil && !errors.Is(err, fsnotify.ErrNonExistentWatch) {
			log.Println("unwatch file failed: ", err)
		}
	}

	if me.differ != nil {
		me.differ.Stop()
	}

	if me.lspClient != nil {
		me.lspClient.OnEditorClosed(me.filename)
	}
	me.closeGrammar()
	return nil
}

func (te *TextEditor) SetupLsp(gtx layout.Context, client *lsp.Client) {
	te.autoSaver.Exclusive(func() { te.lspClient = client }) // a save notifies the client
	maxSize := gtx.Constraints.Max
	te.setupCompletion(image.Point{
		X: min(gtx.Dp(unit.Dp(550)), maxSize.X),
		Y: min(gtx.Dp(unit.Dp(350)), maxSize.Y),
	})
	client.OnEditorUpdated(te.filename, te.state.GetReader())
}

// setupCompletion enables the auto completion with the current shortcuts.
func (te *TextEditor) setupCompletion(popupSize image.Point) {
	if te.completion != nil {
		te.completion.Cancel()
		te.state.RemoveCommands(te.completion)
		te.state.RemoveCommands(te.popup)
	}

	cm := &completion.DefaultCompletion{Editor: te.state}
	completor := lsp.NewLspAutoCompletor(te.lspClient, te.filename, te.state)
	if completor == nil {
		log.Println("failed to setup auto completor")
		return
	}
	te.completion = cm
	te.popup = completion.NewCompletionPopup(te.state, cm)
	te.popup.Size = popupSize

	// A completor has only one key, so there is one for each of the shortcuts.
	te.keymapVersion = te.keymap().Version()
	typed := false
	for _, chord := range te.keymap().Bindings(keymap.Suggest) {
		for _, name := range chord.Names() {
			cm.AddCompletor(completor.WithKey(name, chord.Modifiers, typed), te.popup)
			typed = true
		}
	}
	if !typed {
		cm.AddCompletor(completor, te.popup)
	}
	te.state.WithOptions(gvcode.WithAutoCompletion(cm))
}

func (me *TextEditor) updateDiff() {
	if me.differ == nil {
		return
	}

	me.differ.Trigger(me.state)
}

func (me *TextEditor) ApplyOptions(opts ...TextEditorOption) {
	for _, opt := range opts {
		opt(me)
	}
}

func NewTextEditor(path string, showDiff bool, settings *settings.EditorSettings) (*TextEditor, error) {
	ed := &TextEditor{
		filename:     path,
		highlighter:  NewHighlighter(path),
		state:        &gvcode.Editor{},
		wrapLine:     false,
		diffProvider: providers.NewVCSDiffProvider(),
	}

	ed.state.WithOptions(
		gvcode.WrapLine(false),
		gvcode.WithGutterGap(unit.Dp(24)),
		gvcode.WithCornerRadius(unit.Dp(4)),
		gvcode.WithGutter(providers.NewLineNumberProvider()),
		gvcode.WithGutter(ed.diffProvider),
	)

	ed.searchbar = &TextSearchBar{editor: ed.state}

	// Initialize overview ruler colors
	ed.overviewRuler.UseDefaultColors()
	ed.diffProvider.SetIndicatorWidth(unit.Dp(3))
	ed.hoverTips = newHoverTips(ed.state)
	if showDiff {
		ed.differ = NewGitDiff(ed.filename)
	}

	originalFile, err := os.OpenFile(path, os.O_RDWR, 0755)
	if err != nil {
		return nil, err
	}
	defer originalFile.Close()

	content, err := io.ReadAll(originalFile)
	if err != nil {
		return nil, err
	}

	// Apply language extension options registered for this file type.
	// Applied before SetText so that auto-detected tab style from file content
	// takes precedence over any tab options from extensions.
	for _, opt := range langExtRegistry.optionsFor(path) {
		opt(ed)
	}

	ed.state.SetText(string(content))
	ed.originalHash = calcDigest(content)
	ed.initial = content

	// For empty files, auto-detection returns defaults. Apply settings tab options
	// after SetText so they take effect.
	if len(content) == 0 {
		ed.state.WithOptions(
			gvcode.WithSoftTab(settings.UseSoftTab == "true"),
			gvcode.WithTabWidth(settings.TabSize),
		)
	}

	ed.autoSaver = NewAutoSaver(time.Second*time.Duration(settings.AutoSaveInterval), ed.save)

	ed.updateDiff()

	return ed, nil
}

// save writes the content to the file. It is called by the auto saver, mostly in another
// goroutine, so it must not access the state of the editor.
func (ed *TextEditor) save(content string) error {
	err := ed.writeFile([]byte(content))
	ed.setSaveErr(err)
	if err != nil {
		if ed.srv != nil {
			ed.srv.RefreshWindow() // show the error
		}
		return err
	}

	// On successful write, notify the LSP
	if ed.lspClient != nil {
		ed.lspClient.OnEditorSaved(ed.filename)
	}
	return nil
}

// writeFile overwrites the file, unless it was modified by another program.
func (ed *TextEditor) writeFile(newContent []byte) error {
	// Some file systems or file system watchers, like fswatch, might not
	// pick up changes if they are batched together or if the file is not
	// closed promptly after a write. For example, if you keep writing to
	// the file without closing it, some file system watchers may not report
	// the event until the file handle is closed or the write is flushed.
	file, err := os.OpenFile(ed.filename, os.O_RDWR, 0755)
	if err != nil {
		return err
	}
	defer file.Close()

	// detect changes before overwriting the file with editor buffer.
	content, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	if calcDigest(content) != ed.originalHash {
		return errors.New("cannot save file as it has been edited elsewhere")
	}

	if err := file.Truncate(0); err != nil {
		return err
	}
	written, err := file.WriteAt(newContent, 0)
	// Also after a partial write, so that the next save does not take it for a
	// modification by another program.
	ed.originalHash = calcDigest(newContent[:written])
	if ed.srv != nil {
		store := ed.srv.History()
		store.Go(func() {
			if err := store.Save(ed.filename, content, newContent); err != nil {
				log.Printf("keep a version of %s failed: %v", ed.filename, err)
			}
		})
	}
	return err
}

func calcDigest(content []byte) string {
	hasher := md5.New()
	hasher.Write(content)
	return hex.EncodeToString(hasher.Sum(nil))
}
