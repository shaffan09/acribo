package keymap

// ID identifies a command. IDs are stored in the settings file, so they must not change.
type ID string

// Scope defines where the shortcuts of a command are active.
type Scope uint8

const (
	// Global commands are available in the whole window.
	Global Scope = iota
	// Editor commands require a focused text editor.
	Editor
	// Visual commands require a focused visual editor. There they replace global shortcuts,
	// while the editor commands are available too.
	Visual
)

const (
	SearchFiles      ID = "search.files"
	SearchText       ID = "search.text"
	ReplaceInProject ID = "search.replace"
	CommandPalette   ID = "search.commands"

	OpenPath            ID = "file.open"
	OpenPathInNewWindow ID = "file.openInNewWindow"
	CloseProject        ID = "project.close"
	NewWindow           ID = "window.new"
	CloseWindow         ID = "window.close"
	NewFile             ID = "file.new"
	NewProject          ID = "project.new"
	CloseTab            ID = "tab.close"
	NextTab             ID = "tab.next"
	PrevTab             ID = "tab.previous"
	Export              ID = "document.export"
	Import              ID = "document.import"
	ShowHistory         ID = "document.history"

	ToggleExplorer  ID = "view.explorer"
	ToggleOutline   ID = "view.outline"
	ToggleSidebar   ID = "view.sidebar"
	ToggleAssistant ID = "view.assistant"
	TogglePreview   ID = "view.preview"
	ToggleConsole   ID = "view.console"
	ToggleProblems  ID = "view.problems"
	ShowWords       ID = "view.words"
	OpenPackages    ID = "view.packages"
	OpenSettings    ID = "view.settings"
	OpenShortcuts   ID = "view.shortcuts"

	ToggleReferences ID = "view.references"
	ToggleChanges    ID = "view.changes"
	ToggleComments   ID = "view.comments"

	MoveExplorer   ID = "layout.explorer.switchSide"
	AssistantLeft  ID = "layout.assistant.left"
	AssistantRight ID = "layout.assistant.right"
	AssistantTab   ID = "layout.assistant.tab"
	NewChat        ID = "assistant.newChat"

	ShowTour          ID = "help.tour"
	InstallComponents ID = "help.components"

	Save       ID = "editor.save"
	Find       ID = "editor.find"
	QuickFix   ID = "editor.quickFix"
	Suggest    ID = "editor.suggest"
	ToggleWrap ID = "editor.toggleWrap"
	ToggleLock ID = "editor.toggleLock"

	InsertFormula ID = "editor.formula"
	ToggleVisual  ID = "editor.toggleVisual"

	InsertCitation ID = "editor.citation"
	AddComment     ID = "editor.comment"
	AddReference   ID = "references.add"

	Bold   ID = "visual.bold"
	Italic ID = "visual.italic"

	Underline ID = "visual.underline"
	MoveUp    ID = "visual.moveUp"
	MoveDown  ID = "visual.moveDown"
	MoveLeft  ID = "visual.moveLeft"
	MoveRight ID = "visual.moveRight"
	Duplicate ID = "visual.duplicate"
)

// Command is an action which can be bound to shortcuts. Title and Category are
// translated when they are displayed.
type Command struct {
	ID       ID
	Category string
	Title    string
	Scope    Scope
	Defaults []string
}

// Commands returns all commands in the order in which they are displayed.
func Commands() []Command { return commands }

// Lookup returns the command with the given ID.
func Lookup(id ID) (Command, bool) {
	for _, cmd := range commands {
		if cmd.ID == id {
			return cmd, true
		}
	}
	return Command{}, false
}

// wrapChord is Alt+Z like in other editors, but that types a character on macOS.
func wrapChord() string {
	if isMac {
		return "mod+alt+z"
	}
	return "alt+z"
}

var commands = []Command{
	{SearchFiles, "Search", "Search Files", Global, []string{"mod+p"}},
	{SearchText, "Search", "Search Text in Project", Global, []string{"mod+shift+f"}},
	{ReplaceInProject, "Search", "Replace in Project", Global, []string{"mod+alt+f"}},
	{CommandPalette, "Search", "Show All Commands", Global, []string{"mod+shift+p", "f1"}},

	{OpenPath, "File", "Open File or Folder", Global, []string{"mod+o"}},
	{OpenPathInNewWindow, "File", "Open File or Folder in New Window", Global, nil},
	{NewFile, "File", "New File", Global, []string{"mod+n"}},
	{NewProject, "File", "New Project", Global, []string{"mod+alt+n"}},
	{CloseProject, "File", "Close Project", Global, []string{"mod+k f"}},
	{NewWindow, "File", "New Window", Global, []string{"mod+shift+n"}},
	{CloseWindow, "File", "Close Window", Global, []string{"mod+shift+w"}},
	{CloseTab, "File", "Close Tab", Global, []string{"mod+w"}},
	{NextTab, "File", "Next Tab", Global, []string{"ctrl+tab", "mod+shift+]"}},
	{PrevTab, "File", "Previous Tab", Global, []string{"ctrl+shift+tab", "mod+shift+["}},
	{Export, "File", "Export Document", Global, []string{"mod+e"}},
	{Import, "File", "Import Document", Global, nil},
	{ShowHistory, "File", "Show Version History", Global, []string{"mod+shift+h"}},

	{ToggleExplorer, "View", "Toggle File Explorer", Global, []string{"mod+shift+e"}},
	{ToggleOutline, "View", "Toggle Outline", Global, []string{"mod+shift+o"}},
	{ToggleReferences, "View", "Toggle References", Global, []string{"mod+shift+r"}},
	{ToggleComments, "View", "Toggle Comments", Global, []string{"mod+shift+k"}},
	{ToggleChanges, "View", "Toggle Changes", Global, []string{"mod+shift+g"}},
	{ToggleSidebar, "View", "Toggle Sidebar", Global, []string{"mod+b"}},
	{ToggleAssistant, "View", "Toggle AI Assistant", Global, []string{"mod+l"}},
	{TogglePreview, "View", "Toggle Preview", Global, []string{"mod+shift+v"}},
	{ToggleConsole, "View", "Toggle Console", Global, []string{"mod+j", "ctrl+`"}},
	{ToggleProblems, "View", "Toggle Problems", Global, []string{"mod+shift+j"}},
	{ShowWords, "View", "Word Count and Goal", Global, nil},
	{OpenPackages, "View", "Open Package Center", Global, []string{"mod+shift+x"}},
	{OpenSettings, "View", "Open Settings", Global, []string{"mod+,"}},
	{OpenShortcuts, "View", "Open Keyboard Shortcuts", Global, nil},

	{MoveExplorer, "Layout", "Move Explorer to the Other Side", Global, nil},
	{AssistantLeft, "Layout", "Dock AI Assistant Left", Global, nil},
	{AssistantRight, "Layout", "Dock AI Assistant Right", Global, nil},
	{AssistantTab, "Layout", "Open AI Assistant as Tab", Global, nil},
	{NewChat, "Layout", "New AI Assistant Chat", Global, nil},

	{ShowTour, "Help", "Show Tour", Global, nil},
	{InstallComponents, "Help", "Install Components", Global, nil},

	{Save, "Editor", "Save", Editor, []string{"mod+s"}},
	{Find, "Editor", "Find and Replace", Editor, []string{"mod+f"}},
	{QuickFix, "Editor", "Quick Fix", Editor, []string{"mod+.", "mod+;"}},
	{Suggest, "Editor", "Trigger Suggestions", Editor, []string{"ctrl+space"}},
	{ToggleWrap, "Editor", "Toggle Line Wrap", Editor, []string{wrapChord()}},
	{ToggleLock, "Editor", "Toggle Read-Only", Editor, nil},
	{InsertFormula, "Editor", "Insert or Edit Formula", Editor, []string{"mod+shift+m"}},
	{InsertCitation, "Editor", "Insert or Edit Citation", Global, []string{"mod+shift+c"}},
	{AddComment, "Editor", "Add Comment", Global, []string{"mod+alt+m"}},
	{AddReference, "Editor", "Add Reference", Global, nil},
	{ToggleVisual, "Editor", "Switch between Source and Visual Editor", Global, []string{"mod+alt+e"}},

	{Bold, "Visual Editor", "Bold", Visual, []string{"mod+b"}},
	{Italic, "Visual Editor", "Italic", Visual, []string{"mod+i"}},
	{Underline, "Visual Editor", "Underline", Visual, []string{"mod+u"}},
	{MoveUp, "Visual Editor", "Move Block or Row Up", Visual, []string{"mod+alt+up"}},
	{MoveDown, "Visual Editor", "Move Block or Row Down", Visual, []string{"mod+alt+down"}},
	{MoveLeft, "Visual Editor", "Move Column Left", Visual, []string{"mod+alt+left"}},
	{MoveRight, "Visual Editor", "Move Column Right", Visual, []string{"mod+alt+right"}},
	{Duplicate, "Visual Editor", "Duplicate Block or Row", Visual, []string{"mod+d"}},
}
