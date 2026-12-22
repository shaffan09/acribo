package editor

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"gioui.org/x/richtext"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gvcode"
	gvcolor "github.com/oligo/gvcode/color"
	"github.com/oligo/gvcode/textstyle/decoration"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/lsp"
	"looz.ws/typstify/utils"
	"looz.ws/typstify/widgets/menu"
)

const (
	// Links of the actions in the hover tip, followed by the index of the action.
	grammarLinkPrefix = "command:harper?"
	// Marks the start of further issues in the source of the hover tip. It is not displayed.
	grammarIssueMark = "\uE000"

	grammarDebounce = 300 * time.Millisecond
	// How long the mouse position is remembered to show the tip as soon as it is available.
	grammarHoverRetry = 5 * time.Second
	// How long to wait for the current text to be checked when quick fix is requested.
	quickFixTimeout = 3 * time.Second
)

var grammarColor, _ = gvcolor.Hex2Color("#f39c12")

// grammarVersion generates the versions of the text. They are unique among all
// editors, as a file may be opened more than once.
var grammarVersion atomic.Uint64

// GrammarService checks the grammar of documents. See lsp.GrammarService.
type GrammarService interface {
	Open(filePath string, version uint64, text string)
	Update(filePath string, version uint64, text string)
	Close(filePath string)
	Result(filePath string) *lsp.GrammarResult
	Details(ctx context.Context, filePath string, version uint64, issue lsp.GrammarIssue, offset int) ([]lsp.GrammarIssue, error)
	Run(filePath string, action lsp.GrammarAction)
	Status() (lsp.GrammarStatus, error)
}

// quickFix holds the problems at a position, and the actions to resolve them.
type quickFix struct {
	// version is the version of the text the offsets of the issues belong to.
	version uint64
	issues  []lsp.GrammarIssue
	err     error
}

// action returns the action with the index, counted across all issues.
func (fix *quickFix) action(index int) (lsp.GrammarIssue, lsp.GrammarAction, bool) {
	for _, issue := range fix.issues {
		if index >= 0 && index < len(issue.Actions) {
			return issue, issue.Actions[index], true
		}
		index -= len(issue.Actions)
	}
	return lsp.GrammarIssue{}, lsp.GrammarAction{}, false
}

// menuRequest is a request to show the quick fix menu.
type menuRequest struct {
	offset   int
	deadline time.Time
	// querying is set while the actions are being queried.
	querying bool
}

type menuResponse struct {
	request *menuRequest
	fix     *quickFix
}

// grammarHover is a position where the mouse rests.
type grammarHover struct {
	event gvcode.HoverEvent
	since time.Time
}

// grammarChecker is the state of grammar checking of an editor. If not noted
// otherwise, it is used by the UI goroutine only.
type grammarChecker struct {
	service GrammarService
	refresh func()

	tracker   grammarTracker
	sent      uint64 // the last version sent to the service
	debouncer utils.Debouncer
	syncDue   atomic.Bool

	received *lsp.GrammarResult // the last result of the service
	result   *lsp.GrammarResult // received, without the issues resolved since then
	issues   []trackedIssue     // the displayed issues of result

	hover        *grammarHover
	hoverFix     atomic.Pointer[quickFix]
	menuRequest  *menuRequest
	menuResponse atomic.Pointer[menuResponse]
	menu         *menu.ContextMenu
	menuActive   bool

	nextIssueBtn widget.Clickable
}

// SetupGrammar enables grammar checking if the file type is supported. refresh is
// called from other goroutines to request a new frame.
func (me *TextEditor) SetupGrammar(service GrammarService, refresh func()) {
	me.hoverTips.refresh = refresh
	if me.grammar != nil || service == nil || lsp.GrammarLanguageID(me.filename) == "" {
		return
	}

	g := &grammarChecker{
		service:   service,
		refresh:   refresh,
		debouncer: utils.Debouncer{Debounce: grammarDebounce},
		menu:      menu.NewContextMenu(),
	}
	me.grammar = g
	g.sent = grammarVersion.Add(1)
	g.tracker = newGrammarTracker(me.state.Text(), g.sent)
	service.Open(me.filename, g.sent, g.tracker.text)
}

func (me *TextEditor) closeGrammar() {
	if me.grammar != nil {
		me.grammar.debouncer.Stop()
		me.grammar.service.Close(me.filename)
	}
}

// grammarSource identifies the decorations of the issues.
func (me *TextEditor) grammarSource() string {
	return me.filename + "#grammar"
}

// onGrammarTextChanged has to be called after the text was changed.
func (me *TextEditor) onGrammarTextChanged() {
	g := me.grammar
	if g == nil || !g.tracker.update(me.state.Text()) {
		return
	}

	g.hover, g.menuRequest = nil, nil
	if me.hoverTips.Shows(grammarLinkPrefix) {
		me.hoverTips.drop()
	}
	me.locateGrammarIssues(false)
	g.debouncer.Run(func() {
		g.syncDue.Store(true)
		g.refresh()
	})
}

// syncGrammar sends the text to the service if it was changed.
func (me *TextEditor) syncGrammar() {
	g := me.grammar
	if g.sent != g.tracker.version {
		g.sent = g.tracker.version
		g.service.Update(me.filename, g.sent, g.tracker.text)
	}
}

// updateGrammar processes events and displays new results.
func (me *TextEditor) updateGrammar(gtx C) {
	g := me.grammar
	if g == nil {
		return
	}

	if g.syncDue.Swap(false) {
		me.syncGrammar()
	}

	if result := g.service.Result(me.filename); result != g.received && g.accepts(result) {
		g.received, g.result = result, result
		me.locateGrammarIssues(true)
		me.retryGrammarHover(gtx)
	}

	me.updateQuickFixMenu(gtx)

	active := g.menu.Update(gtx)
	if g.menuActive && !active {
		gtx.Execute(key.FocusCmd{Tag: me.state})
	}
	g.menuActive = active
}

// accepts reports whether the result belongs to a text of this editor. The file may be
// opened in another editor as well.
func (g *grammarChecker) accepts(result *lsp.GrammarResult) bool {
	if result == nil {
		return true
	}
	_, ok := g.tracker.since(result.Version)
	return ok
}

// locateGrammarIssues updates the positions of the issues, and displays them again if
// some of them have disappeared, or force is set.
func (me *TextEditor) locateGrammarIssues(force bool) {
	g := me.grammar
	count := len(g.issues)
	g.issues = g.tracker.locate(g.result)
	if !force && len(g.issues) == count {
		return // the editor has moved the decorations
	}

	me.state.ClearDecorations(me.grammarSource())
	var decos []decoration.Decoration
	var lines []int
	for _, issue := range g.issues {
		decos = append(decos, decoration.Decoration{
			Source:   me.grammarSource(),
			Start:    issue.start,
			End:      issue.end,
			Squiggle: &decoration.Squiggle{Color: grammarColor},
		})
		lines = append(lines, issue.checked.Line)
	}

	me.overviewRuler.UpdateGrammarMarkers(lines...)
	if len(decos) > 0 {
		if err := me.state.AddDecorations(decos...); err != nil {
			log.Println("Failed to add decorations for grammar issues: ", err)
		}
	}
}

// hideGrammarIssues removes issues that are being resolved, without waiting for the
// next result.
func (me *TextEditor) hideGrammarIssues(resolved func(lsp.GrammarIssue) bool) {
	g := me.grammar
	if g.result == nil {
		return
	}
	result := *g.result
	result.Issues = slices.DeleteFunc(slices.Clone(result.Issues), resolved)
	g.result = &result
	me.locateGrammarIssues(true)
}

// issueAt returns the issue at the rune offset, or nil if there is none.
func (g *grammarChecker) issueAt(offset int) *trackedIssue {
	var found *trackedIssue
	for i := range g.issues {
		issue := &g.issues[i]
		if issue.start > offset || issue.end < offset {
			continue
		}
		found = issue
		// Prefer the second one if the offset is between two adjacent issues.
		if offset < issue.end {
			break
		}
	}
	return found
}

// queryFix returns a function to query the actions for an issue. The function can be
// called from any goroutine.
func (g *grammarChecker) queryFix(filename string, issue trackedIssue, offset int) func() *quickFix {
	service, version := g.service, g.result.Version
	checkedOffset := issue.checked.Start + offset - issue.start

	return func() *quickFix {
		fix := &quickFix{version: version}
		fix.issues, fix.err = service.Details(context.Background(), filename, version, issue.checked, checkedOffset)
		if fix.err != nil && !errors.Is(fix.err, lsp.ErrGrammarStale) {
			log.Printf("query grammar actions failed: %v", fix.err)
		}
		return fix
	}
}

// onHover shows a tip for the position where the mouse rests.
func (me *TextEditor) onHover(gtx C, evt gvcode.HoverEvent) {
	if me.grammar != nil {
		me.grammar.hover = nil
		if !evt.IsCancel {
			me.grammar.hover = &grammarHover{event: evt, since: gtx.Now}
		}
	}
	me.hoverTips.OnHover(evt, me.queryDiagnosticsOnHover, me.grammarHoverAt(evt.Pos), me.queryDocOnHover)
}

// retryGrammarHover shows the tip if the mouse is already resting on a new issue.
func (me *TextEditor) retryGrammarHover(gtx C) {
	hover := me.grammar.hover
	if hover == nil || gtx.Now.Sub(hover.since) > grammarHoverRetry || me.hoverTips.Shows(grammarLinkPrefix) {
		return
	}
	if me.grammar.issueAt(hover.event.Pos.Runes) != nil {
		me.onHover(gtx, hover.event)
	}
}

// grammarHoverAt returns the callback that builds the tip for the issue at pos. The
// callback runs in a background goroutine, so everything that needs the editor is
// read here, on the UI goroutine.
func (me *TextEditor) grammarHoverAt(pos gvcode.Position) OnHoverAt {
	none := func(gvcode.Position) (string, f32.Point) { return "", f32.Point{} }

	g := me.grammar
	if g == nil {
		return none
	}
	issue := g.issueAt(pos.Runes)
	if issue == nil {
		return none
	}

	query := g.queryFix(me.filename, *issue, pos.Runes)
	readOnly := me.state.ReadOnly()
	// The issue may not start at the hovered line.
	pixelPos := f32.Point{}
	if col := pos.Column - (pos.Runes - issue.start); col >= 0 {
		_, pixelPos = me.state.ConvertPos(pos.Line, col)
	}

	return func(gvcode.Position) (string, f32.Point) {
		fix := query()
		if fix.err != nil {
			// The hover is repeated when the text has been checked.
			return "", f32.Point{}
		}
		g.hoverFix.Store(fix)
		return grammarTip(fix, readOnly), pixelPos
	}
}

// grammarTip renders the issues and their actions in markdown.
func grammarTip(fix *quickFix, readOnly bool) string {
	var parts []string
	index := 0
	for i, issue := range fix.issues {
		var removes, replaces, others []string
		for _, action := range issue.Actions {
			link := fmt.Sprintf("[%s](%s%d)", escapeMarkdown(actionTitle(issue, action)), grammarLinkPrefix, index)
			index++
			switch {
			case action.Kind != lsp.GrammarReplace:
				others = append(others, link)
			case readOnly:
			case isRemoval(issue, action):
				removes = append(removes, link)
			default:
				replaces = append(replaces, "- "+link)
			}
		}

		message := issue.Message
		if i > 0 {
			message = grammarIssueMark + message
		}
		parts = append(parts, message)
		if len(removes) > 0 {
			parts = append(parts, strings.Join(removes, " · "))
		}
		if len(replaces) > 0 {
			parts = append(parts, i18n.Translate("Replace with:"), strings.Join(replaces, "\n"))
		}
		if len(others) > 0 {
			parts = append(parts, strings.Join(others, " · "))
		}
	}
	return strings.Join(parts, "\n\n")
}

func escapeMarkdown(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if strings.ContainsRune("\\`*_{}[]()<>#+-.!|&~$", r) {
			sb.WriteByte('\\')
		}
		if r == '\n' {
			r = ' '
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

var markdownEscapeRe = regexp.MustCompile(`\\([[:punct:]])`)

// formatGrammarTip fixes what the markdown renderer does not support. It removes the
// backslashes added by escapeMarkdown, and the blank lines around the replacements. If
// there are several issues, only they are separated by blank lines. content is the
// source of the spans.
func formatGrammarTip(content string, spans []richtext.SpanStyle) {
	if !strings.Contains(content, grammarLinkPrefix) {
		return
	}

	for i := range spans {
		if spans[i].Interactive {
			content := markdownEscapeRe.ReplaceAllString(spans[i].Content, "$1")
			// A line break in a link is displayed as an additional blank line.
			if trimmed := strings.TrimSuffix(content, "\n"); trimmed != content && i+1 < len(spans) {
				content = trimmed
				spans[i+1].Content = "\n" + spans[i+1].Content
			}
			spans[i].Content = content
		} else if i > 0 && spans[i].Content == " • " && spans[i-1].Content == "\n\n" {
			spans[i-1].Content = "\n"
		}
	}

	if !strings.Contains(content, grammarIssueMark) {
		return
	}
	for i := range spans {
		if text, ok := strings.CutPrefix(spans[i].Content, grammarIssueMark); ok {
			spans[i].Content = text
		} else if spans[i].Content == "\n\n" && i+1 < len(spans) && !strings.HasPrefix(spans[i+1].Content, grammarIssueMark) {
			spans[i].Content = "\n"
		}
	}
}

// isRemoval reports whether the replacement only removes text. Such actions are not
// listed under the "Replace with" heading.
func isRemoval(issue lsp.GrammarIssue, action lsp.GrammarAction) bool {
	return action.NewText == "" || removesDuplicate(issue, action)
}

// removesDuplicate reports whether the issue is a repeated word, like "the the", and
// the action keeps one of them.
func removesDuplicate(issue lsp.GrammarIssue, action lsp.GrammarAction) bool {
	words := strings.Fields(issue.Text)
	return len(words) > 1 && !slices.ContainsFunc(words, func(word string) bool {
		return !strings.EqualFold(word, action.NewText)
	})
}

func actionTitle(issue lsp.GrammarIssue, action lsp.GrammarAction) string {
	switch action.Kind {
	case lsp.GrammarReplace:
		if action.NewText == "" {
			return i18n.Translate("Remove “%s”", issue.Text)
		}
		if removesDuplicate(issue, action) {
			return i18n.Translate("Remove duplicate word")
		}
		return "“" + action.NewText + "”"
	case lsp.GrammarIgnore:
		return i18n.Translate("Ignore")
	case lsp.GrammarAddToUserDict:
		return i18n.Translate("Add to user dictionary")
	case lsp.GrammarAddToWorkspaceDict:
		return i18n.Translate("Add to project dictionary")
	case lsp.GrammarAddToFileDict:
		return i18n.Translate("Add to file dictionary")
	default:
		return ""
	}
}

// onGrammarLink runs the action clicked in the hover tip.
func (me *TextEditor) onGrammarLink(gtx C, link string) {
	me.hoverTips.Clear(gtx)
	g := me.grammar
	if g == nil {
		return
	}
	g.hover = nil

	index, err := strconv.Atoi(strings.TrimPrefix(link, grammarLinkPrefix))
	fix := g.hoverFix.Load()
	if err != nil || fix == nil {
		return
	}
	if issue, action, ok := fix.action(index); ok {
		me.applyGrammarAction(fix, issue, action)
	}
	gtx.Execute(key.FocusCmd{Tag: me.state})
}

// applyGrammarAction reports whether the action is applied. It is not if the text of
// the issue has been changed in the meantime.
func (me *TextEditor) applyGrammarAction(fix *quickFix, issue lsp.GrammarIssue, action lsp.GrammarAction) bool {
	g := me.grammar
	edits, ok := g.tracker.since(fix.version)
	if !ok {
		return false
	}

	switch action.Kind {
	case lsp.GrammarReplace:
	case lsp.GrammarIgnore:
		if len(edits) > 0 {
			return false // Harper would ignore something else
		}
		g.service.Run(me.filename, action)
		me.hideGrammarIssues(func(i lsp.GrammarIssue) bool { return i.Start == issue.Start && i.End == issue.End })
		return true
	default:
		g.service.Run(me.filename, action)
		me.hideGrammarIssues(func(i lsp.GrammarIssue) bool { return i.Text == issue.Text })
		return true
	}

	start, end, ok := rebase(edits, issue.Start, issue.End)
	if !ok || me.state.ReadOnly() || me.state.ReadTextBetween(start, end) != issue.Text {
		return false
	}
	me.state.ReplaceAll([]gvcode.TextRange{{Start: start, End: end}}, action.NewText)
	caret := start + len([]rune(action.NewText))
	me.state.SetCaret(caret, caret)

	// Update the issues right away, there is no need to wait for more input.
	g.tracker.replace(me.state.Text(), start, end)
	me.locateGrammarIssues(true)
	me.syncGrammar()
	return true
}

// ShowQuickFix shows a menu to resolve the issues at the rune offset.
func (me *TextEditor) ShowQuickFix(offset int) {
	g := me.grammar
	if g == nil {
		return
	}
	g.menuRequest = &menuRequest{offset: offset, deadline: time.Now().Add(quickFixTimeout)}
	g.refresh()
}

// updateQuickFixMenu opens the requested menu as soon as its content is available.
func (me *TextEditor) updateQuickFixMenu(gtx C) {
	g := me.grammar
	request := g.menuRequest
	if response := g.menuResponse.Swap(nil); response != nil && response.request == request && request != nil {
		if !errors.Is(response.fix.err, lsp.ErrGrammarStale) {
			me.openQuickFixMenu(gtx, request.offset, response.fix)
			return
		}
		request.querying = false
	}
	if request == nil || request.querying {
		return
	}

	expired := time.Now().After(request.deadline)
	if issue := g.issueAt(request.offset); issue != nil && !expired {
		request.querying = true
		query := g.queryFix(me.filename, *issue, request.offset)
		go func() {
			fix := query()
			if errors.Is(fix.err, lsp.ErrGrammarStale) {
				time.Sleep(20 * time.Millisecond) // a check is in progress, try again
			}
			g.menuResponse.Store(&menuResponse{request: request, fix: fix})
			g.refresh()
		}()
		return
	}

	fix := &quickFix{}
	if status, err := g.service.Status(); status != lsp.GrammarReady && status != lsp.GrammarStarting {
		fix.err = err
		if err == nil {
			fix.err = errors.New(i18n.Translate("Grammar checker is not running"))
		}
	} else if expired {
		fix.err = lsp.ErrGrammarStale
	} else if g.received == nil || g.received.Version != g.tracker.version {
		me.syncGrammar()
		gtx.Execute(op.InvalidateCmd{At: request.deadline.Add(time.Millisecond)})
		return // wait for the result
	}
	me.openQuickFixMenu(gtx, request.offset, fix)
}

func (me *TextEditor) openQuickFixMenu(gtx C, offset int, fix *quickFix) {
	g := me.grammar
	g.menuRequest, g.hover = nil, nil

	var options []menu.MenuOption
	for _, issue := range fix.issues {
		// Tell the issues apart if there is more than one.
		var indent unit.Dp
		if len(fix.issues) > 1 {
			indent = unit.Dp(12)
		}

		var removes, replaces, others []menu.MenuOption
		for _, action := range issue.Actions {
			onClicked := func() { me.applyGrammarAction(fix, issue, action) }
			title := actionTitle(issue, action)
			switch {
			case action.Kind != lsp.GrammarReplace:
				others = append(others, quickFixOption(title, indent, onClicked))
			case me.state.ReadOnly():
			case isRemoval(issue, action):
				removes = append(removes, quickFixOption(title, indent, onClicked))
			default:
				replaces = append(replaces, quickFixOption(title, indent+unit.Dp(12), onClicked))
			}
		}
		if len(removes)+len(replaces)+len(others) == 0 {
			continue
		}

		if len(fix.issues) > 1 {
			options = append(options, quickFixOption(strings.ReplaceAll(issue.Message, "`", ""), 0, nil))
		}
		options = append(options, removes...)
		if len(replaces) > 0 {
			options = append(options, quickFixOption(i18n.Translate("Replace with:"), indent, nil))
			options = append(options, replaces...)
		}
		options = append(options, others...)
	}
	if len(options) == 0 {
		title := i18n.Translate("No quick fixes available")
		if fix.err != nil {
			title = fix.err.Error()
			if errors.Is(fix.err, lsp.ErrGrammarStale) {
				title = i18n.Translate("The text has not been checked yet, please try again")
			}
		}
		options = append(options, quickFixOption(title, 0, func() {}))
	}

	if issue := g.issueAt(offset); issue != nil {
		offset = issue.start
	}
	pos := me.state.TextView().RuneCoords(offset)
	pos.X += float32(me.state.GutterWidth())
	pos.Y += float32(gtx.Dp(6)) // the position is at the baseline
	me.hoverTips.Clear(gtx)
	// The options must be in a single group, the menu does not support keyboard
	// navigation across dividers.
	g.menu.Show(pos, [][]menu.MenuOption{options})
}

// quickFixOption returns a heading if onClicked is nil.
func quickFixOption(title string, indent unit.Dp, onClicked func()) menu.MenuOption {
	option := menu.MenuOption{
		Layout: func(gtx C, th *theme.Theme) D {
			return layout.Inset{Left: indent}.Layout(gtx, func(gtx C) D {
				label := material.Label(th.Theme, th.TextSize, title)
				label.MaxLines = 1
				return label.Layout(gtx)
			})
		},
	}
	if onClicked != nil {
		option.OnClicked = func(gtx C) error {
			onClicked()
			return nil
		}
	}
	return option
}

func (me *TextEditor) layoutQuickFixMenu(gtx C, th *theme.Theme, size image.Point) {
	if me.grammar != nil {
		gtx.Constraints = layout.Exact(size)
		me.grammar.menu.Layout(gtx, th)
	}
}

// offsetAt returns the rune offset at the position in the editor, or the offset of the
// caret if there is no text.
func (me *TextEditor) offsetAt(pos f32.Point) int {
	pos.X -= float32(me.state.GutterWidth())
	pos.Y -= float32(me.searchbarHeight)
	if _, _, offset := me.state.TextView().QueryPos(pos.Round()); offset >= 0 {
		return offset
	}
	offset, _ := me.state.Selection()
	return offset
}

// layoutGrammarStatus shows the number of issues. Clicking it moves to the next one.
func (me *TextEditor) layoutGrammarStatus(gtx C, th *theme.Theme) D {
	g := me.grammar
	if g == nil {
		return D{}
	}

	if g.nextIssueBtn.Clicked(gtx) {
		me.gotoNextIssue(gtx)
	}

	text, textColor, clickable := g.statusText(th.Fg)
	if text == "" {
		return D{}
	}

	return layout.Inset{Right: unit.Dp(12)}.Layout(gtx, func(gtx C) D {
		label := material.Label(th.Theme, th.TextSize*0.9, text)
		label.Color = textColor
		if !clickable {
			return label.Layout(gtx)
		}
		return material.Clickable(gtx, &g.nextIssueBtn, func(gtx C) D {
			return layout.UniformInset(unit.Dp(1)).Layout(gtx, label.Layout)
		})
	})
}

func (g *grammarChecker) statusText(fg color.NRGBA) (text string, textColor color.NRGBA, clickable bool) {
	if status, _ := g.service.Status(); status == lsp.GrammarFailed {
		return i18n.Translate("Grammar checker failed"), fg, false
	}

	switch {
	case g.result != nil && g.result.TooLarge:
		return i18n.Translate("Too large for grammar check"), fg, false
	case len(g.issues) == 0:
		return "", fg, false
	case len(g.issues) == 1:
		return i18n.Translate("1 writing issue"), grammarColor.NRGBA(), true
	default:
		return i18n.Translate("%d writing issues", len(g.issues)), grammarColor.NRGBA(), true
	}
}

func (me *TextEditor) gotoNextIssue(gtx C) {
	g := me.grammar
	if len(g.issues) == 0 {
		return
	}

	caret, _ := me.state.Selection()
	next := g.issues[0]
	for _, issue := range g.issues {
		if issue.start > caret {
			next = issue
			break
		}
	}
	me.state.SetCaret(next.start, next.start)
	gtx.Execute(key.FocusCmd{Tag: me.state})
}
