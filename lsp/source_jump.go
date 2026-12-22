package lsp

import (
	"encoding/json"
	"strings"

	"looz.ws/typstify/lsp/protocol"
)

// rpcMethodScrollSource is a custom notification. Tinymist sends it if the preview is
// clicked, and the customizedShowDocument initialization option is enabled. Otherwise,
// it requests window/showDocument.
const rpcMethodScrollSource = "tinymist/preview/scrollSource"

// SourceJump is the source position of a clicked element in the preview.
type SourceJump struct {
	File string
	// Line and Column are zero based. Column counts characters.
	Line   int
	Column int
}

// OnSourceJump sets the callback which is called if an element in the preview is
// clicked. It is called from the LSP connection goroutine.
func (c *Client) OnSourceJump(fn func(SourceJump)) {
	c.onSourceJump.Store(&fn)
}

func (c *Client) notifySourceJump(jump *SourceJump) {
	if fn := c.onSourceJump.Load(); fn != nil && jump != nil {
		(*fn)(*jump)
	}
}

// parseScrollSource returns nil if the message has no position.
func parseScrollSource(raw json.RawMessage) (*SourceJump, error) {
	var params struct {
		Filepath string  `json:"filepath"`
		Start    *[2]int `json:"start"`
		End      *[2]int `json:"end"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, err
	}

	pos := params.Start
	if pos == nil {
		pos = params.End
	}
	if pos == nil || params.Filepath == "" {
		return nil, nil
	}

	return &SourceJump{File: params.Filepath, Line: pos[0], Column: pos[1]}, nil
}

// parseShowDocument returns nil if the message does not refer to a position of a file.
func parseShowDocument(raw json.RawMessage) (*SourceJump, error) {
	var params protocol.ShowDocumentParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, err
	}
	if params.External || params.Selection == nil || !strings.HasPrefix(string(params.URI), "file://") {
		return nil, nil
	}

	return &SourceJump{
		File:   protocol.DocumentURI(params.URI).Path(),
		Line:   int(params.Selection.Start.Line),
		Column: int(params.Selection.Start.Character),
	}, nil
}
