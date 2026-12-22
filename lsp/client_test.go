package lsp

import (
	"context"
	"encoding/json"
	"testing"

	"golang.org/x/exp/jsonrpc2"
	"looz.ws/typstify/lsp/protocol"
)

func publish(t *testing.T, c *Client, params string) {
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
	c := newClient(nil)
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

	c := newClient(nil)
	if got, err := c.Handle(context.Background(), req); got != nil || err != nil {
		t.Fatalf("Tinymist client: got %v, %v, want no result", got, err)
	}

	config := grammarConfig{dialect: "British", spellCheck: false, onlyCheckEnglish: true}
	c.configuration = func(protocol.ConfigurationItem) any { return config.lspConfig() }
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
