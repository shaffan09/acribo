package view

import (
	"encoding/json"
	"image"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/coder/acp-go-sdk"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/agent"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

var (
	toolcallIcon = icons.NewSvgIcon(icons.Hammer)
	checkIcon    = icons.NewSvgIcon(icons.Check)
	failedIcon   = icons.NewSvgIcon(icons.X)

	toolKindIcons = map[acp.ToolKind]*icons.SvgIcon{
		acp.ToolKindRead:    icons.NewSvgIcon(icons.FileText),
		acp.ToolKindEdit:    icons.NewSvgIcon(icons.Pencil),
		acp.ToolKindDelete:  icons.NewSvgIcon(icons.Trash),
		acp.ToolKindMove:    icons.NewSvgIcon(icons.ArrowLeftRight),
		acp.ToolKindSearch:  icons.NewSvgIcon(icons.Search),
		acp.ToolKindExecute: icons.NewSvgIcon(icons.Terminal),
		acp.ToolKindThink:   thoughtIcon,
		acp.ToolKindFetch:   icons.NewSvgIcon(icons.ExternalLink),
	}
)

type ToolCallStyle struct {
	session    *agent.ACPSession
	msg        *chatMessage
	diffs      map[int]*diffView
	selection  widget.Selectable
	mdBock     markdownBlock
	card       CardStyle
	terminal   TerminalStyle
	inputCard  CardStyle
	outputCard CardStyle
}

func (t *ToolCallStyle) Layout(gtx C, th *theme.Theme, msg chatMessage) D {
	if msg.Kind != msgToolCall || msg.ToolCall == nil {
		return D{}
	}

	t.msg = &msg
	t.card.Icon = toolcallIcon
	if icon, ok := toolKindIcons[msg.ToolCall.Kind]; ok {
		t.card.Icon = icon
	}
	return t.card.Layout(gtx, th,
		func(gtx C) D { return t.layoutHeader(gtx, th) },
		func(gtx C) D { return t.layoutExtraContent(gtx, th) },
	)
}

func (t *ToolCallStyle) layoutHeader(gtx C, th *theme.Theme) D {
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			title := material.Label(th.Theme, th.TextSize, t.msg.Content)
			title.MaxLines = 1
			return title.Layout(gtx)
		}),
		layout.Rigid(func(gtx C) D { return toolcallStatusWidget(gtx, th, t.msg.ToolCall.Status) }),
	)
}

func (t *ToolCallStyle) layoutExtraContent(gtx C, th *theme.Theme) D {
	tc := t.msg.ToolCall
	children := []layout.FlexChild{}

	for i, content := range tc.Content {
		switch {
		case content.Content != nil:
			children = append(children, layout.Rigid(func(gtx C) D { return t.layoutContentBlock(gtx, th, content.Content) }))
		case content.Diff != nil:
			children = append(children, layout.Rigid(func(gtx C) D { return t.layoutContentDiff(gtx, th, i, content.Diff) }))
		case content.Terminal != nil:
			children = append(children, layout.Rigid(func(gtx C) D {
				gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(260)))
				return t.layoutTerminal(gtx, th, content.Terminal)
			}))
		}
	}

	raw := func(card *CardStyle, title string, value any) {
		text := prettyRawJSON(value)
		if value == nil || text == "" {
			return
		}
		card.Plain = true
		children = append(children, layout.Rigid(func(gtx C) D {
			return card.Layout(gtx, th,
				func(gtx C) D {
					label := material.Label(th.Theme, th.TextSize*0.9, title)
					label.Color = widgets.MutedColor(th)
					return label.Layout(gtx)
				},
				func(gtx C) D {
					label := material.Label(th.Theme, th.TextSize*0.85, truncate(text, maxRawLength))
					label.Font.Typeface = "monospace"
					return label.Layout(gtx)
				},
			)
		}))
	}
	raw(&t.inputCard, i18n.Translate("Raw Input"), tc.RawInput)
	raw(&t.outputCard, i18n.Translate("Raw Output"), tc.RawOutput)

	if len(children) == 0 {
		label := material.Label(th.Theme, th.TextSize*0.9, i18n.Translate("No details."))
		label.Color = widgets.FaintColor(th)
		return label.Layout(gtx)
	}
	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx, children...)
}

// maxRawLength limits the length of raw data, as laying out a long text is slow.
const maxRawLength = 8000

var (
	markdownContentTools = []acp.ToolKind{
		acp.ToolKindFetch,
	}
)

func (t *ToolCallStyle) layoutContentBlock(gtx C, th *theme.Theme, content *acp.ToolCallContentContent) D {
	if content == nil {
		return D{}
	}
	text := extractText(content.Content)
	if text == "" {
		return D{}
	}

	if slices.Contains(markdownContentTools, t.msg.ToolCall.Kind) {
		return t.mdBock.Layout(gtx, th, []byte(text))
	}

	label := material.Label(th.Theme, th.TextSize, text)
	label.State = &t.selection
	label.LineHeightScale = 1.5
	return label.Layout(gtx)
}

func (t *ToolCallStyle) layoutContentDiff(gtx C, th *theme.Theme, index int, content *acp.ToolCallContentDiff) D {
	if t.diffs == nil {
		t.diffs = make(map[int]*diffView)
	}
	view := t.diffs[index]
	if view == nil || view.source != content {
		view = newDiffView(content)
		t.diffs[index] = view
	}

	path := content.Path
	if t.session != nil {
		if rel, err := filepath.Rel(t.session.Cwd, path); err == nil && filepath.IsLocal(rel) {
			path = rel
		}
	}
	return view.Layout(gtx, th, path)
}

// prettyRawJSON formats a raw tool call value as indented JSON. If the value is
// a JSON string, it is parsed and re-formatted; otherwise it is marshaled directly.
func prettyRawJSON(raw any) string {
	if raw == nil {
		return ""
	}
	if s, ok := raw.(string); ok {
		// Try to unmarshal as JSON so we can pretty-print the structure.
		var v any
		if err := json.Unmarshal([]byte(s), &v); err == nil {
			raw = v
		}
	}
	b, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return ""
	}
	return string(b)
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return strings.ToValidUTF8(s[:maxLen], "") + "…"
}

func (t *ToolCallStyle) layoutTerminal(gtx C, th *theme.Theme, content *acp.ToolCallContentTerminal) D {
	if content == nil {
		return D{}
	}

	if t.session == nil {
		label := material.Label(th.Theme, th.TextSize, i18n.Translate("Terminal: %s", content.TerminalId))
		label.Color = misc.WithAlpha(th.Fg, 0x60)
		return label.Layout(gtx)
	}

	terminal := t.session.GetTerminal(content.TerminalId)

	if terminal == nil {
		label := material.Label(th.Theme, th.TextSize, i18n.Translate("Terminal: %s", content.TerminalId))
		label.Color = misc.WithAlpha(th.Fg, 0x60)
		return label.Layout(gtx)
	}

	return t.terminal.Layout(gtx, th, terminal)
}

// toolcallStatusWidget shows the state of a tool call.
func toolcallStatusWidget(gtx C, th *theme.Theme, status acp.ToolCallStatus) D {
	switch status {
	case acp.ToolCallStatusCompleted:
		return checkIcon.Layout(gtx, widgets.SuccessColor, th.TextSize*1.1)
	case acp.ToolCallStatusFailed:
		return failedIcon.Layout(gtx, widgets.DangerColor, th.TextSize*1.1)
	default:
		size := gtx.Sp(th.TextSize)
		gtx.Constraints = layout.Exact(image.Pt(size, size))
		loader := material.Loader(th.Theme)
		if status != acp.ToolCallStatusInProgress {
			loader.Color = widgets.FaintColor(th)
		}
		return loader.Layout(gtx)
	}
}
