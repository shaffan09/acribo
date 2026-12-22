// Copyright 2024 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tests

import (
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"
	"looz.ws/typstify/lsp/protocol"
)

func TestInsertReplaceEdit_UnmarshalJSON(t *testing.T) {
	tests := []struct {
		name    string
		in      any
		wantErr bool
	}{
		{
			name: "TextEdit",
			in:   protocol.TextEdit{NewText: "new text", Range: protocol.Range{Start: protocol.Position{Line: 1}}},
		},
		{
			name: "InsertReplaceEdit",
			in:   protocol.InsertReplaceEdit{NewText: "new text", Insert: protocol.Range{Start: protocol.Position{Line: 100}}, Replace: protocol.Range{End: protocol.Position{Line: 200}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.MarshalIndent(protocol.Or_CompletionItem_textEdit{Value: tt.in}, "", " ")
			if err != nil {
				t.Fatalf("failed to marshal: %v", err)
			}
			var decoded protocol.Or_CompletionItem_textEdit
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("failed to unmarshal: %v", err)
			}
			if diff := cmp.Diff(tt.in, decoded.Value); diff != "" {
				t.Errorf("unmarshal returns unexpected result: (-want +got):\n%s", diff)
			}
		})
	}
}
