package tests

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/coder/acp-go-sdk"
)

// fakeAgentEnv makes the test binary run as an agent.
const fakeAgentEnv = "TYPSTIFY_FAKE_AGENT"

// fakeAgent answers every message with the same steps. The other methods are not used.
type fakeAgent struct {
	acp.Agent
	conn *acp.AgentSideConnection
}

func runFakeAgent() {
	a := &fakeAgent{}
	a.conn = acp.NewAgentSideConnection(a, os.Stdout, os.Stdin)
	<-a.conn.Done()
}

func (a *fakeAgent) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	return acp.InitializeResponse{
		ProtocolVersion:   acp.ProtocolVersionNumber,
		AgentInfo:         &acp.Implementation{Name: "fake", Title: acp.Ptr("Fake Agent"), Version: "1"},
		AgentCapabilities: acp.AgentCapabilities{McpCapabilities: acp.McpCapabilities{Http: true}},
	}, nil
}

func (a *fakeAgent) NewSession(context.Context, acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	return acp.NewSessionResponse{SessionId: "session"}, nil
}

func (a *fakeAgent) Cancel(context.Context, acp.CancelNotification) error { return nil }

func (a *fakeAgent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}

func (a *fakeAgent) Prompt(ctx context.Context, req acp.PromptRequest) (acp.PromptResponse, error) {
	send := func(update acp.SessionUpdate) {
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{SessionId: req.SessionId, Update: update})
	}
	send(acp.UpdateAgentThoughtText("The introduction is short, so I should read it first."))
	send(acp.UpdateAgentMessageText("I'll read the document and **tighten** the introduction.\n\n- Keep the citations\n- Use `#lorem` nowhere\n"))
	send(acp.StartToolCall("read", "Read main.typ", acp.WithStartKind(acp.ToolKindRead), acp.WithStartStatus(acp.ToolCallStatusCompleted)))
	diff := []acp.ToolCallContent{acp.ToolDiffContent("main.typ", "= Introduction\nWe measure light.\n", "= Introduction\nIn this thesis we are going to measure light.\n")}
	send(acp.StartToolCall("edit", "Edit main.typ", acp.WithStartKind(acp.ToolKindEdit), acp.WithStartStatus(acp.ToolCallStatusPending), acp.WithStartContent(diff)))

	if strings.Contains(req.Prompt[0].Text.Text, "ask") {
		answer, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: req.SessionId,
			ToolCall:  acp.ToolCallUpdate{ToolCallId: "edit", Title: acp.Ptr("Edit main.typ"), Content: diff},
			Options: []acp.PermissionOption{
				{OptionId: "allow", Name: "Allow", Kind: acp.PermissionOptionKindAllowOnce},
				{OptionId: "always", Name: "Always allow", Kind: acp.PermissionOptionKindAllowAlways},
				{OptionId: "reject", Name: "Reject", Kind: acp.PermissionOptionKindRejectOnce},
			},
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		if answer.Outcome.Selected == nil {
			return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
		}
	}
	send(acp.UpdateToolCall("edit", acp.WithUpdateStatus(acp.ToolCallStatusCompleted)))
	send(acp.UpdateAgentMessageText("Done. The introduction is one sentence now."))
	time.Sleep(50 * time.Millisecond)
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}
