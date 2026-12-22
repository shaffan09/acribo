package assistant

import (
	"context"
	"errors"
	"image/color"
	"log"
	"path/filepath"
	"sync"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/agent"
	agentview "looz.ws/typstify/agent/view"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/service"
	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/ui/preview"
	"looz.ws/typstify/utils"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var (
	chatIcon       = icons.NewSvgIcon(icons.Sparkles)
	newChatIcon    = icons.NewSvgIcon(icons.Plus)
	historyIcon    = icons.NewSvgIcon(icons.History)
	moreIcon       = icons.NewSvgIcon(icons.Ellipsis)
	closeIcon      = icons.NewSvgIcon(icons.X)
	panelLeftIcon  = icons.NewSvgIcon(icons.PanelLeft)
	panelRightIcon = icons.NewSvgIcon(icons.PanelRight)
	panelTabIcon   = icons.NewSvgIcon(icons.PanelTop)
	settingsIcon   = icons.NewSvgIcon(icons.Cog)
	retryIcon      = icons.NewSvgIcon(icons.RotateCcw)
)

// Panel is the AI assistant. There is one for the window, which is shown at a side or in a
// tab, so the conversation continues when it is moved. Its state belongs to the UI
// goroutine, and results of the agent are passed to it with the queue.
type Panel struct {
	srv *service.ServiceFacade
	run func(id keymap.ID)
	// OpenSettings shows the settings of the agent.
	OpenSettings func()

	queue utils.UIQueue
	// agentMu serializes the requests to start the agent.
	agentMu sync.Mutex

	project string
	// generation is changed to ignore results of requests which are not needed anymore.
	generation int
	starting   bool
	err        error
	chat       *agentview.AgentChat
	auth       *agentview.AuthenticationView
	// pending is the conversation to open after the user is authenticated.
	pending *agent.ACPSession

	history     history
	showHistory bool
	focus       bool

	newBtn, historyBtn, moreBtn, closeBtn widgets.IconButton
	moreMenu                              widgets.DropMenu
	retryBtn, configBtn, openBtn          widget.Clickable

	documentPreview
}

func NewPanel(srv *service.ServiceFacade, previewer *preview.Previewer, run func(id keymap.ID), invalidate func()) *Panel {
	p := &Panel{srv: srv, run: run}
	p.queue.Invalidate = invalidate
	p.documentPreview.init(p, previewer)
	return p
}

// Update handles results of the agent. It has to be called in every frame, even if the
// panel is not visible.
func (p *Panel) Update() {
	if project := p.srv.CurrentProjectDir(); project != p.project {
		// The agent of the previous project is already stopped.
		p.reset()
		p.project = project
		p.showHistory = false
		p.history.sessions, p.history.matches = nil, nil
	}
	p.queue.Run()
}

// Focus moves the keyboard focus to the message box when the panel is laid out.
func (p *Panel) Focus() {
	p.focus = true
	p.showHistory = false
}

// Focused reports whether the message box has the keyboard focus.
func (p *Panel) Focused(gtx C) bool { return p.chat != nil && p.chat.Focused(gtx) }

// NewChat starts a new conversation.
func (p *Panel) NewChat() {
	p.closeChat()
	p.start(nil)
	p.Focus()
}

// Running reports whether the agent is working.
func (p *Panel) Running() bool {
	return p.chat != nil && p.chat.Session().HasOngoingTurn()
}

func (p *Panel) reset() {
	p.generation++
	p.starting = false
	p.history.loading = false
	p.err = nil
	p.auth = nil
	p.pending = nil
	if p.chat != nil {
		p.chat.Close()
		p.chat = nil
	}
	p.documentPreview.reset()
}

func (p *Panel) closeChat() {
	if p.chat != nil {
		id := p.chat.Session().SessionID
		go func() {
			if err := p.srv.CloseACPSession(context.Background(), id); err != nil {
				log.Println("chat: close session failed: ", err)
			}
		}()
	}
	p.reset()
}

// open continues a previous conversation.
func (p *Panel) open(session *agent.ACPSession) {
	p.Focus()
	if p.chat != nil && p.chat.Session().SessionID == session.SessionID {
		return
	}
	p.closeChat()
	p.start(session)
}

// start opens a conversation in the background: a previous one, or a new one if session is
// nil.
func (p *Panel) start(session *agent.ACPSession) {
	if p.starting || p.project == "" {
		return
	}
	p.starting = true
	p.err = nil

	project, generation := p.project, p.generation
	go func() {
		opened, err := p.openSession(project, session)
		p.queue.Post(func() {
			if generation != p.generation {
				if err == nil {
					go p.srv.CloseACPSession(context.Background(), opened.SessionID)
				}
				return
			}
			p.starting = false
			if err != nil {
				log.Printf("chat: failed to open ACP session: %v", err)
				p.err = err
				p.pending = session
				return
			}
			p.chat = agentview.NewAgentChat(opened, p.srv.RefreshWindow)
			p.chat.ActiveFile = p.activeFile
		})
	}()
}

func (p *Panel) openSession(project string, session *agent.ACPSession) (*agent.ACPSession, error) {
	p.agentMu.Lock()
	defer p.agentMu.Unlock()

	if session == nil {
		return p.srv.StartACPSession(context.Background(), project)
	}

	manager := p.srv.AcpSessionManager()
	if manager == nil {
		return nil, errors.New(i18n.Translate("The assistant is not available."))
	}
	// A session can only be loaded once, so do not reuse the one of the history.
	loaded := agent.NewACPSession(session.SessionID, session.Cwd)
	loaded.UpdateInfo(session.Title(), "")
	return manager.LoadSession(context.Background(), loaded)
}

// activeFile returns the edited file relative to the project.
func (p *Panel) activeFile() string {
	file := p.srv.ActiveDocumentFile()
	if file == "" {
		return ""
	}
	rel, err := filepath.Rel(p.project, file)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}

func (p *Panel) update(gtx C) {
	if p.newBtn.Clicked(gtx) {
		p.NewChat()
	}
	if p.historyBtn.Clicked(gtx) {
		p.showHistory = !p.showHistory
		if p.showHistory {
			p.fetchHistory()
		}
	}
	if p.moreBtn.Clicked(gtx) {
		p.moreMenu.Toggle(gtx)
	}
	if p.closeBtn.Clicked(gtx) {
		p.run(keymap.ToggleAssistant)
	}
	if p.retryBtn.Clicked(gtx) {
		p.start(p.pending)
	}
	if p.configBtn.Clicked(gtx) {
		p.OpenSettings()
	}
	if p.openBtn.Clicked(gtx) {
		p.run(keymap.OpenPath)
	}

	if p.auth != nil && p.auth.Authenticated() {
		p.auth = nil
		p.start(p.pending)
	}
	// Start the agent when the panel is shown for the first time.
	if p.chat == nil && p.err == nil && !p.starting {
		p.start(nil)
	}
}

// Layout lays out the panel. A docked panel has a button to close it, as there is no tab.
func (p *Panel) Layout(gtx C, th *theme.Theme, docked bool) D {
	p.update(gtx)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return widgets.PanelHeader(gtx, th, th.Bg2, layout.Inset{Left: unit.Dp(12), Right: unit.Dp(6)}, func(gtx C) D {
				return p.layoutHeader(gtx, th, docked)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			if p.showHistory && p.project != "" {
				return p.layoutHistory(gtx, th)
			}
			return p.layoutBody(gtx, th)
		}),
	)
}

func (p *Panel) layoutHeader(gtx C, th *theme.Theme, docked bool) D {
	title := i18n.Translate("AI Assistant")
	switch {
	case p.showHistory:
		title = i18n.Translate("Conversations")
	case p.chat != nil && p.chat.Session().Title() != "":
		title = p.chat.Session().Title()
	case p.chat != nil && p.chat.AgentName() != "":
		title = p.chat.AgentName()
	}

	km := p.srv.Keymap()
	button := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string, id keymap.ID, active bool) layout.Widget {
		return func(gtx C) D {
			shortcut := ""
			if id != "" {
				shortcut = km.Label(id)
			}
			return btn.Layout(gtx, th, widgets.IconButtonStyle{
				Icon: icon, Tip: tip, Shortcut: shortcut, TipSide: layout.W, Active: active, Size: unit.Dp(24),
			})
		}
	}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx C) D { return chatIcon.Layout(gtx, th.ContrastBg, th.TextSize*1.1) }),
		layout.Flexed(1, func(gtx C) D {
			return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				lb := material.Label(th.Theme, th.TextSize, title)
				lb.Font.Weight = font.SemiBold
				lb.MaxLines = 1
				return lb.Layout(gtx)
			})
		}),
	}
	if p.project != "" {
		children = append(children,
			layout.Rigid(button(&p.newBtn, newChatIcon, i18n.Translate("New Chat"), keymap.NewChat, false)),
			layout.Rigid(button(&p.historyBtn, historyIcon, i18n.Translate("Conversations"), "", p.showHistory)),
		)
	}
	children = append(children, layout.Rigid(func(gtx C) D {
		p.moreMenu.AlignEnd = true
		p.moreMenu.Width = unit.Dp(230)
		return p.moreMenu.Layout(gtx, th, button(&p.moreBtn, moreIcon, i18n.Translate("More Actions"), "", false), p.menuItems())
	}))
	if docked {
		children = append(children, layout.Rigid(button(&p.closeBtn, closeIcon, i18n.Translate("Close"), keymap.ToggleAssistant, false)))
	}
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(2))}.Layout(gtx, children...)
}

func (p *Panel) menuItems() []widgets.MenuItem {
	if !p.moreMenu.IsOpen() {
		return nil
	}
	place := p.srv.Settings().Layout().AssistantPlace
	item := func(label string, icon *icons.SvgIcon, id keymap.ID, checked bool) widgets.MenuItem {
		return widgets.MenuItem{
			Label: label, Icon: icon, Checked: checked,
			Detail: p.srv.Keymap().Label(id), OnClick: func() { p.run(id) },
		}
	}
	return []widgets.MenuItem{
		{Label: i18n.Translate("Position")},
		item(i18n.Translate("Dock Left"), panelLeftIcon, keymap.AssistantLeft, place == settings.PlaceLeft),
		item(i18n.Translate("Dock Right"), panelRightIcon, keymap.AssistantRight, place == settings.PlaceRight),
		item(i18n.Translate("Open as Tab"), panelTabIcon, keymap.AssistantTab, place == settings.PlaceTab),
		{},
		{Label: i18n.Translate("Agent Settings"), Icon: settingsIcon, OnClick: func() { p.OpenSettings() }},
	}
}

func (p *Panel) layoutBody(gtx C, th *theme.Theme) D {
	switch {
	case p.project == "":
		return p.layoutNotice(gtx, th, i18n.Translate("Open a project to use the assistant."), widgets.MutedColor(th), func(gtx C) D {
			return widgets.ButtonStyle{Text: i18n.Translate("Open"), Primary: true}.Layout(gtx, th, &p.openBtn)
		})
	case errors.Is(p.err, agent.AuthRequiredErr):
		return p.layoutAuth(gtx, th)
	case p.err != nil:
		return p.layoutNotice(gtx, th, i18n.Translate("The assistant could not be started.")+"\n"+p.err.Error(), widgets.DangerColor,
			func(gtx C) D {
				return widgets.ButtonStyle{Text: i18n.Translate("Try Again"), Icon: retryIcon, Primary: true}.Layout(gtx, th, &p.retryBtn)
			},
			func(gtx C) D {
				return widgets.ButtonStyle{Text: i18n.Translate("Agent Settings"), Icon: settingsIcon}.Layout(gtx, th, &p.configBtn)
			},
		)
	case p.chat == nil:
		return p.layoutMessage(gtx, th, i18n.Translate("Starting AI Assistant..."), true)
	}

	if p.focus {
		p.focus = false
		p.chat.Focus(gtx)
		gtx.Execute(op.InvalidateCmd{})
	}
	return p.chat.Layout(gtx, th)
}

func (p *Panel) layoutAuth(gtx C, th *theme.Theme) D {
	if p.auth == nil {
		manager := p.srv.AcpSessionManager()
		if manager == nil || manager.AgentConn() == nil {
			p.err = errors.New(i18n.Translate("The assistant is not available."))
			return D{Size: gtx.Constraints.Max}
		}
		conn := manager.AgentConn()
		p.auth = agentview.NewAuthenticationView(conn.AgentInfo, conn.AuthMethods, manager.Authenticate, p.srv.RefreshWindow)
	}
	return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx C) D { return p.auth.Layout(gtx, th) })
}

// layoutMessage shows a text in the center.
func (p *Panel) layoutMessage(gtx C, th *theme.Theme, message string, busy bool) D {
	var widgetsBelow []layout.Widget
	if busy {
		widgetsBelow = append(widgetsBelow, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Dp(unit.Dp(20))
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(20))
			return material.Loader(th.Theme).Layout(gtx)
		})
	}
	return p.layoutNotice(gtx, th, message, widgets.MutedColor(th), widgetsBelow...)
}

func (p *Panel) layoutNotice(gtx C, th *theme.Theme, message string, fg color.NRGBA, actions ...layout.Widget) D {
	gtx.Constraints.Min = gtx.Constraints.Max
	return layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(420)))
		return layout.UniformInset(unit.Dp(20)).Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(12))}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize, message)
					lb.Color = fg
					lb.Alignment = text.Middle
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D { return widgets.Flow{Gap: unit.Dp(8)}.Layout(gtx, actions...) }),
			)
		})
	})
}
