package editor

import (
	"io"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/menu"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gvcode"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/widgets"
)

func EditorMenuOptions(gtx C, editor *TextEditor) [][]menu.MenuOption {
	options := editorMenuOptions(gtx, editor)
	if editor.listeners.OnEditFormula != nil {
		options[0] = append(options[0], menu.MenuOption{
			OnClicked: func() error {
				editor.editFormula(editor.offsetAt(editor.contextClickPos))
				return nil
			},

			Layout: func(gtx C, th *theme.Theme) D {
				return layoutOption(gtx, th, i18n.Translate("Insert or Edit Formula"), editor.keymap().Label(keymap.InsertFormula))
			},
		})
	}
	if editor.grammar != nil {
		options[0] = append(options[0], menu.MenuOption{
			OnClicked: func() error {
				editor.ShowQuickFix(editor.offsetAt(editor.contextClickPos))
				return nil
			},

			Layout: func(gtx C, th *theme.Theme) D {
				return layoutOption(gtx, th, i18n.Translate("Quick Fix"), editor.keymap().Label(keymap.QuickFix))
			},
		})
	}
	return options
}

func editorMenuOptions(gtx C, editor *TextEditor) [][]menu.MenuOption {
	return [][]menu.MenuOption{
		{
			// copy
			{
				OnClicked: func() error {
					selectedTxt := editor.state.SelectedText()
					if selectedTxt != "" {
						gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(selectedTxt))})
					}
					return nil
				},

				Layout: func(gtx C, th *theme.Theme) D {
					return layoutOption(gtx, th, i18n.Translate("Copy"), textShortcut("C"))
				},
			},
			// cut
			{
				OnClicked: func() error {
					selectedTxt := editor.state.SelectedText()
					if selectedTxt != "" {
						gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(selectedTxt))})
						editor.state.Delete(1)
					}
					return nil
				},

				Layout: func(gtx C, th *theme.Theme) D {
					return layoutOption(gtx, th, i18n.Translate("Cut"), textShortcut("X"))
				},
			},
			// paste
			{
				OnClicked: func() error {
					if editor.state.Mode() != gvcode.ModeReadOnly {
						// the other part is in editor processKey method.
						gtx.Execute(clipboard.ReadCmd{Tag: editor.state})
						gtx.Execute(op.InvalidateCmd{})
					}
					return nil
				},

				Layout: func(gtx C, th *theme.Theme) D {
					return layoutOption(gtx, th, i18n.Translate("Paste"), textShortcut("V"))
				},
			},
			// search & replace
			{
				OnClicked: func() error {
					editor.searchbar.Show(gtx)
					return nil
				},

				Layout: func(gtx C, th *theme.Theme) D {
					return layoutOption(gtx, th, i18n.Translate("Find & Replace"), editor.keymap().Label(keymap.Find))
				},
			},
			// Lock & Unlock
			{
				OnClicked: func() error {
					editor.toggleLock()
					return nil
				},

				Layout: func(gtx C, th *theme.Theme) D {
					label := i18n.Translate("Lock")
					if editor.state.Mode() == gvcode.ModeReadOnly {
						label = i18n.Translate("Unlock")
					}
					return layoutOption(gtx, th, label, editor.keymap().Label(keymap.ToggleLock))
				},
			},
			// wrap line
			{
				OnClicked: func() error {
					editor.toggleWrap()
					return nil
				},

				Layout: func(gtx C, th *theme.Theme) D {
					label := i18n.Translate("Unwrap Lines")
					if !editor.wrapLine {
						label = i18n.Translate("Wrap Lines")
					}
					return layoutOption(gtx, th, label, editor.keymap().Label(keymap.ToggleWrap))
				},
			},
		},
	}
}

// textShortcut returns the label of a shortcut which is handled by all text fields.
func textShortcut(name key.Name) string {
	return keymap.Chord{Modifiers: key.ModShortcut, Name: name}.Label()
}

func layoutOption(gtx C, th *theme.Theme, name string, shortcut string) D {
	return layout.Flex{
		Axis:      layout.Horizontal,
		Alignment: layout.Middle,
		Spacing:   layout.SpaceBetween,
	}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return material.Label(th.Theme, th.TextSize, name).Layout(gtx)
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(20)}.Layout),
		layout.Rigid(func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.9, shortcut)
			lb.Color = widgets.FaintColor(th)
			return lb.Layout(gtx)
		}),
	)
}
