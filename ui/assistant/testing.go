package assistant

import agentview "looz.ws/typstify/agent/view"

// ChatForTest exposes the conversation to the tests, and must not be used by other code.
func (p *Panel) ChatForTest() *agentview.AgentChat { return p.chat }
