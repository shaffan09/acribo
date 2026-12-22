package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/exp/jsonrpc2"
	"looz.ws/typstify/lsp"
	"looz.ws/typstify/lsp/protocol"
	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/utils"
)

const fakeHarperEnv = "TYPSTIFY_FAKE_HARPER"

func TestMain(m *testing.M) {
	if os.Getenv(fakeHarperEnv) != "" {
		runFakeHarper()
		return
	}
	os.Exit(m.Run())
}

// fakeHarper mimics the behaviour of Harper that matters to GrammarService. It reports
// every "bad" in the documents. The process exits if a document contains "crash".
type fakeHarper struct {
	conn *jsonrpc2.Connection

	mu       sync.Mutex
	docs     map[string]string
	checking map[string]bool
	allowed  map[string]bool
}

type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error                { return nil }
func (s stdio) Dial(context.Context) (io.ReadWriteCloser, error) {
	return s, nil
}

func runFakeHarper() {
	server := &fakeHarper{docs: map[string]string{}, checking: map[string]bool{}, allowed: map[string]bool{}}
	conn, err := jsonrpc2.Dial(context.Background(), stdio{}, jsonrpc2.ConnectionOptions{
		Framer:  jsonrpc2.HeaderFramer(),
		Handler: jsonrpc2.HandlerFunc(server.handle),
	})
	if err != nil {
		os.Exit(1)
	}
	server.conn = conn
	conn.Wait()
}

func (f *fakeHarper) handle(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	switch req.Method {
	case protocol.RPCMethodInitialize:
		return map[string]any{"capabilities": map[string]any{}}, nil
	case protocol.RPCMethodDidOpen:
		var p protocol.DidOpenTextDocumentParams
		json.Unmarshal(req.Params, &p)
		go f.check(string(p.TextDocument.URI), p.TextDocument.Text, true)
	case protocol.RPCMethodDidChange:
		var p struct {
			TextDocument   struct{ URI string }
			ContentChanges []struct{ Text string }
		}
		json.Unmarshal(req.Params, &p)
		go f.check(p.TextDocument.URI, p.ContentChanges[0].Text, false)
	case protocol.RPCMethodDidClose:
		var p protocol.DidCloseTextDocumentParams
		json.Unmarshal(req.Params, &p)
		f.mu.Lock()
		delete(f.docs, string(p.TextDocument.URI))
		f.mu.Unlock()
		f.publish(string(p.TextDocument.URI), nil)
	case protocol.RPCMethodCodeAction:
		return json.RawMessage(`[]`), nil
	case protocol.RPCMethodExecuteCommand:
		var p struct {
			Command   string
			Arguments []string
		}
		json.Unmarshal(req.Params, &p)
		if p.Command == "fail" {
			return nil, nil // nothing is published
		}
		word, uri := p.Arguments[0], p.Arguments[1]
		f.mu.Lock()
		f.allowed[word] = true
		f.mu.Unlock()
		// The text is read from disk, not from the editor.
		content, _ := os.ReadFile(protocol.DocumentURI(uri).Path())
		f.publish(uri, f.lint(string(content)))
	}
	return nil, nil
}

func (f *fakeHarper) check(uri, text string, open bool) {
	if strings.Contains(text, "crash") {
		os.Exit(3)
	}

	f.mu.Lock()
	overlapped := f.checking[uri]
	_, exists := f.docs[uri]
	f.checking[uri] = true
	f.docs[uri] = text
	f.mu.Unlock()

	var config []map[string]map[string]any
	f.conn.Call(context.Background(), protocol.RPCMethodConfiguration,
		map[string]any{"items": []any{map[string]any{}}}).Await(context.Background(), &config)
	time.Sleep(30 * time.Millisecond)

	f.mu.Lock()
	f.checking[uri] = false
	f.mu.Unlock()

	diags := f.lint(text)
	switch {
	case overlapped:
		diags = append(diags, newDiag(0, 0, 1, "OVERLAPPED"))
	case open == exists:
		diags = append(diags, newDiag(0, 0, 1, "UNEXPECTED OPEN OR CHANGE"))
	case strings.HasPrefix(text, "config"):
		diags = append(diags, newDiag(0, 0, 1, config[0]["harper-ls"]["dialect"].(string)))
	}
	f.publish(uri, diags)
}

func newDiag(line, start, end uint32, message string) protocol.Diagnostic {
	return protocol.Diagnostic{Message: message, Range: protocol.Range{
		Start: protocol.Position{Line: line, Character: start},
		End:   protocol.Position{Line: line, Character: end},
	}}
}

func (f *fakeHarper) lint(text string) []protocol.Diagnostic {
	f.mu.Lock()
	defer f.mu.Unlock()
	diags := []protocol.Diagnostic{}
	if f.allowed["bad"] {
		return diags
	}
	for i, line := range strings.Split(text, "\n") {
		if col := strings.Index(line, "bad"); col >= 0 {
			diags = append(diags, newDiag(uint32(i), uint32(col), uint32(col+3), "bad word"))
		}
	}
	return diags
}

func (f *fakeHarper) publish(uri string, diags []protocol.Diagnostic) {
	if diags == nil {
		diags = []protocol.Diagnostic{}
	}
	f.conn.Notify(context.Background(), protocol.RPCMethodPublishDiagnostics, map[string]any{"uri": uri, "diagnostics": diags})
}

func testGrammarSettings() *settings.GrammarSettings {
	return &settings.GrammarSettings{Enabled: "true", Dialect: "American", SpellCheck: "true", OnlyCheckEnglish: "false"}
}

func newFakeGrammarService(t *testing.T) lsp.GrammarServiceForTest {
	t.Helper()
	t.Setenv(fakeHarperEnv, "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	g := lsp.GrammarServiceForTest{GrammarService: lsp.NewGrammarService(nil)}
	g.SetBuildCmd(func(string) *utils.CmdBuilder { return &utils.CmdBuilder{Path: exe} })
	t.Cleanup(g.Stop)
	return g
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitResult(t *testing.T, g lsp.GrammarServiceForTest, file string, version uint64) *lsp.GrammarResult {
	t.Helper()
	var result *lsp.GrammarResult
	waitFor(t, "the result", func() bool {
		result = g.Result(file)
		return result != nil && result.Version == version
	})
	return result
}

func messages(r *lsp.GrammarResult) []string {
	msgs := make([]string, 0)
	for _, issue := range r.Issues {
		msgs = append(msgs, issue.Message)
	}
	return msgs
}

func TestGrammarServiceLifecycle(t *testing.T) {
	g := newFakeGrammarService(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "a file.typ")

	// Opened before the server is started.
	g.Open(file, 1, "ok\n a bad word")
	g.Start(dir, testGrammarSettings())
	result := waitResult(t, g, file, 1)
	want := []lsp.GrammarIssue{{Start: 6, End: 9, Line: 1, Message: "bad word", Text: "bad"}}
	if !reflect.DeepEqual(result.Issues, want) {
		t.Fatalf("got %+v, want %+v", result.Issues, want)
	}

	// Rapid changes must never overlap, and the last one must be checked.
	for v := uint64(2); v <= 60; v++ {
		g.Update(file, v, strings.Repeat("x", int(v)))
		time.Sleep(2 * time.Millisecond)
	}
	if got := messages(waitResult(t, g, file, 60)); len(got) != 0 {
		t.Fatalf("unexpected issues: %v", got)
	}

	// Close and open it again.
	g.Close(file)
	g.Open(file, 61, "bad")
	if got := messages(waitResult(t, g, file, 61)); !slices.Equal(got, []string{"bad word"}) {
		t.Fatalf("unexpected issues: %v", got)
	}

	// Changed settings are applied to the open documents.
	g.Update(file, 62, "config")
	waitResult(t, g, file, 62)
	st := testGrammarSettings()
	st.Dialect = "British"
	g.Start(dir, st)
	waitFor(t, "the new dialect", func() bool {
		r := g.Result(file)
		return r != nil && slices.Equal(messages(r), []string{"British"})
	})

	// The document is forgotten after it is closed.
	g.Close(file)
	waitFor(t, "the document to be closed", func() bool {
		return g.Documents() == 0
	})

	st.Enabled = "false"
	g.Configure(st)
	waitFor(t, "the service to be disabled", func() bool {
		status, _ := g.Status()
		return status == lsp.GrammarDisabled
	})
}

func TestGrammarServiceRunCommand(t *testing.T) {
	g := newFakeGrammarService(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("worse"), 0o644); err != nil {
		t.Fatal(err)
	}

	g.Start(dir, testGrammarSettings())
	g.Open(file, 1, "bad, not saved")
	waitResult(t, g, file, 1)

	arg := func(s string) json.RawMessage { raw, _ := json.Marshal(s); return raw }
	uri := string(protocol.URIFromPath(file))

	// A failed command must not block the following checks.
	g.Run(file, lsp.NewGrammarActionForTest(lsp.GrammarIgnore, "fail", arg("bad"), arg(uri)))
	g.Update(file, 2, "still bad")
	if got := messages(waitResult(t, g, file, 2)); !slices.Equal(got, []string{"bad word"}) {
		t.Fatalf("unexpected issues: %v", got)
	}

	g.Run(file, lsp.NewGrammarActionForTest(lsp.GrammarAddToUserDict, "HarperAddToUserDict", arg("bad"), arg(uri)))
	waitFor(t, "the issue to be resolved", func() bool {
		r := g.Result(file)
		return r.Version == 2 && len(r.Issues) == 0
	})
}

func TestGrammarServiceCrash(t *testing.T) {
	g := newFakeGrammarService(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "a.md")
	g.Start(dir, testGrammarSettings())
	g.Open(file, 1, "bad")
	waitResult(t, g, file, 1)

	// It has just started, so it is not restarted automatically.
	g.Update(file, 2, "crash")
	waitFor(t, "the failure", func() bool {
		status, err := g.Status()
		return status == lsp.GrammarFailed && err != nil
	})
	if g.Result(file) != nil {
		t.Fatal("expected no result after the crash")
	}

	// It recovers once it is started again.
	g.Update(file, 3, "bad")
	g.Start(dir, testGrammarSettings())
	waitResult(t, g, file, 3)

	// A server that worked for a while is restarted automatically.
	g.SetReadyAt(time.Now().Add(-time.Hour))
	server := g.ServerProcess()
	g.Update(file, 4, "bad again")
	waitResult(t, g, file, 4)
	server.Kill()
	waitFor(t, "the restart", func() bool {
		current := g.ServerProcess()
		return current != nil && current != server
	})
	waitResult(t, g, file, 4)
}

func TestGrammarServiceNotInstalled(t *testing.T) {
	g := lsp.GrammarServiceForTest{GrammarService: lsp.NewGrammarService(nil)}
	g.SetBuildCmd(func(string) *utils.CmdBuilder { return nil })
	g.Open("/a.typ", 1, "bad")
	g.Start(t.TempDir(), testGrammarSettings())
	waitFor(t, "the status", func() bool {
		status, _ := g.Status()
		return status == lsp.GrammarNotInstalled
	})
	if _, err := g.Details(context.Background(), "/a.typ", 1, lsp.GrammarIssue{}, 0); err == nil {
		t.Fatal("expected an error")
	}
	g.Close("/a.typ")
	if g.Documents() != 0 {
		t.Fatal("expected the document to be removed")
	}
}

func TestGrammarServiceTooLargeAndStale(t *testing.T) {
	g := newFakeGrammarService(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "a.typ")
	g.Start(dir, testGrammarSettings())

	g.Open(file, 1, strings.Repeat("bad\n", lsp.MaxGrammarFileSizeForTest))
	if r := waitResult(t, g, file, 1); !r.TooLarge || len(r.Issues) != 0 {
		t.Fatalf("expected the document to be too large, got %+v", r)
	}

	g.Update(file, 2, "bad")
	result := waitResult(t, g, file, 2)
	if result.TooLarge || len(result.Issues) != 1 {
		t.Fatalf("unexpected result %+v", result)
	}
	if _, err := g.Details(context.Background(), file, 1, result.Issues[0], 0); !errors.Is(err, lsp.ErrGrammarStale) {
		t.Fatalf("got %v, want %v", err, lsp.ErrGrammarStale)
	}
}

func TestTextIndex(t *testing.T) {
	// U+1D465 and the emoji take two UTF-16 code units, é and 中 one.
	index := lsp.NewTextIndexForTest("é中𝑥 bad\n😀😀 bad\n")
	for _, tt := range []struct {
		line, utf16 uint32
		offset      int
	}{
		{0, 0, 0}, {0, 2, 2}, {0, 4, 3}, {0, 5, 4}, {0, 8, 7},
		{0, 100, 7}, // clamped to the end of the line
		{1, 0, 8}, {1, 5, 11}, {1, 8, 14},
		{2, 0, 15}, {9, 0, 15},
	} {
		if got := index.Offset(protocol.Position{Line: tt.line, Character: tt.utf16}); got != tt.offset {
			t.Errorf("offset(%d:%d) = %d, want %d", tt.line, tt.utf16, got, tt.offset)
		}
	}
	for offset, want := range map[int]protocol.Position{
		0: {}, 4: {Character: 4}, 7: {Character: 7}, 8: {Line: 1}, 11: {Line: 1, Character: 3}, 15: {Line: 2},
	} {
		if got := index.HarperPosition(offset); got != want {
			t.Errorf("harperPosition(%d) = %v, want %v", offset, got, want)
		}
	}
}

func TestParseGrammarIssues(t *testing.T) {
	edit := func(start, end, text string) string {
		return `{"title":"x","kind":"quickfix","edit":{"changes":{"file:///a.typ":[{"range":{"start":{"line":0,"character":` + start +
			`},"end":{"line":0,"character":` + end + `}},"newText":"` + text + `"}]}},"command":{"title":"r","command":"HarperRecordLint","arguments":["{}"]}}`
	}
	command := func(name, args string) string {
		return `{"title":"x","command":"` + name + `","arguments":` + args + `}`
	}
	ignore := func(message, start, end string) string {
		return command("HarperIgnoreLint", `["file:///a.typ",{"message":"`+message+`","span":{"start":`+start+`,"end":`+end+`}}]`)
	}
	raw := []json.RawMessage{}
	for _, item := range []string{
		edit("3", "7", "this"), // 😀 shifts the UTF-16 columns by one
		edit("0", "1", "unrelated"),
		ignore("typo", "2", "6"),
		edit("3", "7", "this"),
		edit("3", "7", "thin"),
		ignore("spelling", "2", "6"),
		command("HarperAddToUserDict", `["thiz","file:///a.typ"]`),
		command("HarperAddToWSDict", `["thiz","file:///a.typ"]`),
		command("HarperAddToFileDict", `["thiz","file:///a.typ"]`),
		command("HarperAddToFileDict", `["other","file:///a.typ"]`),
		edit("3", "12", "thiz"),
		ignore("repeated", "2", "11"),
		ignore("out of range", "2", "99"),
		command("HarperOpen", `["https://example.com"]`),
		`"garbage"`,
	} {
		raw = append(raw, json.RawMessage(item))
	}

	found := lsp.ParseGrammarIssuesForTest(raw, "😀 thiz thiz")
	if len(found) != 3 {
		t.Fatalf("got %+v", found)
	}
	// The same word elsewhere is not repeated.
	found = append(found, lsp.GrammarIssue{Start: 7, End: 11, Text: "thiz", Message: "typo"})

	describe := func(issues []lsp.GrammarIssue) (result []string) {
		for _, issue := range issues {
			s := fmt.Sprintf("%d-%d %s:", issue.Start, issue.End, issue.Message)
			for _, action := range issue.Actions {
				s += fmt.Sprintf(" %d%s/%d", action.Kind, action.NewText, action.CommandsForTest())
			}
			result = append(result, s)
		}
		return result
	}
	reported := lsp.GrammarIssue{Start: 2, End: 11, Text: "thiz thiz", Message: "repeated"}
	want := []string{"2-11 repeated: 0thiz/0 1/1", "2-6 typo: 0this/0 0thin/0 1/2 2/1 3/1 4/1"}
	if got := describe(lsp.MergeGrammarIssuesForTest(reported, found)); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	for _, tt := range []struct {
		text   string
		offset int
		want   []int
	}{
		{"teh teh", 5, []int{5}},
		{"teh teh", 3, []int{3, 0}}, // between the words
		{"teh taht", 5, []int{5, 0}},
		{"teh", 99, []int{2}},
		{"a b c d e f", 0, []int{0, 2, 4, 6}},
	} {
		if got := lsp.DetailPositionsForTest([]rune(tt.text), lsp.GrammarIssue{End: len(tt.text)}, tt.offset); !slices.Equal(got, tt.want) {
			t.Errorf("%q at %d: got %v, want %v", tt.text, tt.offset, got, tt.want)
		}
	}
}

// TestRealHarper runs against the Harper executable set by TYPSTIFY_TEST_HARPER. Harper
// keeps its dictionaries in the home directory, so HOME is changed for the test.
func TestRealHarper(t *testing.T) {
	exe := os.Getenv("TYPSTIFY_TEST_HARPER")
	if exe == "" {
		t.Skip("TYPSTIFY_TEST_HARPER is not set")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))

	newService := func() lsp.GrammarServiceForTest {
		g := lsp.GrammarServiceForTest{GrammarService: lsp.NewGrammarService(nil)}
		g.SetBuildCmd(func(string) *utils.CmdBuilder { return &utils.CmdBuilder{Path: exe} })
		return g
	}
	dir := t.TempDir()
	g := newService()
	defer func() { g.Stop() }()
	g.Start(dir, testGrammarSettings())

	for name, text := range map[string]string{
		"a.typ": "#let wrngcode = 1\n= Title\n\n😀 $𝑥$ This is an test.\n",
		"a.md":  "# Title\n\n```\nwrngcode\n```\n\n😀 𝑥 This is an test.\n",
		"a.txt": "😀 𝑥 This is an test.\n",
	} {
		file := filepath.Join(dir, name)
		g.Open(file, 1, text)
		result := waitResult(t, g, file, 1)
		t.Logf("%s: %+v", name, result.Issues)
		i := slices.IndexFunc(result.Issues, func(issue lsp.GrammarIssue) bool { return issue.Text == "an" })
		if i < 0 {
			t.Errorf("%s: issue not found", name)
			continue
		}
		if slices.ContainsFunc(result.Issues, func(issue lsp.GrammarIssue) bool { return issue.Text == "wrngcode" }) {
			t.Errorf("%s: code must not be checked", name)
		}
		details, err := g.Details(context.Background(), file, 1, result.Issues[i], result.Issues[i].Start)
		if err != nil || len(details) != 1 {
			t.Errorf("%s: unexpected details %+v, %v", name, details, err)
			continue
		}
		actions := details[0].Actions
		if len(actions) < 2 || actions[0].Kind != lsp.GrammarReplace || actions[0].NewText != "a" {
			t.Errorf("%s: unexpected actions %+v, %v", name, actions, err)
		}
		g.Close(file)
	}

	find := func(r *lsp.GrammarResult, text string) *lsp.GrammarIssue {
		if r != nil {
			for i := range r.Issues {
				if r.Issues[i].Text == text {
					return &r.Issues[i]
				}
			}
		}
		return nil
	}

	// Harper reports only the repeated word, not that it is misspelled.
	repeated := filepath.Join(dir, "repeated.typ")
	g.Open(repeated, 1, "😀 I saw teh teh cat.\n")
	r := waitResult(t, g, repeated, 1)
	if len(r.Issues) != 1 || r.Issues[0].Text != "teh teh" {
		t.Fatalf("unexpected issues: %+v", r.Issues)
	}
	for _, offset := range []int{r.Issues[0].Start, r.Issues[0].Start + 5} {
		details, err := g.Details(context.Background(), repeated, 1, r.Issues[0], offset)
		if err != nil || len(details) != 2 || !slices.ContainsFunc(details, func(d lsp.GrammarIssue) bool {
			return d.Text == "teh" && d.Start <= offset && offset < d.End && d.Actions[0].NewText == "the" && d.Actions[1].NewText != "the"
		}) {
			t.Fatalf("offset %d: unexpected details %+v, %v", offset, details, err)
		}
	}
	g.Close(repeated)

	// Dictionary and ignore commands apply to the unsaved text.
	file := filepath.Join(dir, "b.typ")
	os.WriteFile(file, []byte("Completely different content on disk.\n"), 0o644)
	text := "The typstify and gvcoder tools. This is an test.\n"
	g.Open(file, 1, text)
	waitResult(t, g, file, 1)
	run := func(word string, kind lsp.GrammarActionKind) {
		t.Helper()
		issue := find(g.Result(file), word)
		if issue == nil {
			t.Fatalf("issue %q not found in %+v", word, g.Result(file))
		}
		details, err := g.Details(context.Background(), file, 1, *issue, issue.Start)
		if err != nil || len(details) != 1 {
			t.Fatalf("unexpected details %+v, %v", details, err)
		}
		actions := details[0].Actions
		i := slices.IndexFunc(actions, func(a lsp.GrammarAction) bool { return a.Kind == kind })
		if i < 0 {
			t.Fatalf("no action of kind %d for %q: %+v", kind, word, actions)
		}
		g.Run(file, actions[i])
		waitFor(t, word+" to be resolved", func() bool { return find(g.Result(file), word) == nil })
		waitFor(t, "the document to be checked again", func() bool {
			return g.Idle(file)
		})
	}
	run("gvcoder", lsp.GrammarAddToWorkspaceDict)
	run("typstify", lsp.GrammarAddToFileDict)
	run("an", lsp.GrammarIgnore)
	if r := g.Result(file); len(r.Issues) != 0 {
		t.Fatalf("unexpected issues: %+v", r.Issues)
	}

	// They are still effective after a restart.
	g.Stop()
	g = newService()
	g.Start(dir, testGrammarSettings())
	g.Open(file, 1, text)
	if r := waitResult(t, g, file, 1); len(r.Issues) != 0 {
		t.Fatalf("unexpected issues after restart: %+v", r.Issues)
	}

	// Settings
	st := testGrammarSettings()
	g.Update(file, 2, "The colour is nice and wrngword.\n")
	if r := waitResult(t, g, file, 2); find(r, "colour") == nil {
		t.Fatalf("colour is not reported in American English: %+v", r.Issues)
	}
	st.Dialect = "British"
	g.Start(dir, st)
	waitFor(t, "British English", func() bool {
		r := g.Result(file)
		return r != nil && find(r, "wrngword") != nil && find(r, "colour") == nil
	})
	st.SpellCheck = "false"
	g.Start(dir, st)
	waitFor(t, "spell check to be disabled", func() bool {
		r := g.Result(file)
		return r != nil && len(r.Issues) == 0
	})

	// Time of checking a document of the max size.
	paragraph := "This is an ordinary paragraph that explains the results of the experiment in some detail.\n\n"
	g.Update(file, 3, strings.Repeat(paragraph, lsp.MaxGrammarFileSizeForTest/len(paragraph)))
	start := time.Now()
	waitResult(t, g, file, 3)
	t.Logf("checking %d bytes took %s", lsp.MaxGrammarFileSizeForTest, time.Since(start))
}

func TestGrammarServiceInstall(t *testing.T) {
	g := newFakeGrammarService(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	g.SetBuildCmd(func(string) *utils.CmdBuilder { return nil })

	status := func(want lsp.GrammarStatus) func() bool {
		return func() bool { got, _ := g.Status(); return got == want }
	}
	idle := func() bool { return !g.InstallState().Running }

	g.Start(t.TempDir(), testGrammarSettings())
	waitFor(t, "the status", status(lsp.GrammarNotInstalled))

	g.SetInstallHarper(func(context.Context, func(float32)) error { return errors.New("offline") })
	g.Install()
	waitFor(t, "the failure", idle)
	if err := g.InstallState().Err; err == nil || err.Error() != "offline" {
		t.Fatalf("unexpected error: %v", err)
	}

	g.SetInstallHarper(func(ctx context.Context, onProgress func(float32)) error {
		onProgress(0.5)
		<-ctx.Done()
		return ctx.Err()
	})
	g.Install()
	waitFor(t, "the progress", func() bool { return g.InstallState().Progress == 0.5 })
	g.CancelInstall()
	waitFor(t, "the cancellation", idle)
	if err := g.InstallState().Err; err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// It is started after the installation.
	g.SetInstallHarper(func(context.Context, func(float32)) error {
		g.SetBuildCmd(func(string) *utils.CmdBuilder { return &utils.CmdBuilder{Path: exe} })
		return nil
	})
	g.Install()
	waitFor(t, "the start", status(lsp.GrammarReady))
}

// Stopping must not wait for a server that does not respond.
func TestGrammarServiceStopWhileStarting(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep is not available")
	}
	script := filepath.Join(t.TempDir(), "hang")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexec "+sleep+" 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	g := lsp.GrammarServiceForTest{GrammarService: lsp.NewGrammarService(nil)}
	g.SetBuildCmd(func(string) *utils.CmdBuilder { return &utils.CmdBuilder{Path: script} })
	g.Start(t.TempDir(), testGrammarSettings())
	waitFor(t, "the start", func() bool {
		status, _ := g.Status()
		return status == lsp.GrammarStarting
	})
	time.Sleep(200 * time.Millisecond)

	start := time.Now()
	g.Stop()
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("stopping took %s", elapsed)
	}
	if status, _ := g.Status(); status != lsp.GrammarStopped {
		t.Fatalf("unexpected status %d", status)
	}
}
