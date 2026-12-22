package assistant

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
	gvwidget "github.com/oligo/gioview/widget"
	"github.com/sahilm/fuzzy"
	"looz.ws/typstify/agent"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

var searchIcon = icons.NewSvgIcon(icons.Search)

// history shows the previous conversations of the project.
type history struct {
	sessions []*agent.ACPSession
	matches  []*agent.ACPSession
	loading  bool
	err      error

	clicks []widget.Clickable
	list   widget.List
	search gvwidget.TextField
}

// fetchHistory loads the conversations in the background.
func (p *Panel) fetchHistory() {
	if p.history.loading || p.project == "" {
		return
	}
	p.history.loading = true
	p.history.err = nil

	project, generation := p.project, p.generation
	go func() {
		sessions, err := p.listSessions(project)
		p.queue.Post(func() {
			if generation != p.generation {
				return
			}
			p.history.loading = false
			p.history.err = err
			p.history.sessions = sessions
			p.history.filter()
		})
	}()
}

func (p *Panel) listSessions(project string) ([]*agent.ACPSession, error) {
	p.agentMu.Lock()
	defer p.agentMu.Unlock()

	manager := p.srv.AcpSessionManager()
	if manager == nil {
		return nil, errors.New(i18n.Translate("The assistant is not available."))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	sessions, err := manager.ListSessions(ctx, project)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(sessions, func(a, b *agent.ACPSession) int { return b.UpdatedAt().Compare(a.UpdatedAt()) })
	return sessions, nil
}

type sessionTitles []*agent.ACPSession

func (s sessionTitles) String(i int) string { return sessionTitle(s[i]) }
func (s sessionTitles) Len() int            { return len(s) }

func sessionTitle(session *agent.ACPSession) string {
	if title := strings.TrimSpace(session.Title()); title != "" {
		return title
	}
	return session.SessionID
}

func (h *history) filter() {
	pattern := strings.TrimSpace(h.search.Text())
	if pattern == "" {
		h.matches = h.sessions
		return
	}
	h.matches = nil
	for _, match := range fuzzy.FindFrom(pattern, sessionTitles(h.sessions)) {
		h.matches = append(h.matches, h.sessions[match.Index])
	}
}

func (p *Panel) layoutHistory(gtx C, th *theme.Theme) D {
	h := &p.history
	if h.search.Changed() {
		h.filter()
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.UniformInset(unit.Dp(10)).Layout(gtx, func(gtx C) D {
				h.search.Leading = func(gtx C) D { return searchIcon.Layout(gtx, widgets.FaintColor(th), th.TextSize) }
				h.search.Alignment = text.Start
				h.search.SingleLine = true
				h.search.Padding = unit.Dp(6)
				return h.search.Layout(gtx, th, i18n.Translate("Search conversations"))
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			switch {
			case h.loading:
				return p.layoutMessage(gtx, th, i18n.Translate("Loading conversations..."), true)
			case h.err != nil:
				return p.layoutMessage(gtx, th, h.err.Error(), false)
			case len(h.matches) == 0:
				return p.layoutMessage(gtx, th, i18n.Translate("No conversations found."), false)
			}

			for len(h.clicks) < len(h.matches) {
				h.clicks = append(h.clicks, widget.Clickable{})
			}
			h.list.Axis = layout.Vertical
			return h.list.List.Layout(gtx, len(h.matches), func(gtx C, i int) D {
				session := h.matches[i]
				if h.clicks[i].Clicked(gtx) {
					p.open(session)
				}
				return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
					return p.layoutSession(gtx, th, &h.clicks[i], session)
				})
			})
		}),
	)
}

func (p *Panel) layoutSession(gtx C, th *theme.Theme, click *widget.Clickable, session *agent.ACPSession) D {
	current := p.chat != nil && p.chat.Session().SessionID == session.SessionID
	inset := layout.Inset{Top: unit.Dp(7), Bottom: unit.Dp(7), Left: unit.Dp(8), Right: unit.Dp(8)}
	return widgets.Row(gtx, th, click, current, inset, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(2))}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize, sessionTitle(session))
				lb.MaxLines = 1
				if current {
					lb.Font.Weight = font.Medium
				}
				return lb.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				if session.UpdatedAt().IsZero() {
					return D{}
				}
				lb := material.Label(th.Theme, th.TextSize*0.85, relativeTime(gtx.Now, session.UpdatedAt()))
				lb.Color = widgets.FaintColor(th)
				return lb.Layout(gtx)
			}),
		)
	})
}

func relativeTime(now, t time.Time) string {
	switch age := now.Sub(t); {
	case age < time.Minute:
		return i18n.Translate("Just now")
	case age < time.Hour:
		return i18n.Translate("%d min ago", int(age.Minutes()))
	case age < 24*time.Hour:
		return i18n.Translate("%d h ago", int(age.Hours()))
	default:
		return t.Local().Format("2006-01-02 15:04")
	}
}
