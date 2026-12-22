package view

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/coder/acp-go-sdk"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gvcode"
	"github.com/oligo/gvcode/addons/completion"
	gvcolor "github.com/oligo/gvcode/color"
	"github.com/oligo/gvcode/textstyle/syntax"
	"github.com/sahilm/fuzzy"

	"looz.ws/typstify/agent"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/widgets"
)

type InputBox struct {
	rootDir string
	*gvcode.Editor
	completion gvcode.Completion
	cmdPopup   *completion.CompletionPopup
	rsPopup    *completion.CompletionPopup
	submit     bool
}

func newInputBox(session *agent.ACPSession) *InputBox {
	ed := &gvcode.Editor{}

	ed.WithOptions(
		gvcode.WrapLine(true),
		gvcode.WithSoftTab(true),
		gvcode.WithCornerRadius(unit.Dp(4)),
		gvcode.WithTabWidth(2),
	)

	cm := &completion.DefaultCompletion{Editor: ed}
	cmdCompletor := &commandCompletor{session: session}
	rsCompletor := &resourceCompletor{session: session}

	cmdPopup := completion.NewCompletionPopup(ed, cm)
	rsPopup := completion.NewCompletionPopup(ed, cm)
	cm.AddCompletor(rsCompletor, rsPopup)
	cm.AddCompletor(cmdCompletor, cmdPopup)

	ed.WithOptions(gvcode.WithAutoCompletion(cm))

	b := &InputBox{
		rootDir:    session.Cwd,
		Editor:     ed,
		completion: cm,
		cmdPopup:   cmdPopup,
		rsPopup:    rsPopup,
	}

	// Enter sends the message, and Shift+Enter starts a new line. While the completion popup
	// is visible, it registers its own handlers which take precedence.
	for _, name := range []key.Name{key.NameReturn, key.NameEnter} {
		ed.RegisterCommand(b, key.Filter{Name: name, Optional: key.ModShift},
			func(gtx layout.Context, evt key.Event) gvcode.EditorEvent {
				if evt.Modifiers.Contain(key.ModShift) {
					ed.Insert("\n")
					return gvcode.ChangeEvent{}
				}
				b.submit = true
				return nil
			})
	}

	return b
}

func (b *InputBox) Update(gtx C) bool {
	for {
		_, ok := b.Editor.Update(gtx)
		if !ok {
			break
		}
	}

	submitted := b.submit
	b.submit = false
	return submitted
}

func (b *InputBox) Layout(gtx C, th *theme.Theme) D {
	cs := syntax.ColorScheme{}
	cs.Background = gvcolor.MakeColor(th.Bg)
	cs.Foreground = gvcolor.MakeColor(th.Fg)
	cs.SelectColor = gvcolor.MakeColor(th.ContrastBg).MulAlpha(th.SelectedAlpha)
	b.Editor.WithOptions(
		gvcode.WithFont(font.Font{Typeface: th.Face}),
		gvcode.WithTextSize(th.TextSize),
		gvcode.WithTextAlignment(text.Start),
		gvcode.WithLineHeight(0, 1.5),
		gvcode.WithColorScheme(cs),
	)

	// The box grows with the text. The popup is drawn inside of it, so it needs space too.
	lineHeight := int(float32(gtx.Sp(th.TextSize)) * 1.5)
	height := max(b.Editor.TextView().FullDimensions().Size.Y+lineHeight/4, 2*lineHeight)
	height = min(height, 10*lineHeight)
	if b.completion.IsActive() {
		height = max(height, gtx.Dp(unit.Dp(240)))
	}
	inset := gtx.Dp(unit.Dp(6))
	gtx.Constraints.Max.Y = min(height+2*inset, gtx.Constraints.Max.Y)
	popupSize := image.Pt(
		min(gtx.Constraints.Max.X-2*inset, gtx.Dp(unit.Dp(420))),
		max(gtx.Constraints.Max.Y-2*inset-2*lineHeight, lineHeight),
	)
	b.cmdPopup.Theme = th.Theme
	b.cmdPopup.Size = popupSize
	b.cmdPopup.TextSize = th.TextSize
	b.rsPopup.Theme = th.Theme
	b.rsPopup.Size = popupSize
	b.rsPopup.TextSize = th.TextSize

	return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx C) D {
		macro := op.Record(gtx.Ops)
		label := material.Label(th.Theme, th.TextSize, i18n.Translate("Ask anything about your document"))
		label.Color = widgets.FaintColor(th)
		label.MaxLines = 1
		label.LineHeightScale = 1.5
		_ = label.Layout(gtx)
		call := macro.Stop()

		editorDims := b.Editor.Layout(gtx, th.Shaper)
		if b.Editor.Len() == 0 {
			call.Add(gtx.Ops)
		}
		return editorDims
	})
}

// CanMention reports whether a file can be added to the message.
func (b *InputBox) CanMention(path string) bool {
	return mentionablePath.MatchString(path) && !strings.Contains(b.Text(), "@"+path)
}

// Mention adds a file to the message.
func (b *InputBox) Mention(path string) {
	if !b.CanMention(path) {
		return
	}
	text := b.Text()
	if text != "" && !strings.HasSuffix(text, " ") && !strings.HasSuffix(text, "\n") {
		text += " "
	}
	b.SetText(text + "@" + path + " ")
	end := b.Len()
	b.SetCaret(end, end)
}

// mentionablePath matches the paths which are recognized by resourceMentionPattern.
var mentionablePath = regexp.MustCompile(`^[\w\.\-\/]+$`)

var resourceMentionPattern = regexp.MustCompile(`(?:^|\s)@([\w\.\-\/]+)(?:\s|$)`)

// Parse user input to extract text and resource-mentions into different ACP content blocks.
// Example input:  @hello.typ Please fix @main.typ and editor successfully resolves it @hello.typ
func (b *InputBox) Blocks() []acp.ContentBlock {
	text := strings.TrimSpace(b.Text())
	if len(text) == 0 {
		return nil
	}

	blocks := make([]acp.ContentBlock, 0)

	blocks = append(blocks, acp.TextBlock(text))

	resourceMatches := resourceMentionPattern.FindAllStringSubmatch(text, -1)
	if len(resourceMatches) == 0 {
		return blocks
	}

	resourceMap := make(map[string]bool)

	for _, match := range resourceMatches {
		if len(match) <= 1 {
			continue
		}

		resPath := match[1] // the capture group
		absResPath, err := filepath.Abs(filepath.Join(b.rootDir, resPath))
		if err != nil {
			continue
		}
		if _, exists := resourceMap[absResPath]; exists {
			continue
		}

		blocks = append(blocks, acp.ResourceLinkBlock(resPath, fmt.Sprintf("file://%s", absResPath)))
		resourceMap[absResPath] = true
	}

	return blocks
}

var _ gvcode.Completor = (*commandCompletor)(nil)
var _ gvcode.Completor = (*resourceCompletor)(nil)

type commandCompletor struct {
	session *agent.ACPSession
}

func (c *commandCompletor) Trigger() gvcode.Trigger {
	return gvcode.Trigger{
		Characters: []string{"/"},
		Policy:     completion.ExplicitTriggerPolicy{},
	}
}

func (c *commandCompletor) Suggest(ctx gvcode.CompletionContext) []gvcode.CompletionCandidate {
	if c.session == nil {
		return nil
	}
	commands := c.session.AvailableCommands()
	candidates := make([]gvcode.CompletionCandidate, 0, len(commands))
	for _, cmd := range commands {
		candidates = append(candidates, gvcode.CompletionCandidate{
			Label:       "/" + cmd.Name,
			TextEdit:    gvcode.TextEdit{NewText: cmd.Name},
			Description: cmd.Description,
			Kind:        "snippet",
		})
	}
	return candidates
}

func (c *commandCompletor) FilterAndRank(pattern string, candidates []gvcode.CompletionCandidate) []gvcode.CompletionCandidate {
	if pattern == "" {
		return candidates
	}
	filtered := candidates[:0]
	lower := strings.ToLower(pattern)
	for _, cand := range candidates {
		if strings.Contains(strings.ToLower(cand.Label), lower) {
			filtered = append(filtered, cand)
		}
	}
	return filtered
}

type resourceCompletor struct {
	session *agent.ACPSession
}

func (r *resourceCompletor) Trigger() gvcode.Trigger {
	return gvcode.Trigger{
		Characters: []string{"@"},
		Policy:     completion.ExplicitTriggerPolicy{},
	}
}

func (r *resourceCompletor) Suggest(ctx gvcode.CompletionContext) []gvcode.CompletionCandidate {
	if r.session == nil {
		return nil
	}

	root := r.session.Cwd
	candidates := []gvcode.CompletionCandidate{}

	err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil || path == root {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
			return nil
		}

		resourcePath := filepath.ToSlash(rel)
		kind := "file"
		if e.IsDir() {
			kind = "folder"
			resourcePath += "/"
		}
		candidates = append(candidates, gvcode.CompletionCandidate{
			Label:    resourcePath,
			TextEdit: gvcode.TextEdit{NewText: resourcePath},
			Kind:     kind,
		})
		return nil
	})
	if err != nil {
		return nil
	}
	return candidates
}

type resourceCandidateSource struct {
	candidates []gvcode.CompletionCandidate
}

func (src *resourceCandidateSource) String(i int) string {
	return src.candidates[i].Label
}

func (src *resourceCandidateSource) Len() int {
	return len(src.candidates)
}

func (r *resourceCompletor) FilterAndRank(pattern string, candidates []gvcode.CompletionCandidate) []gvcode.CompletionCandidate {
	if pattern == "" {
		return candidates
	}

	pattern = strings.ToLower(strings.TrimLeft(strings.ReplaceAll(pattern, "\\", "/"), "/"))
	if pattern == "" || strings.Contains(pattern, "..") {
		return nil
	}

	matches := fuzzy.FindFrom(pattern, &resourceCandidateSource{candidates: candidates})
	filtered := make([]gvcode.CompletionCandidate, 0, len(matches))
	for _, match := range matches {
		filtered = append(filtered, candidates[match.Index])
	}
	return filtered
}
