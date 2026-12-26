package tests

import (
	"context"
	"encoding/json"
	"testing"

	"acribo/lsp"
	"acribo/lsp/protocol"
	"golang.org/x/exp/jsonrpc2"
)

func publish(t *testing.T, c *lsp.Client, params string) {
	t.Helper()
	req, err := jsonrpc2.NewNotification(protocol.RPCMethodPublishDiagnostics, json.RawMessage(params))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Handle(context.Background(), req); err != nil {
		t.Fatal(err)
	}
}

func TestPublishDiagnostics(t *testing.T) {
	c := lsp.NewClientForTest()
	diag := `{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"message":"m"}`

	// The first diagnostics of a document may be empty.
	publish(t, c, `{"uri":"file:///a.typ","diagnostics":[]}`)
	if got := c.Diagnostics("/a.typ"); got != nil {
		t.Fatalf("expected no diagnostics, got %+v", got)
	}

	publish(t, c, `{"uri":"file:///a.typ","diagnostics":[`+diag+`]}`)
	if got := c.Diagnostics("/a.typ"); got == nil || len(got.Diagnostics) != 1 || !got.Refreshed() {
		t.Fatalf("expected one new diagnostic, got %+v", got)
	}

	// Resolved diagnostics have to be reported once more, so that they can be cleared.
	publish(t, c, `{"uri":"file:///a.typ","diagnostics":[]}`)
	if got := c.Diagnostics("/a.typ"); got == nil || len(got.Diagnostics) != 0 || !got.Refreshed() {
		t.Fatalf("expected cleared diagnostics, got %+v", got)
	}
}

func TestHandleConfiguration(t *testing.T) {
	req, err := jsonrpc2.NewCall(jsonrpc2.Int64ID(1), protocol.RPCMethodConfiguration,
		json.RawMessage(`{"items":[{"scopeUri":null,"section":null}]}`))
	if err != nil {
		t.Fatal(err)
	}

	c := lsp.NewClientForTest()
	if got, err := c.Handle(context.Background(), req); got != nil || err != nil {
		t.Fatalf("Tinymist client: got %v, %v, want no result", got, err)
	}

	c.SetConfigurationForTest(func(protocol.ConfigurationItem) any {
		return lsp.HarperConfigForTest("British", false, true)
	})
	got, err := c.Handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"harper-ls":{"diagnosticSeverity":"information","dialect":"British","isolateEnglish":true,"linters":{"SpellCheck":false},"maxFileLength":500000}}]`
	if string(raw) != want {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
}

func TestAllDiagnostics(t *testing.T) {
	c := lsp.NewClientForTest()
	notified := 0
	c.OnDiagnosticsChanged(func() { notified++ })
	diag := `{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"message":"m"}`
	publish(t, c, `{"uri":"file:///a.typ","diagnostics":[`+diag+`]}`)
	publish(t, c, `{"uri":"file:///b.typ","diagnostics":[`+diag+`,`+diag+`]}`)

	all, revision := c.AllDiagnostics()
	if len(all) != 2 || len(all[1].Diagnostics) != 2 || notified != 2 {
		t.Fatalf("got %+v after %d notifications", all, notified)
	}
	all[0].Diagnostics[0].Message = "changed"
	// The editor has to be told about the diagnostics after they have been listed.
	if got := c.Diagnostics("/a.typ"); got.Diagnostics[0].Message != "m" || !got.Refreshed() {
		t.Errorf("the diagnostics of the editor were changed: %+v", got)
	}

	publish(t, c, `{"uri":"file:///a.typ","diagnostics":[]}`)
	all, next := c.AllDiagnostics()
	if len(all) != 1 || all[0].URI != "file:///b.typ" || next == revision || c.DiagnosticsRevision() != next {
		t.Errorf("got %+v with the revision %d after %d", all, next, revision)
	}
}

func TestResolvePosition(t *testing.T) {
	// The server counts the emoji as two units.
	line, col := lsp.ResolvePosition("a\nπ😀 #b", protocol.Position{Line: 1, Character: 4})
	if line != 1 || col != 3 {
		t.Errorf("got line %d, column %d", line, col)
	}
}
