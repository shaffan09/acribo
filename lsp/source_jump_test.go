package lsp

import (
	"context"
	"encoding/json"
	"testing"

	"golang.org/x/exp/jsonrpc2"
	"looz.ws/typstify/lsp/protocol"
)

func TestHandleSourceJump(t *testing.T) {
	tests := []struct {
		name, method, params string
		want                 *SourceJump
	}{
		{"scroll source", rpcMethodScrollSource, `{"filepath":"/a/main.typ","start":[10,120],"end":[10,125]}`, &SourceJump{"/a/main.typ", 10, 120}},
		{"end only", rpcMethodScrollSource, `{"filepath":"/a/main.typ","start":null,"end":[3,4]}`, &SourceJump{"/a/main.typ", 3, 4}},
		{"no position", rpcMethodScrollSource, `{"filepath":"/a/main.typ","start":null,"end":null}`, nil},
		{"show document", protocol.RPCMethodShowDocument, `{"uri":"file:///a/my%20file.typ","selection":{"start":{"line":1,"character":2},"end":{"line":1,"character":2}}}`, &SourceJump{"/a/my file.typ", 1, 2}},
		{"show external document", protocol.RPCMethodShowDocument, `{"uri":"https://typst.app","external":true}`, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newClient(nil)
			var got *SourceJump
			c.OnSourceJump(func(j SourceJump) { got = &j })

			req, err := jsonrpc2.NewCall(jsonrpc2.Int64ID(1), tt.method, json.RawMessage(tt.params))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Handle(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestScrollArgs(t *testing.T) {
	raw, err := json.Marshal(scrollArgs(SourceJump{File: "/a/main.typ", Line: 3, Column: 7}))
	if err != nil {
		t.Fatal(err)
	}
	want := `["default_preview",{"character":7,"event":"panelScrollTo","filepath":"/a/main.typ","line":3}]`
	if string(raw) != want {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
}
