package assistant

import (
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"
	"looz.ws/typstify/i18n"
)

// AgentChatViewID identifies the tab of the assistant.
var AgentChatViewID = view.NewViewID("AgentChatView")

var _ view.View = (*AgentChatView)(nil)

// AgentChatView shows the assistant in a tab. Closing it does not end the conversation.
type AgentChatView struct {
	*view.BaseView
	panel *Panel
}

func NewAgentChatView(panel *Panel) *AgentChatView {
	return &AgentChatView{BaseView: &view.BaseView{}, panel: panel}
}

func (cv *AgentChatView) ID() view.ViewID { return AgentChatViewID }

func (cv *AgentChatView) Title() string { return i18n.Translate("AI Assistant") }

func (cv *AgentChatView) OnResume() { cv.panel.Resume() }

func (cv *AgentChatView) Layout(gtx C, th *theme.Theme) D { return cv.panel.Layout(gtx, th, false) }
