package lsp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/exp/jsonrpc2"
	"looz.ws/typstify/lsp/protocol"
	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/utils"
)

const (
	// maxGrammarFileSize is the max size in bytes of the documents to check.
	// It is also sent to Harper, which skips larger files silently. Checking a document of
	// this size takes one or two seconds.
	maxGrammarFileSize = 500_000

	grammarConnectTimeout = 15 * time.Second
	grammarRequestTimeout = 5 * time.Second
	// How many positions of an issue are queried for details.
	maxGrammarQueries = 4
	// How long to wait for the result of a check before giving up on it.
	grammarCheckTimeout = 30 * time.Second
	// How long to wait for the diagnostics after a command has finished.
	grammarCommandGrace = 2 * time.Second
	// A server that crashed is restarted only if it has been running for a while,
	// so that a broken server does not end up in a restart loop.
	grammarMinUptime = 10 * time.Second
)

// ErrGrammarStale is returned when the text has changed since it was checked.
var ErrGrammarStale = errors.New("the text has changed since the last grammar check")

// GrammarStatus is the state of the grammar checker.
type GrammarStatus int

const (
	GrammarStopped GrammarStatus = iota
	GrammarDisabled
	GrammarNotInstalled
	GrammarStarting
	GrammarReady
	GrammarFailed
)

// GrammarIssue is a spelling or grammar issue. Start and End are rune offsets.
type GrammarIssue struct {
	Start, End int
	Line       int // zero based line index of Start.
	Message    string
	Text       string // the text the issue refers to
	// Actions resolve the issue. They are only set by GrammarService.Details.
	Actions []GrammarAction
}

// GrammarResult is the result of checking a document.
type GrammarResult struct {
	// Version is the version of the text passed to Update.
	Version uint64
	Issues  []GrammarIssue
	// TooLarge is set if the document is not checked because of its size.
	TooLarge bool
}

type GrammarActionKind int

const (
	GrammarReplace GrammarActionKind = iota
	GrammarIgnore
	GrammarAddToUserDict
	GrammarAddToWorkspaceDict
	GrammarAddToFileDict
)

var grammarCommands = map[string]GrammarActionKind{
	"HarperIgnoreLint":    GrammarIgnore,
	"HarperAddToUserDict": GrammarAddToUserDict,
	"HarperAddToWSDict":   GrammarAddToWorkspaceDict,
	"HarperAddToFileDict": GrammarAddToFileDict,
}

// GrammarAction resolves a GrammarIssue. A GrammarReplace action should be applied
// by the editor, the others by GrammarService.Run.
type GrammarAction struct {
	Kind    GrammarActionKind
	NewText string // replacement of the text of the issue, for GrammarReplace.

	commands []grammarCommand
}

// grammarCommand is a command executed by Harper.
type grammarCommand struct {
	name string
	args []json.RawMessage
}

// GrammarLanguageID returns the language ID of the file, or an empty string
// if grammar checking does not support the file type.
func GrammarLanguageID(filePath string) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".typ":
		return "typst"
	case ".md", ".markdown":
		return "markdown"
	case ".txt":
		return "plaintext"
	default:
		return ""
	}
}

// GrammarService checks spelling and grammar of the open documents using Harper.
// It outlives the Harper process, which is restarted when the workspace or settings
// change, so editors can keep a reference to it.
//
// Harper does not tell which version of a document its diagnostics belong to, and
// it handles notifications concurrently. So for each document at most one operation
// is sent at a time, and the next one is held back until the diagnostics arrived.
type GrammarService struct {
	// onChange is called when the status or a result has changed.
	onChange func()
	// buildCmd returns the command to start Harper, or nil if it is not installed.
	buildCmd func(customPath string) *utils.CmdBuilder

	// restartMu serializes starting and stopping the server.
	restartMu sync.Mutex

	mu        sync.Mutex
	status    GrammarStatus
	err       error
	workspace string
	config    grammarConfig
	session   *grammarSession
	docs      map[string]*grammarDoc
	// cancelStart aborts starting the server, if it is in progress.
	cancelStart context.CancelFunc

	install       InstallState
	cancelInstall context.CancelFunc
	// installHarper installs the executable.
	installHarper func(ctx context.Context, onProgress func(ratio float32)) error
}

// InstallState is the progress of installing Harper.
type InstallState struct {
	Running  bool
	Progress float32 // 0 to 1
	Err      error   // why the last installation has failed
}

type grammarConfig struct {
	enabled          bool
	customPath       string
	dialect          string
	spellCheck       bool
	onlyCheckEnglish bool
}

// grammarSession is a running Harper process.
type grammarSession struct {
	client  *Client
	conn    *jsonrpc2.Connection
	readyAt time.Time
	wake    chan struct{}
	done    chan struct{}
}

type grammarText struct {
	version uint64
	text    string
}

type grammarDoc struct {
	path string
	uri  protocol.DocumentURI
	lang string
	// refs counts the editors of the document. The document is closed if there is none.
	refs int

	latest   grammarText
	commands []grammarCommand

	// opened, dirty, sent and op are related to the current session.
	opened     bool
	dirty      bool // latest is not sent yet
	sent       *grammarText
	lspVersion int32
	op         *grammarOp // the operation in progress

	result *GrammarResult
}

// grammarOp is an operation which makes Harper publish diagnostics exactly once.
type grammarOp struct {
	isCommand bool
	published bool
	replied   bool
	timer     *time.Timer
}

func NewGrammarService(onChange func()) *GrammarService {
	return &GrammarService{
		onChange: onChange,
		buildCmd: harperCmdBuilder,
		docs:     make(map[string]*grammarDoc),

		installHarper: InstallHarper,
	}
}

func newGrammarConfig(st *settings.GrammarSettings) grammarConfig {
	return grammarConfig{
		enabled:          st.Enabled == "true",
		customPath:       st.HarperPath,
		dialect:          st.Dialect,
		spellCheck:       st.SpellCheck == "true",
		onlyCheckEnglish: st.OnlyCheckEnglish == "true",
	}
}

// lspConfig builds the answer to the workspace/configuration request.
func (c grammarConfig) lspConfig() map[string]any {
	return map[string]any{
		"harper-ls": map[string]any{
			"dialect":            c.dialect,
			"isolateEnglish":     c.onlyCheckEnglish,
			"diagnosticSeverity": "information",
			"maxFileLength":      maxGrammarFileSize,
			"linters": map[string]any{
				"SpellCheck": c.spellCheck,
			},
		},
	}
}

// Start starts Harper for the workspace in background, or restarts it if the
// workspace or the settings have changed.
func (g *GrammarService) Start(workspace string, st *settings.GrammarSettings) {
	config := newGrammarConfig(st)

	g.mu.Lock()
	running := g.status == GrammarReady || g.status == GrammarStarting
	unchanged := running && g.workspace == workspace && g.config == config
	g.workspace, g.config = workspace, config
	if !unchanged && g.cancelStart != nil {
		g.cancelStart()
	}
	g.mu.Unlock()

	if !unchanged {
		go g.restart()
	}
}

// Configure applies the changed settings to the current workspace.
func (g *GrammarService) Configure(st *settings.GrammarSettings) {
	g.mu.Lock()
	workspace := g.workspace
	g.mu.Unlock()

	if workspace != "" {
		g.Start(workspace, st)
	}
}

// Stop stops Harper.
func (g *GrammarService) Stop() {
	g.mu.Lock()
	g.workspace = ""
	if g.cancelStart != nil {
		g.cancelStart()
	}
	g.mu.Unlock()

	g.restartMu.Lock()
	defer g.restartMu.Unlock()
	g.stopSession(GrammarStopped, nil)
}

// Install downloads and installs Harper in background, and starts it afterwards.
func (g *GrammarService) Install() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.install.Running {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	g.install = InstallState{Running: true}
	g.cancelInstall = cancel

	go func() {
		defer cancel()
		err := g.installHarper(ctx, func(ratio float32) {
			g.mu.Lock()
			g.install.Progress = ratio
			g.mu.Unlock()
			g.notifyChange()
		})
		if errors.Is(err, context.Canceled) {
			err = nil
		} else if err != nil {
			slog.Error("install Harper failed", "error", err)
		}

		g.mu.Lock()
		g.install = InstallState{Err: err}
		start := err == nil && g.status != GrammarReady && g.workspace != ""
		g.mu.Unlock()

		g.notifyChange()
		if start {
			g.restart()
		}
	}()
}

// CancelInstall aborts the installation.
func (g *GrammarService) CancelInstall() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancelInstall != nil {
		g.cancelInstall()
	}
}

// InstallState returns the progress of the installation.
func (g *GrammarService) InstallState() InstallState {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.install
}

// Status returns the state of the grammar checker, and the reason if it has failed.
func (g *GrammarService) Status() (GrammarStatus, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.status, g.err
}

// Refresh requests a new frame of the UI.
func (g *GrammarService) Refresh() { g.notifyChange() }

func (g *GrammarService) notifyChange() {
	if g.onChange != nil {
		g.onChange()
	}
}

// stopSession detaches and stops the current session, and sets the new status.
func (g *GrammarService) stopSession(status GrammarStatus, err error) {
	g.mu.Lock()
	session := g.session
	g.session = nil
	g.status, g.err = status, err
	for path, doc := range g.docs {
		doc.finishOp()
		doc.opened, doc.sent, doc.result = false, nil, nil
		doc.commands = nil
		if doc.refs <= 0 {
			delete(g.docs, path)
			continue
		}
		g.update(doc, doc.latest.version, doc.latest.text)
	}
	g.mu.Unlock()

	// Must not hold the lock here, closing waits for the running handlers.
	if session != nil {
		close(session.done)
		session.client.Stop()
	}
	g.notifyChange()
}

func (g *GrammarService) restart() {
	g.restartMu.Lock()
	defer g.restartMu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	g.mu.Lock()
	workspace, config := g.workspace, g.config
	g.cancelStart = cancel
	g.mu.Unlock()

	if workspace == "" {
		g.stopSession(GrammarStopped, nil)
		return
	}
	if !config.enabled {
		g.stopSession(GrammarDisabled, nil)
		return
	}

	cmd := g.buildCmd(config.customPath)
	if cmd == nil {
		g.stopSession(GrammarNotInstalled, nil)
		return
	}

	g.stopSession(GrammarStarting, nil)

	session, err := g.startSession(ctx, workspace, config, cmd)
	if ctx.Err() != nil {
		// Stopped or restarted in the meantime.
		if err == nil {
			session.client.Stop()
		}
		g.stopSession(GrammarStopped, nil)
		return
	}
	if err != nil {
		slog.Error("start Harper failed", "error", err)
		g.stopSession(GrammarFailed, err)
		return
	}

	g.mu.Lock()
	g.session = session
	g.status = GrammarReady
	g.mu.Unlock()

	go g.sendLoop(session)
	session.wakeUp()
	g.notifyChange()
}

func (g *GrammarService) startSession(ctx context.Context, workspace string, config grammarConfig, cmd *utils.CmdBuilder) (*grammarSession, error) {
	client := newClient(newServer(workspace, serverSpec{
		name: "Harper",
		cmd:  cmd,
		args: []string{"--stdio"},
	}))
	session := &grammarSession{
		client: client,
		wake:   make(chan struct{}, 1),
		done:   make(chan struct{}),
	}

	answer := config.lspConfig()
	client.connectTimeout = grammarConnectTimeout
	client.configuration = func(protocol.ConfigurationItem) any { return answer }
	client.onDiagnostics = func(params protocol.PublishDiagnosticsParams) { g.onPublished(session, params) }
	client.onDisconnected = func() { g.onDisconnected(session) }

	if err := client.server.Start(context.Background()); err != nil {
		return nil, err
	}
	// Logs have to be consumed, otherwise Harper blocks when the pipe is full.
	client.SetServreLogStreamer(io.Discard)

	if err := client.connectServer(ctx, nil); err != nil {
		client.Stop()
		return nil, err
	}

	client.mu.Lock()
	session.conn = client.jsonConn
	client.mu.Unlock()
	if session.conn == nil {
		client.Stop()
		return nil, errors.New("connection to Harper is lost")
	}
	session.readyAt = time.Now()
	return session, nil
}

// onDisconnected is called when Harper has exited, or its connection is closed.
func (g *GrammarService) onDisconnected(session *grammarSession) {
	g.mu.Lock()
	unexpected := g.session == session
	g.mu.Unlock()
	if !unexpected {
		return
	}

	// Run in a new goroutine as stopping the client waits for the connection.
	go func() {
		g.restartMu.Lock()
		g.mu.Lock()
		unexpected := g.session == session
		g.mu.Unlock()
		if unexpected {
			slog.Error("Harper has stopped unexpectedly")
			g.stopSession(GrammarFailed, errors.New("Harper has stopped unexpectedly"))
		}
		g.restartMu.Unlock()

		if unexpected && time.Since(session.readyAt) >= grammarMinUptime {
			g.restart()
		}
	}()
}

// Open registers a document. Each call must be paired with a call to Close.
func (g *GrammarService) Open(filePath string, version uint64, text string) {
	lang := GrammarLanguageID(filePath)
	if lang == "" {
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	doc := g.docs[filePath]
	if doc == nil {
		doc = &grammarDoc{path: filePath, uri: protocol.URIFromPath(filePath), lang: lang}
		g.docs[filePath] = doc
	}
	doc.refs++
	g.update(doc, version, text)
}

// Update sets the current text of the document. The version identifies the text in
// the result, and must be different for every text of the document.
func (g *GrammarService) Update(filePath string, version uint64, text string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if doc := g.docs[filePath]; doc != nil {
		g.update(doc, version, text)
	}
}

func (g *GrammarService) update(doc *grammarDoc, version uint64, text string) {
	doc.latest = grammarText{version: version, text: text}
	if len(text) > maxGrammarFileSize {
		doc.dirty = false
		doc.result = &GrammarResult{Version: version, TooLarge: true}
		return
	}
	doc.dirty = true
	g.wakeUp()
}

// Close unregisters a document.
func (g *GrammarService) Close(filePath string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	doc := g.docs[filePath]
	if doc == nil {
		return
	}
	doc.refs--
	if doc.refs <= 0 && g.session == nil {
		delete(g.docs, filePath)
		return
	}
	g.wakeUp()
}

// Result returns the latest result of the document, or nil if there is none.
// The result must not be modified.
func (g *GrammarService) Result(filePath string) *GrammarResult {
	g.mu.Lock()
	defer g.mu.Unlock()

	if doc := g.docs[filePath]; doc != nil {
		return doc.result
	}
	return nil
}

// Details returns the problems at an issue, together with the actions to resolve them.
// Harper reports only one of several overlapping problems, the others are part of the
// details. The version is the version of the result the issue belongs to. offset is a
// position in the issue, problems there are preferred to equal ones elsewhere.
func (g *GrammarService) Details(ctx context.Context, filePath string, version uint64, issue GrammarIssue, offset int) ([]GrammarIssue, error) {
	g.mu.Lock()
	session, doc := g.session, g.docs[filePath]
	if session == nil || doc == nil {
		g.mu.Unlock()
		return nil, errors.New("grammar checker is not ready")
	}
	if doc.op != nil || doc.sent == nil || doc.sent.version != version {
		g.mu.Unlock()
		return nil, ErrGrammarStale
	}
	text, uri := doc.sent.text, doc.uri
	g.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, grammarRequestTimeout)
	defer cancel()

	index := newTextIndex(text)
	var found []GrammarIssue
	for _, position := range detailPositions(index.runes, issue, offset) {
		// Harper returns the actions of all problems at the start of the range.
		pos := index.harperPosition(position)
		params := &protocol.CodeActionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri},
			Range:        protocol.Range{Start: pos, End: pos},
			Context:      protocol.CodeActionContext{Diagnostics: []protocol.Diagnostic{}},
		}
		var raw []json.RawMessage
		if err := session.conn.Call(ctx, protocol.RPCMethodCodeAction, params).Await(ctx, &raw); err != nil {
			return nil, err
		}
		found = append(found, parseGrammarIssues(raw, index)...)
	}

	return mergeGrammarIssues(issue, found), nil
}

// detailPositions returns the positions to query: offset, and one for each other word
// of the issue.
func detailPositions(runes []rune, issue GrammarIssue, offset int) []int {
	end := min(issue.End, len(runes))
	offset = max(min(offset, end-1), issue.Start)

	seen := make(map[string]bool)
	positions := []int{offset}
	add := func(start, stop int) {
		word := string(runes[start:stop])
		if start <= offset && offset < stop {
			seen[word] = true
		} else if !seen[word] && len(positions) < maxGrammarQueries {
			seen[word] = true
			positions = append(positions, start)
		}
	}
	// The word at the offset comes first, so that it is seen before the others.
	for _, atOffset := range []bool{true, false} {
		for i := issue.Start; i < end; i++ {
			if unicode.IsSpace(runes[i]) {
				continue
			}
			start := i
			for i < end && !unicode.IsSpace(runes[i]) {
				i++
			}
			if atOffset == (start <= offset && offset < i) {
				add(start, i)
			}
		}
	}
	return positions
}

// Run executes an action other than GrammarReplace. The document is checked again
// afterwards.
func (g *GrammarService) Run(filePath string, action GrammarAction) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if doc := g.docs[filePath]; doc != nil && g.session != nil && len(action.commands) > 0 {
		doc.commands = append(doc.commands, action.commands...)
		g.wakeUp()
	}
}

func (g *GrammarService) wakeUp() {
	if g.session != nil {
		g.session.wakeUp()
	}
}

func (s *grammarSession) wakeUp() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// sendLoop sends the pending operations of all documents, until the session is stopped.
// Writing to Harper may block, so it must not be done by the callers of the service.
func (g *GrammarService) sendLoop(session *grammarSession) {
	for {
		select {
		case <-session.done:
			return
		case <-session.wake:
		}

		for {
			send := g.nextOp(session)
			if send == nil {
				break
			}
			if err := send(); err != nil {
				slog.Error("send message to Harper failed", "error", err)
			}
		}
	}
}

// nextOp starts the next pending operation and returns the function to send it.
func (g *GrammarService) nextOp(session *grammarSession) func() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.session != session {
		return nil
	}

	ctx := context.Background()
	for path, doc := range g.docs {
		if doc.op != nil {
			continue
		}

		if doc.refs <= 0 {
			if !doc.opened {
				delete(g.docs, path)
				continue
			}
			doc.opened, doc.sent = false, nil
			g.beginOp(session, doc, false)
			params := &protocol.DidCloseTextDocumentParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: doc.uri},
			}
			return func() error {
				return session.conn.Notify(ctx, protocol.RPCMethodDidClose, params)
			}
		}

		if len(doc.commands) > 0 && doc.opened {
			command := doc.commands[0]
			doc.commands = doc.commands[1:]
			op := g.beginOp(session, doc, true)
			// Harper checks the content of the file on disk after changing a
			// dictionary, so the current text has to be sent again.
			doc.dirty = len(doc.latest.text) <= maxGrammarFileSize
			return func() error {
				go g.runCommand(session, doc, op, command)
				return nil
			}
		}

		if !doc.dirty {
			continue
		}

		doc.dirty = false
		sent := doc.latest
		doc.sent = &sent
		doc.lspVersion++
		g.beginOp(session, doc, false)

		if !doc.opened {
			doc.opened = true
			params := &protocol.DidOpenTextDocumentParams{
				TextDocument: protocol.TextDocumentItem{
					URI:        doc.uri,
					LanguageID: protocol.LanguageKind(doc.lang),
					Version:    doc.lspVersion,
					Text:       sent.text,
				},
			}
			return func() error {
				return session.conn.Notify(ctx, protocol.RPCMethodDidOpen, params)
			}
		}

		params := &protocol.DidChangeTextDocumentParams{
			TextDocument: protocol.VersionedTextDocumentIdentifier{
				TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: doc.uri},
				Version:                doc.lspVersion,
			},
			ContentChanges: []protocol.TextDocumentContentChangeEvent{{Text: sent.text}},
		}
		return func() error {
			return session.conn.Notify(ctx, protocol.RPCMethodDidChange, params)
		}
	}

	return nil
}

func (g *GrammarService) runCommand(session *grammarSession, doc *grammarDoc, op *grammarOp, command grammarCommand) {
	ctx, cancel := context.WithTimeout(context.Background(), grammarCheckTimeout)
	defer cancel()

	params := &protocol.ExecuteCommandParams{Command: command.name, Arguments: command.args}
	err := session.conn.Call(ctx, protocol.RPCMethodExecuteCommand, params).Await(ctx, nil)
	if err != nil {
		slog.Error("run Harper command failed", "command", command.name, "error", err)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if doc.op != op {
		return
	}
	op.replied = true
	if op.published {
		doc.finishOp()
		session.wakeUp()
	} else {
		// Nothing is published if the command has failed.
		op.timer.Reset(grammarCommandGrace)
	}
}

func (g *GrammarService) beginOp(session *grammarSession, doc *grammarDoc, isCommand bool) *grammarOp {
	op := &grammarOp{isCommand: isCommand}
	op.timer = time.AfterFunc(grammarCheckTimeout, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if doc.op == op {
			slog.Warn("no diagnostics received from Harper", "file", doc.path)
			doc.finishOp()
			session.wakeUp()
		}
	})
	doc.op = op
	return op
}

func (doc *grammarDoc) finishOp() {
	if doc.op != nil {
		doc.op.timer.Stop()
		doc.op = nil
	}
}

func (g *GrammarService) onPublished(session *grammarSession, params protocol.PublishDiagnosticsParams) {
	g.mu.Lock()
	doc := g.findDoc(params.URI)
	// Diagnostics nobody has asked for do not match the text known here.
	if g.session != session || doc == nil || doc.op == nil {
		g.mu.Unlock()
		return
	}

	if doc.op.isCommand {
		doc.op.published = true
		if doc.op.replied {
			doc.finishOp()
		}
		session.wakeUp()
		g.mu.Unlock()
		return
	}

	doc.finishOp()
	if doc.sent != nil && len(doc.latest.text) <= maxGrammarFileSize {
		doc.result = newGrammarResult(*doc.sent, params.Diagnostics)
	}
	session.wakeUp()
	g.mu.Unlock()

	g.notifyChange()
}

func (g *GrammarService) findDoc(uri protocol.DocumentURI) *grammarDoc {
	for _, doc := range g.docs {
		if doc.uri == uri {
			return doc
		}
	}
	// The server may encode the URI in a different way.
	if uri != "" {
		return g.docs[uri.Path()]
	}
	return nil
}

func newGrammarResult(checked grammarText, diagnostics []protocol.Diagnostic) *GrammarResult {
	result := &GrammarResult{Version: checked.version}
	if len(diagnostics) == 0 {
		return result
	}

	index := newTextIndex(checked.text)
	for _, diag := range diagnostics {
		start, end := index.offset(diag.Range.Start), index.offset(diag.Range.End)
		if start >= end {
			continue
		}
		result.Issues = append(result.Issues, GrammarIssue{
			Start:   start,
			End:     end,
			Line:    int(diag.Range.Start.Line),
			Message: diag.Message,
			Text:    string(index.runes[start:end]),
		})
	}
	sort.SliceStable(result.Issues, func(i, j int) bool {
		return result.Issues[i].Start < result.Issues[j].Start
	})
	return result
}

// parseGrammarIssues converts the code actions of Harper. They are a flat list, which has
// for each problem the replacements, then the command to ignore it, and finally the
// commands to add the word to a dictionary.
func parseGrammarIssues(raw []json.RawMessage, index *textIndex) []GrammarIssue {
	type replacement struct {
		start, end int
		text       string
	}
	var issues []GrammarIssue
	var replacements []replacement

	for _, item := range raw {
		var action struct {
			Edit      *protocol.WorkspaceEdit `json:"edit"`
			Command   json.RawMessage         `json:"command"` // name of the command, or an object
			Arguments []json.RawMessage       `json:"arguments"`
		}
		if err := json.Unmarshal(item, &action); err != nil {
			slog.Error("failed to parse Harper code action", "error", err)
			continue
		}

		if action.Edit != nil {
			for _, edits := range action.Edit.Changes {
				if len(edits) == 1 {
					r := edits[0].Range
					replacements = append(replacements, replacement{index.offset(r.Start), index.offset(r.End), edits[0].NewText})
				}
			}
			continue
		}

		var command string
		if err := json.Unmarshal(action.Command, &command); err != nil {
			continue
		}
		kind, ok := grammarCommands[command]
		if !ok || len(action.Arguments) != 2 {
			continue
		}
		commands := []grammarCommand{{name: command, args: action.Arguments}}

		if kind != GrammarIgnore {
			var word string
			if err := json.Unmarshal(action.Arguments[0], &word); err != nil {
				continue
			}
			for i := len(issues) - 1; i >= 0; i-- {
				if issues[i].Text == word {
					issues[i].Actions = append(issues[i].Actions, GrammarAction{Kind: kind, commands: commands})
					break
				}
			}
			continue
		}

		var lint struct {
			Message string                   `json:"message"`
			Span    struct{ Start, End int } `json:"span"`
		}
		start, end := 0, 0
		if err := json.Unmarshal(action.Arguments[1], &lint); err == nil {
			start, end = lint.Span.Start, lint.Span.End
		}
		if start >= 0 && start < end && end <= len(index.runes) {
			issue := GrammarIssue{
				Start:   start,
				End:     end,
				Line:    int(index.harperPosition(start).Line),
				Message: lint.Message,
				Text:    string(index.runes[start:end]),
			}
			for _, r := range replacements {
				if r.start == start && r.end == end {
					issue.Actions = append(issue.Actions, GrammarAction{Kind: GrammarReplace, NewText: r.text})
				}
			}
			issue.Actions = append(issue.Actions, GrammarAction{Kind: GrammarIgnore, commands: commands})
			issues = append(issues, issue)
		}
		replacements = nil
	}

	return issues
}

// mergeGrammarIssues joins the problems which have the same range, as they are about the
// same mistake, and drops those which are repeated elsewhere. The reported issue is
// always part of the result.
func mergeGrammarIssues(reported GrammarIssue, found []GrammarIssue) []GrammarIssue {
	reported.Actions = nil
	merged := []GrammarIssue{reported}

	for _, issue := range found {
		i := slices.IndexFunc(merged, func(m GrammarIssue) bool { return m.Start == issue.Start && m.End == issue.End })
		if i < 0 {
			if slices.ContainsFunc(merged, func(m GrammarIssue) bool { return m.Text == issue.Text && m.Message == issue.Message }) {
				continue
			}
			i = len(merged)
			actions := issue.Actions
			issue.Actions = nil
			merged = append(merged, issue)
			issue.Actions = actions
		}
		for _, action := range issue.Actions {
			merged[i].addAction(action)
		}
	}

	for i := range merged {
		slices.SortStableFunc(merged[i].Actions, func(a, b GrammarAction) int { return int(a.Kind) - int(b.Kind) })
	}
	slices.SortStableFunc(merged, func(a, b GrammarIssue) int {
		return cmp.Or(a.Start-b.Start, b.End-a.End)
	})
	return merged
}

// addAction adds the action unless there is an equal one. Ignoring the issue has to
// ignore all the problems it is made of.
func (issue *GrammarIssue) addAction(action GrammarAction) {
	i := slices.IndexFunc(issue.Actions, func(a GrammarAction) bool { return a.Kind == action.Kind && a.NewText == action.NewText })
	if i < 0 {
		issue.Actions = append(issue.Actions, action)
		return
	}
	if action.Kind != GrammarIgnore {
		return
	}
	existing := &issue.Actions[i]
	for _, command := range action.commands {
		if !slices.ContainsFunc(existing.commands, func(c grammarCommand) bool {
			return slices.EqualFunc(c.args, command.args, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) })
		}) {
			existing.commands = append(slices.Clip(existing.commands), command)
		}
	}
}

// textIndex converts between LSP positions and rune offsets.
type textIndex struct {
	runes []rune
	lines []int // offset of the first rune of each line.
}

func newTextIndex(text string) *textIndex {
	index := &textIndex{
		runes: make([]rune, 0, utf8.RuneCountInString(text)),
		lines: []int{0},
	}
	for _, r := range text {
		index.runes = append(index.runes, r)
		if r == '\n' {
			index.lines = append(index.lines, len(index.runes))
		}
	}
	return index
}

// offset converts a position counted in UTF-16 code units, as defined by LSP.
func (t *textIndex) offset(pos protocol.Position) int {
	if int(pos.Line) >= len(t.lines) {
		return len(t.runes)
	}

	off := t.lines[pos.Line]
	for units := int(pos.Character); units > 0 && off < len(t.runes) && t.runes[off] != '\n'; off++ {
		units--
		if t.runes[off] > 0xFFFF {
			units-- // encoded as a surrogate pair
		}
	}
	return off
}

// harperPosition converts a rune offset to the position in a request. Unlike in its
// responses, Harper counts characters instead of UTF-16 code units here.
func (t *textIndex) harperPosition(offset int) protocol.Position {
	line := sort.SearchInts(t.lines, offset+1) - 1
	return protocol.Position{Line: uint32(line), Character: uint32(offset - t.lines[line])}
}
