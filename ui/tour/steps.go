package tour

import (
	"acribo/i18n"
	"acribo/keymap"
)

type step struct {
	target Target
	title  func() string
	texts  []paragraph
}

type paragraph struct {
	text func() string
	// command is the one whose shortcut is shown below the text, if it is not empty.
	command keymap.ID
}

var steps = []step{
	{
		Window,
		func() string { return i18n.Translate("Welcome to Acribo") },
		[]paragraph{{text: func() string {
			return i18n.Translate("Write documents with Typst and see the result while you type. This short tour shows you the most important parts of the window.")
		}}},
	},
	{
		Sidebar,
		func() string { return i18n.Translate("Your project") },
		[]paragraph{{text: func() string {
			return i18n.Translate("A project is a folder with your documents, images and bibliographies. Its files are listed here. The bar at the side switches to the outline of the document.")
		}}},
	},
	{
		Editor,
		func() string { return i18n.Translate("Write here") },
		[]paragraph{{text: func() string {
			return i18n.Translate("A line starting with = is a heading, *stars* make text bold and $dollar signs$ enclose formulas. Suggestions appear while you type, and your changes are saved automatically.")
		}}},
	},
	{
		EditorHeader,
		func() string { return i18n.Translate("Without code") },
		[]paragraph{{text: func() string {
			return i18n.Translate("The button with the pen opens the visual editor. It shows headings, tables, images and formulas instead of their code. Switch whenever you like, both edit the same text.")
		}, command: keymap.ToggleVisual}},
	},
	{
		Preview,
		func() string { return i18n.Translate("Live preview") },
		[]paragraph{{text: func() string {
			return i18n.Translate("The pages are updated while you type. Click on a text in the preview to jump to its place in the editor.")
		}, command: keymap.TogglePreview}},
	},
	{
		PreviewButton,
		func() string { return i18n.Translate("Live preview") },
		[]paragraph{{text: func() string {
			return i18n.Translate("This button shows the pages of your document, which are updated while you type.")
		}, command: keymap.TogglePreview}},
	},
	{
		SearchButton,
		func() string { return i18n.Translate("Find everything") },
		[]paragraph{
			{func() string { return i18n.Translate("Search for files and text in your project.") }, keymap.SearchFiles},
			{func() string { return i18n.Translate("The same window lists all commands of Acribo.") }, keymap.CommandPalette},
		},
	},
	{
		Actions,
		func() string { return i18n.Translate("Export and get help") },
		[]paragraph{
			{func() string { return i18n.Translate("Export your document as PDF or images.") }, keymap.Export},
			{func() string {
				return i18n.Translate("The AI assistant answers questions and edits your documents. It is only started when you open it.")
			}, keymap.ToggleAssistant},
		},
	},
	{
		SettingsButton,
		func() string { return i18n.Translate("Make it yours") },
		[]paragraph{
			{func() string {
				return i18n.Translate("Change the theme, the fonts and all keyboard shortcuts in the settings.")
			}, keymap.OpenSettings},
			{text: func() string {
				return i18n.Translate("You can repeat this tour from the welcome page or with the command “Show Tour”.")
			}},
		},
	},
}
