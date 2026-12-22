package view

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"slices"
	"strings"
	"sync"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/coder/acp-go-sdk"
	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/agent"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var (
	sparklesIcon = icons.NewSvgIcon(icons.Sparkles)
	sendIcon     = icons.NewSvgIcon(icons.ArrowUp)
	stopIcon     = icons.NewSvgIcon(icons.Square)
	toEndIcon    = icons.NewSvgIcon(icons.ArrowDown)
	plusIcon     = icons.NewSvgIcon(icons.Plus)
)

var _ agent.SessionUpdateSubsciber = (*AgentChat)(nil)

// permissionState tracks a pending permission request with clickable option buttons.
type permissionState struct {
	request agent.PermissionGrantRequest
	buttons []widget.Clickable
}

type messageStyle interface {
	Layout(gtx C, th *theme.Theme, msg chatMessage) D
}

// AgentChat renders a chat conversation with an ACP agent.
type AgentChat struct {
	session   *agent.ACPSession
	ctxCancel context.CancelFunc

	// mu guards messages and pendingPerm, which are updated by the agent.
	mu            sync.Mutex
	messages      []chatMessage
	pendingPerm   *permissionState
	invalidate    func()
	messageStyles []messageStyle

	list widget.List
	// short is set if all messages are visible, so that they are aligned to the top.
	short bool
	// toEnd requests to scroll to the last message.
	toEnd    bool
	toEndBtn widget.Clickable

	inputEditor *InputBox
	sendBtn     widgets.IconButton
	contextBtn  widget.Clickable
	suggestions [3]widget.Clickable
	configStyle SessionConfigStyle

	// ActiveFile returns the path of the edited file relative to the project, which can be
	// added to the message. It is empty if there is none.
	ActiveFile func() string
	MaxWidth   unit.Dp
}

func (v *AgentChat) update(gtx C) {
	if v.inputEditor.Update(gtx) {
		v.doSend()
	}
	if v.sendBtn.Clicked(gtx) {
		if v.isPromptRunning() {
			v.stop()
		} else {
			v.doSend()
		}
	}
	if v.toEndBtn.Clicked(gtx) {
		v.toEnd = true
	}
	if v.contextBtn.Clicked(gtx) {
		v.inputEditor.Mention(v.activeFile())
		v.Focus(gtx)
	}
	for i := range v.suggestions {
		if v.suggestions[i].Clicked(gtx) {
			v.inputEditor.SetText(suggestionTexts()[i])
			end := v.inputEditor.Len()
			v.inputEditor.SetCaret(end, end)
			v.Focus(gtx)
		}
	}
}

// stop cancels the running turn, including a pending question.
func (v *AgentChat) stop() {
	v.mu.Lock()
	v.pendingPerm = nil
	v.mu.Unlock()

	go func() {
		if err := v.session.Cancel(context.Background()); err != nil {
			log.Println("chat: cancel failed: ", err)
		}
		v.invalidate()
	}()
}

func (v *AgentChat) activeFile() string {
	if v.ActiveFile == nil {
		return ""
	}
	return v.ActiveFile()
}

// Focus moves the keyboard focus to the message box.
func (v *AgentChat) Focus(gtx C) {
	gtx.Execute(key.FocusCmd{Tag: v.inputEditor.Editor})
}

// Focused reports whether the message box has the keyboard focus.
func (v *AgentChat) Focused(gtx C) bool { return gtx.Focused(v.inputEditor.Editor) }

func (v *AgentChat) Layout(gtx C, th *theme.Theme) D {
	v.update(gtx)

	width := gtx.Constraints.Max.X
	padding := unit.Dp(12)
	if width-2*gtx.Dp(padding) > gtx.Dp(v.MaxWidth) {
		padding = gtx.Metric.PxToDp((width - gtx.Dp(v.MaxWidth)) / 2)
	}
	inset := layout.Inset{Left: padding, Right: padding}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D { return v.layoutMessages(gtx, th, inset) }),
		layout.Rigid(func(gtx C) D {
			// The rigid child is laid out first, so do not change the inset of the messages.
			inputInset := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(12), Left: padding, Right: padding}
			return inputInset.Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return v.layoutPermission(gtx, th) }),
					layout.Rigid(func(gtx C) D { return v.layoutInput(gtx, th) }),
				)
			})
		}),
	)
}

// AgentName returns the name of the agent to display.
func (v *AgentChat) AgentName() string {
	if !v.session.Active() {
		return ""
	}
	info := v.session.Conn().AgentInfo
	if info.Title != nil && *info.Title != "" {
		return *info.Title
	}
	return info.Name
}

func (v *AgentChat) layoutMessages(gtx C, th *theme.Theme, inset layout.Inset) D {
	v.mu.Lock()
	defer v.mu.Unlock()

	if len(v.messages) == 0 {
		return v.layoutEmpty(gtx, th, inset)
	}

	count := len(v.messages)
	if v.isPromptRunning() && v.pendingPerm == nil {
		count++
	}

	// The list follows new messages unless the user has scrolled up.
	if v.toEnd {
		v.toEnd = false
		v.list.Position.BeforeEnd = false
	}
	v.list.ScrollToEnd = !v.short

	size := gtx.Constraints.Max
	gtx.Constraints.Min = size
	list := material.List(th.Theme, &v.list)
	list.AnchorStrategy = material.Overlay
	list.Track.MajorPadding, list.Track.MinorPadding = unit.Dp(2), unit.Dp(2)
	list.Indicator.MinorWidth = unit.Dp(6)
	list.Indicator.Color = widgets.LineColor(th)
	list.Indicator.HoverColor = widgets.FaintColor(th)
	list.Layout(gtx, count, func(gtx C, index int) D {
		return inset.Layout(gtx, func(gtx C) D {
			if index == len(v.messages) {
				return v.layoutWorking(gtx, th)
			}
			return v.layoutMessage(gtx, th, index)
		})
	})

	pos := v.list.Position
	short := pos.First == 0 && pos.Count == count && pos.OffsetLast > 0
	if short != v.short {
		// The alignment has to change, starting with the next frame.
		v.short = short
		v.toEnd = true
		v.list.Position = layout.Position{}
		gtx.Execute(op.InvalidateCmd{})
	} else if !short && pos.BeforeEnd {
		v.layoutToEnd(gtx, th)
	}
	return D{Size: size}
}

// layoutToEnd shows a button to scroll to the last message.
func (v *AgentChat) layoutToEnd(gtx C, th *theme.Theme) {
	layout.S.Layout(gtx, func(gtx C) D {
		return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
			return v.toEndBtn.Layout(gtx, func(gtx C) D {
				size := image.Pt(gtx.Dp(unit.Dp(28)), gtx.Dp(unit.Dp(28)))
				widgets.FillRounded(gtx, size, unit.Dp(14), th.Bg)
				if v.toEndBtn.Hovered() {
					widgets.FillRounded(gtx, size, unit.Dp(14), widgets.HoverColor(th))
				}
				widgets.StrokeRounded(gtx, size, unit.Dp(14), unit.Dp(1), widgets.LineColor(th))
				gtx.Constraints = layout.Exact(size)
				return layout.Center.Layout(gtx, func(gtx C) D { return toEndIcon.Layout(gtx, th.Fg, th.TextSize*1.1) })
			})
		})
	})
}

func (v *AgentChat) layoutWorking(gtx C, th *theme.Theme) D {
	return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return toolcallStatusWidget(gtx, th, acp.ToolCallStatusInProgress) }),
			layout.Rigid(func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize, i18n.Translate("Working..."))
				lb.Color = widgets.MutedColor(th)
				return lb.Layout(gtx)
			}),
		)
	})
}

func suggestionTexts() [3]string {
	return [3]string{
		i18n.Translate("Summarize this document"),
		i18n.Translate("Improve the writing of the current section"),
		i18n.Translate("Find and fix the compile errors"),
	}
}

// layoutEmpty shows what the assistant can be used for.
func (v *AgentChat) layoutEmpty(gtx C, th *theme.Theme, inset layout.Inset) D {
	gtx.Constraints.Min = gtx.Constraints.Max
	return layout.Center.Layout(gtx, func(gtx C) D {
		return inset.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(360)))
			children := []layout.FlexChild{
				layout.Rigid(func(gtx C) D { return sparklesIcon.Layout(gtx, th.ContrastBg, th.TextSize*2) }),
				layout.Rigid(func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize*1.2, i18n.Translate("What should we work on?"))
					lb.Font.Weight = font.SemiBold
					lb.Alignment = text.Middle
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize*0.95, i18n.Translate("Type @ to mention a file and / to use a command."))
					lb.Color = widgets.MutedColor(th)
					lb.Alignment = text.Middle
					return lb.Layout(gtx)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			}
			for i, suggestion := range suggestionTexts() {
				children = append(children, layout.Rigid(func(gtx C) D {
					return widgets.ButtonStyle{Text: suggestion}.Layout(gtx, th, &v.suggestions[i])
				}))
			}
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx, children...)
		})
	})
}

func (v *AgentChat) layoutMessage(gtx C, th *theme.Theme, index int) D {
	// The list may start with a later message, so the styles of the previous ones have to
	// be created too.
	for len(v.messageStyles) <= index {
		v.messageStyles = append(v.messageStyles, v.newStyle(v.messages[len(v.messageStyles)].Kind))
	}
	return v.messageStyles[index].Layout(gtx, th, v.messages[index])
}

func (v *AgentChat) newStyle(kind msgKind) messageStyle {
	switch kind {
	case msgUser:
		return &UserMsgStyle{}
	case msgAgent:
		return &AgentMsgStyle{}
	case msgThought:
		return &ThoughtMsgStyle{}
	case msgToolCall:
		return &ToolCallStyle{session: v.session}
	case msgPlan:
		return &PlanMsgStyle{}
	case msgError:
		return &ErrorMsgStyle{}
	default:
		panic(fmt.Sprintf("unknown message: %v", kind))
	}
}

// layoutInput lays out the message box with the options of the agent below.
func (v *AgentChat) layoutInput(gtx C, th *theme.Theme) D {
	border := widgets.LineColor(th)
	if gtx.Focused(v.inputEditor.Editor) {
		border = th.ContrastBg
	}

	card := widgets.CardStyle{Fill: th.Bg, Border: border, Radius: widgets.RadiusLarge, Inset: layout.UniformInset(unit.Dp(6))}
	return card.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return v.inputEditor.Layout(gtx, th) }),
			layout.Rigid(func(gtx C) D { return v.layoutContext(gtx, th) }),
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.End, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						return widgets.Expand(gtx, func(gtx C) D { return v.configStyle.Layout(gtx, th) })
					}),
					layout.Rigid(func(gtx C) D { return v.layoutUsage(gtx, th) }),
					layout.Rigid(func(gtx C) D { return v.layoutSend(gtx, th) }),
				)
			}),
		)
	})
}

// layoutContext offers to mention the edited file.
func (v *AgentChat) layoutContext(gtx C, th *theme.Theme) D {
	file := v.activeFile()
	if !v.inputEditor.CanMention(file) {
		return D{}
	}
	return layout.Inset{Left: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = 0
		return v.contextBtn.Layout(gtx, func(gtx C) D {
			card := widgets.CardStyle{
				Border: widgets.LineColor(th), Radius: widgets.Radius,
				Inset: layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2), Left: unit.Dp(6), Right: unit.Dp(8)},
			}
			if v.contextBtn.Hovered() {
				card.Fill = widgets.HoverColor(th)
			}
			return card.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return plusIcon.Layout(gtx, widgets.MutedColor(th), th.TextSize*0.9) }),
					layout.Rigid(func(gtx C) D {
						lb := material.Label(th.Theme, th.TextSize*0.9, file)
						lb.Color = widgets.MutedColor(th)
						lb.MaxLines = 1
						return lb.Layout(gtx)
					}),
				)
			})
		})
	})
}

// layoutUsage shows how much of the context window is used.
func (v *AgentChat) layoutUsage(gtx C, th *theme.Theme) D {
	usage := v.session.Usage()
	if usage.Size <= 0 {
		return D{}
	}
	return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
		percent := float64(usage.Used) * 100 / float64(usage.Size)
		label := material.Label(th.Theme, th.TextSize*0.85, i18n.Translate("%.0f%% used", percent))
		label.Color = widgets.FaintColor(th)
		label.MaxLines = 1
		return label.Layout(gtx)
	})
}

func (v *AgentChat) layoutSend(gtx C, th *theme.Theme) D {
	icon, tip, enabled := sendIcon, i18n.Translate("Send"), v.canSend()
	if v.isPromptRunning() {
		icon, tip, enabled = stopIcon, i18n.Translate("Stop"), true
	}

	size := image.Pt(gtx.Dp(unit.Dp(28)), gtx.Dp(unit.Dp(28)))
	fill, fg := th.ContrastBg, th.ContrastFg
	if !enabled {
		gtx = gtx.Disabled()
		fill, fg = widgets.HoverColor(th), widgets.FaintColor(th)
	}
	widgets.FillRounded(gtx, size, unit.Dp(14), fill)
	return v.sendBtn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, TipSide: layout.W, Size: unit.Dp(28), Color: fg})
}

func (v *AgentChat) layoutPermission(gtx C, th *theme.Theme) D {
	v.mu.Lock()
	defer v.mu.Unlock()
	perm := v.pendingPerm
	if perm == nil {
		return D{}
	}

	for i := range perm.buttons {
		if perm.buttons[i].Clicked(gtx) {
			optionID := perm.request.Req.Options[i].OptionId
			go func() { perm.request.ResponseChan <- optionID }()
			v.pendingPerm = nil
			gtx.Execute(op.InvalidateCmd{})
			return D{}
		}
	}
	return PermissionGrantPopup{Perm: perm}.Layout(gtx, th)
}

func (v *AgentChat) isPromptRunning() bool { return v.session.HasOngoingTurn() }

func (v *AgentChat) canSend() bool { return strings.TrimSpace(v.inputEditor.Text()) != "" }

func (v *AgentChat) doSend() {
	blocks := v.inputEditor.Blocks()
	idx := slices.IndexFunc(blocks, func(blk acp.ContentBlock) bool { return blk.Text != nil })
	if idx < 0 {
		return
	}
	v.inputEditor.SetText("")

	// Echo the user message locally so it appears immediately.
	v.append(chatMessage{Kind: msgUser, Content: blocks[idx].Text.Text})
	v.toEnd = true
	v.invalidate()

	go func() {
		resp, err := v.session.Prompt(context.Background(), blocks...)
		switch {
		case errors.Is(err, agent.ErrPromptBuffered):
			log.Printf("prompt buffered")
		case err != nil:
			v.append(chatMessage{Kind: msgError, Content: err.Error()})
			log.Printf("chat: prompt error: %v", err)
		default:
			log.Printf("prompt turn finished, reason: %s", resp.StopReason)
		}
		v.invalidate()
	}()
}

func (v *AgentChat) append(msg chatMessage) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.messages = append(v.messages, msg)
}

func (v *AgentChat) Session() *agent.ACPSession {
	return v.session
}

// Close cancels the subscription context.
func (v *AgentChat) Close() {
	if v.ctxCancel != nil {
		v.ctxCancel()
	}
}

// NewAgentChat creates a chat view and subscribes to session updates. After an update,
// invalidate is called to request a new frame.
func NewAgentChat(session *agent.ACPSession, invalidate func()) *AgentChat {
	ctx, cancel := context.WithCancel(context.Background())

	chat := &AgentChat{
		session:     session,
		ctxCancel:   cancel,
		invalidate:  invalidate,
		short:       true,
		list:        widget.List{List: layout.List{Axis: layout.Vertical}},
		MaxWidth:    unit.Dp(760),
		configStyle: SessionConfigStyle{Session: session, Invalidate: invalidate},
		inputEditor: newInputBox(session),
	}
	session.SubscribeUpdates(ctx, chat)
	return chat
}

func itoa(n int) string { return fmt.Sprint(n) }
