package view

import "github.com/coder/acp-go-sdk"

// This file exposes internals to the tests in the tests directory, which can access only
// exported names. The names end with ForTest, and must not be used by other code.

func (v *AgentChat) HasPermissionForTest() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.pendingPerm != nil
}

// AnswerPermissionForTest clicks the button of an option.
func (v *AgentChat) AnswerPermissionForTest(id acp.PermissionOptionId) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i, option := range v.pendingPerm.request.Req.Options {
		if option.OptionId == id {
			v.pendingPerm.buttons[i].Click()
		}
	}
}
