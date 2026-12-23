package settings

import (
	"context"
	"fmt"
	"image/color"
	"strings"
	"sync/atomic"

	"acribo/i18n"
	"acribo/lsp"
	"acribo/service/settings"
	"acribo/toolchain"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	gvwidget "github.com/oligo/gioview/widget"
)

// GrammarSettingsView configures the grammar checker.
type GrammarSettingsView struct {
	setting *settings.GrammarSettings
	grammar *lsp.GrammarService
	// installer is shared by all windows.
	installer *toolchain.Installer

	enabled          widget.Bool
	spellCheck       widget.Bool
	onlyCheckEnglish widget.Bool
	dialect          widget.Enum
	harperPath       gvwidget.TextField
	installBtn       widget.Clickable
	cancelBtn        widget.Clickable

	// info is loaded in background as it runs the executable.
	info        atomic.Pointer[harperInfo]
	infoLoading atomic.Bool
	infoKey     string

	isInitialized bool
	lastErr       error
}

type harperInfo struct {
	path, version string
}

func boolSetting(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func (g *GrammarSettingsView) Title() string { return i18n.Translate("Grammar") }

func (g *GrammarSettingsView) update(gtx C) {
	if !g.isInitialized {
		g.enabled.Value = g.setting.Enabled == "true"
		g.spellCheck.Value = g.setting.SpellCheck == "true"
		g.onlyCheckEnglish.Value = g.setting.OnlyCheckEnglish == "true"
		g.dialect.Value = g.setting.Dialect
		g.harperPath.SingleLine = true
		g.harperPath.SetText(g.setting.HarperPath)
		g.isInitialized = true
		return
	}

	var doUpdate bool
	if g.enabled.Update(gtx) {
		g.setting.Enabled = boolSetting(g.enabled.Value)
		doUpdate = true
	}
	if g.spellCheck.Update(gtx) {
		g.setting.SpellCheck = boolSetting(g.spellCheck.Value)
		doUpdate = true
	}
	if g.onlyCheckEnglish.Update(gtx) {
		g.setting.OnlyCheckEnglish = boolSetting(g.onlyCheckEnglish.Value)
		doUpdate = true
	}
	if g.dialect.Update(gtx) {
		g.setting.Dialect = g.dialect.Value
		doUpdate = true
	}
	if g.harperPath.Changed() || g.harperPath.Submitted() {
		g.setting.HarperPath = strings.TrimSpace(g.harperPath.Text())
		doUpdate = true
	}
	if doUpdate {
		g.lastErr = g.setting.Save()
	}

	if g.installBtn.Clicked(gtx) {
		g.installer.Install(toolchain.Harper)
	}
	if g.cancelBtn.Clicked(gtx) {
		g.installer.Cancel(toolchain.Harper)
	}
}

// loadInfo refreshes the info after the state of the checker or the path has changed.
func (g *GrammarSettingsView) loadInfo() {
	status, _ := g.grammar.Status()
	customPath := g.setting.HarperPath
	key := fmt.Sprintf("%d|%t|%s", status, g.installer.State(toolchain.Harper).Running, customPath)
	if key == g.infoKey || !g.infoLoading.CompareAndSwap(false, true) {
		return
	}

	g.infoKey = key
	go func() {
		path, version := lsp.HarperInfo(context.Background(), customPath)
		g.info.Store(&harperInfo{path: path, version: version})
		g.infoLoading.Store(false)
		g.grammar.Refresh()
	}()
}

func (g *GrammarSettingsView) Layout(gtx C, th *theme.Theme) D {
	g.update(gtx)
	g.loadInfo()

	dialects := make([]layout.FlexChild, 0, len(settings.GrammarDialects))
	for _, dialect := range settings.GrammarDialects {
		dialects = append(dialects, layout.Rigid(
			material.RadioButton(th.Theme, &g.dialect, dialect, dialect).Layout))
	}

	return layout.Flex{
		Axis: layout.Vertical,
	}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			if g.lastErr != nil {
				return misc.LayoutErrorLabel(gtx, th, g.lastErr)
			}
			return D{}
		}),

		layout.Rigid(func(gtx C) D {
			return settingItem{}.Layout(gtx, th, i18n.Translate("Grammar Checker"),
				i18n.Translate("Acribo uses Harper to check English spelling and grammar in Typst, Markdown and text files. It runs on your computer, your documents are never uploaded."),
				func(gtx C) D { return g.layoutInstall(gtx, th) })
		}),

		layout.Rigid(func(gtx C) D {
			return settingItem{}.Layout(gtx, th, i18n.Translate("Enable Grammar Check"),
				i18n.Translate("When checked, spelling and grammar issues are underlined in the editor."),
				material.Switch(th.Theme, &g.enabled, "Enable grammar check").Layout)
		}),

		layout.Rigid(func(gtx C) D {
			return settingItem{}.Layout(gtx, th, i18n.Translate("English Dialect"),
				i18n.Translate("Set the variety of English used in your documents."),
				func(gtx C) D {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, dialects...)
				})
		}),

		layout.Rigid(func(gtx C) D {
			return settingItem{}.Layout(gtx, th, i18n.Translate("Spell Check"),
				i18n.Translate("When checked, unknown words are reported in addition to grammar issues."),
				material.Switch(th.Theme, &g.spellCheck, "Enable spell check").Layout)
		}),

		layout.Rigid(func(gtx C) D {
			return settingItem{}.Layout(gtx, th, i18n.Translate("Only Check English Text"),
				i18n.Translate("When checked, sentences that do not look like English are skipped. Enable it for documents written in multiple languages."),
				material.Switch(th.Theme, &g.onlyCheckEnglish, "Only check English text").Layout)
		}),

		layout.Rigid(func(gtx C) D {
			return settingItem{}.Layout(gtx, th, i18n.Translate("External Harper Path"),
				i18n.Translate("Specifies a path to your own version of the harper-ls executable. Leave it empty to use the installed one."),
				func(gtx C) D {
					g.harperPath.Alignment = text.Start
					return g.harperPath.Layout(gtx, th, "")
				})
		}),
	)
}

func (g *GrammarSettingsView) layoutInstall(gtx C, th *theme.Theme) D {
	state := g.installer.State(toolchain.Harper)
	harper := toolchain.Get(toolchain.Harper)
	_, canInstall := harper.Asset()
	status, statusErr := g.grammar.Status()
	info := g.info.Load()

	label := func(txt string) layout.FlexChild {
		return layout.Rigid(material.Label(th.Theme, th.TextSize, txt).Layout)
	}
	button := func(btn *widget.Clickable, txt string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			style := material.Button(th.Theme, btn, txt)
			style.TextSize = th.TextSize
			style.Inset = layout.UniformInset(unit.Dp(6))
			return style.Layout(gtx)
		})
	}
	spacer := layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout)

	var children []layout.FlexChild
	switch {
	case state.Running:
		children = append(children,
			label(i18n.Translate("Downloading... %s", fmt.Sprintf("%d%%", int(state.Progress*100)))),
			spacer,
			button(&g.cancelBtn, i18n.Translate("Cancel")))
	case info == nil:
		return D{Size: gtx.Constraints.Min}
	case info.path != "":
		version := info.version
		if version == "" {
			version = info.path
		}
		children = append(children, label(version))
	case canInstall:
		children = append(children,
			button(&g.installBtn, i18n.Translate("Install Harper")),
			spacer,
			label(i18n.Translate("Version %s, about 16 MB, downloaded from GitHub", harper.Version)))
	default:
		children = append(children, label(i18n.Translate("There is no Harper download for this platform. Please set the path of the harper-ls executable below.")))
	}

	err := state.Err
	if err == nil && status == lsp.GrammarFailed {
		err = statusErr
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
		}),
		layout.Rigid(func(gtx C) D {
			return layoutErrorLabel(gtx, th, err)
		}),
	)
}

func layoutErrorLabel(gtx C, th *theme.Theme, err error) D {
	if err != nil {
		return layout.Inset{
			Top:    unit.Dp(10),
			Bottom: unit.Dp(10),
			Left:   unit.Dp(15),
			Right:  unit.Dp(15),
		}.Layout(gtx, func(gtx C) D {
			label := material.Label(th.Theme, th.TextSize*0.8, err.Error())
			label.Color = color.NRGBA{R: 255, A: 255}
			label.Alignment = text.Middle
			return label.Layout(gtx)
		})
	} else {
		return layout.Dimensions{}
	}
}
