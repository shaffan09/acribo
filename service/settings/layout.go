package settings

import "slices"

// Places where a panel can be shown.
const (
	PlaceLeft  = "left"
	PlaceRight = "right"
	// PlaceTab shows the AI assistant in the main area.
	PlaceTab = "tab"
)

// Modes of the editors for Typst files and bibliographies.
const (
	SourceMode = "source"
	VisualMode = "visual"
)

// LayoutSettings are the positions and sizes of the panels in the main window. The switch
// is saved as "true" or "false", as a zero value is replaced by the default when loading.
type LayoutSettings struct {
	baseModel

	ExplorerSide   string  `key:"explorerSide" json:"explorerSide"`
	ExplorerWidth  float32 `key:"explorerWidth" json:"explorerWidth"` // in dp
	HideSidebar    string  `key:"hideSidebar" json:"hideSidebar"`
	AssistantPlace string  `key:"assistantPlace" json:"assistantPlace"`
	AssistantWidth float32 `key:"assistantWidth" json:"assistantWidth"` // in dp
	// EditorMode is the mode for newly opened files, which is the one used last.
	EditorMode string `key:"editorMode" json:"editorMode"`
	// BibliographyMode is the same for bibliographies.
	BibliographyMode string `key:"bibliographyMode" json:"bibliographyMode"`
}

var defaultLayoutSettings = &LayoutSettings{
	ExplorerSide:   PlaceLeft,
	ExplorerWidth:  260,
	HideSidebar:    "false",
	AssistantPlace: PlaceRight,
	AssistantWidth: 380,
	EditorMode:     SourceMode,

	BibliographyMode: VisualMode,
}

func (l *LayoutSettings) Load() error { return l.load(l, defaultLayoutSettings) }

func (l *LayoutSettings) Save() error {
	if err := l.Validate(); err != nil {
		return err
	}
	return l.save(l)
}

// Validate replaces unknown values, as the file can be edited by hand.
func (l *LayoutSettings) Validate() error {
	if !slices.Contains([]string{PlaceLeft, PlaceRight}, l.ExplorerSide) {
		l.ExplorerSide = defaultLayoutSettings.ExplorerSide
	}
	if !slices.Contains([]string{PlaceLeft, PlaceRight, PlaceTab}, l.AssistantPlace) {
		l.AssistantPlace = defaultLayoutSettings.AssistantPlace
	}
	if !slices.Contains([]string{SourceMode, VisualMode}, l.EditorMode) {
		l.EditorMode = defaultLayoutSettings.EditorMode
	}
	if !slices.Contains([]string{SourceMode, VisualMode}, l.BibliographyMode) {
		l.BibliographyMode = defaultLayoutSettings.BibliographyMode
	}
	return nil
}

// ShortcutSettings are the keyboard shortcuts which differ from the defaults. It maps the
// ID of a command to its shortcuts, see the keymap package.
type ShortcutSettings struct {
	baseModel

	Bindings map[string][]string `json:"bindings"`
}

func (s *ShortcutSettings) Load() error {
	// Decoding merges into an existing map.
	s.Bindings = nil
	return s.load(s, nil)
}

func (s *ShortcutSettings) Save() error     { return s.save(s) }
func (s *ShortcutSettings) Validate() error { return nil }
