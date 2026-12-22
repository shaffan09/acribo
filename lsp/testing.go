package lsp

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"time"

	"looz.ws/typstify/lsp/protocol"
	"looz.ws/typstify/utils"
)

// This file exposes internals to the tests in the tests directory, which can access only
// exported names. The names end with ForTest, and must not be used by other code.

const (
	RPCMethodCompileStatusForTest = rpcMethodCompileStatus
	RPCMethodScrollSourceForTest  = rpcMethodScrollSource
	MaxGrammarFileSizeForTest     = maxGrammarFileSize
)

// NewClientForTest returns a client which is not connected to a server.
func NewClientForTest() *Client { return newClient(nil) }

func (c *Client) SetConfigurationForTest(answer func(protocol.ConfigurationItem) any) {
	c.configuration = answer
}

func ScrollArgsForTest(pos SourceJump) []any { return scrollArgs(pos) }

// HarperConfigForTest returns the configuration sent to Harper.
func HarperConfigForTest(dialect string, spellCheck, onlyCheckEnglish bool) map[string]any {
	return grammarConfig{dialect: dialect, spellCheck: spellCheck, onlyCheckEnglish: onlyCheckEnglish}.lspConfig()
}

func HarperExeNameForTest() string { return harperExeName() }

func InstallHarperForTest(ctx context.Context, client *http.Client, url, name, sha256, dest string, onProgress func(float32)) error {
	return installHarper(ctx, client, url, harperAsset{name: name, sha256: sha256}, dest, onProgress)
}

// NewGrammarActionForTest returns an action which runs a command of Harper.
func NewGrammarActionForTest(kind GrammarActionKind, command string, args ...json.RawMessage) GrammarAction {
	return GrammarAction{Kind: kind, commands: []grammarCommand{{name: command, args: args}}}
}

// CommandsForTest returns the number of commands of the action.
func (a GrammarAction) CommandsForTest() int { return len(a.commands) }

func ParseGrammarIssuesForTest(raw []json.RawMessage, text string) []GrammarIssue {
	return parseGrammarIssues(raw, newTextIndex(text))
}

func MergeGrammarIssuesForTest(reported GrammarIssue, found []GrammarIssue) []GrammarIssue {
	return mergeGrammarIssues(reported, found)
}

func DetailPositionsForTest(runes []rune, issue GrammarIssue, offset int) []int {
	return detailPositions(runes, issue, offset)
}

// TextIndexForTest gives access to the conversion of positions.
type TextIndexForTest struct{ index *textIndex }

func NewTextIndexForTest(text string) TextIndexForTest { return TextIndexForTest{newTextIndex(text)} }

func (t TextIndexForTest) Offset(pos protocol.Position) int { return t.index.offset(pos) }

func (t TextIndexForTest) HarperPosition(offset int) protocol.Position {
	return t.index.harperPosition(offset)
}

// GrammarServiceForTest gives access to the internals of a grammar service.
type GrammarServiceForTest struct{ *GrammarService }

// SetBuildCmd replaces the function which returns the command to start Harper.
func (g GrammarServiceForTest) SetBuildCmd(build func(customPath string) *utils.CmdBuilder) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.buildCmd = build
}

// SetInstallHarper replaces the function which installs Harper.
func (g GrammarServiceForTest) SetInstallHarper(install func(context.Context, func(float32)) error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.installHarper = install
}

// Documents returns the number of open documents.
func (g GrammarServiceForTest) Documents() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.docs)
}

// Idle reports whether everything is sent to the server and answered for the document.
func (g GrammarServiceForTest) Idle(file string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	doc := g.docs[file]
	return doc.op == nil && !doc.dirty && len(doc.commands) == 0
}

// SetReadyAt changes the time the current server has been started.
func (g GrammarServiceForTest) SetReadyAt(t time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.session.readyAt = t
}

// ServerProcess returns the process of the current server, or nil if it is not running.
func (g GrammarServiceForTest) ServerProcess() *os.Process {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.session == nil {
		return nil
	}
	return g.session.client.server.serverCmd.Process
}
