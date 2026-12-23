package search

import "looz.ws/typstify/i18n"

// CommandTexts returns the translated categories and titles of all commands. They are
// translated by variables elsewhere, so gotext finds them only here.
func CommandTexts() []string {
	return []string{
		i18n.Translate("Search"),
		i18n.Translate("Search Files"),
		i18n.Translate("Search Text in Project"),
		i18n.Translate("Show All Commands"),
		i18n.Translate("File"),
		i18n.Translate("Open File or Folder"),
		i18n.Translate("Open File or Folder in New Window"),
		i18n.Translate("New File"),
		i18n.Translate("New Project"),
		i18n.Translate("Close Project"),
		i18n.Translate("New Window"),
		i18n.Translate("Close Window"),
		i18n.Translate("Close Tab"),
		i18n.Translate("Next Tab"),
		i18n.Translate("Previous Tab"),
		i18n.Translate("Export Document"),
		i18n.Translate("View"),
		i18n.Translate("Toggle File Explorer"),
		i18n.Translate("Toggle Outline"),
		i18n.Translate("Toggle Sidebar"),
		i18n.Translate("Toggle AI Assistant"),
		i18n.Translate("Toggle Preview"),
		i18n.Translate("Toggle Console"),
		i18n.Translate("Open Package Center"),
		i18n.Translate("Open Settings"),
		i18n.Translate("Open Keyboard Shortcuts"),
		i18n.Translate("Layout"),
		i18n.Translate("Move Explorer to the Other Side"),
		i18n.Translate("Dock AI Assistant Left"),
		i18n.Translate("Dock AI Assistant Right"),
		i18n.Translate("Open AI Assistant as Tab"),
		i18n.Translate("New AI Assistant Chat"),
		i18n.Translate("Editor"),
		i18n.Translate("Save"),
		i18n.Translate("Find and Replace"),
		i18n.Translate("Quick Fix"),
		i18n.Translate("Trigger Suggestions"),
		i18n.Translate("Toggle Line Wrap"),
		i18n.Translate("Toggle Read-Only"),
		i18n.Translate("Insert or Edit Formula"),
		i18n.Translate("Switch between Source and Visual Editor"),
		i18n.Translate("Visual Editor"),
		i18n.Translate("Bold"),
		i18n.Translate("Italic"),
	}
}
