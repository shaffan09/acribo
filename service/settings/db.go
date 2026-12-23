package settings

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"acribo/service/bus"
)

type Settings struct {
	store    *settingsStore
	eventbus *bus.EventBus

	general    *GeneralSettings
	editor     *EditorSettings
	typst      *TypstSettings
	lsp        *LspSettings
	tpix       *TpixSettings
	acpAgent   *AcpAgentSettings
	grammar    *GrammarSettings
	layout     *LayoutSettings
	shortcut   *ShortcutSettings
	onboarding *OnboardingSettings
}

const (
	appDirName = "acribo"
	// legacyAppDirName is the directory of Typstify, the application Acribo is based on.
	legacyAppDirName = "typstify"
)

// ConfigRoot returns the directory where the settings and app data are stored. It is
// created by NewSettings.
func ConfigRoot() string {
	return filepath.Join(userConfigDir(), appDirName)
}

func userConfigDir() string {
	path, err := os.UserConfigDir()
	if err != nil {
		log.Println("Cannot determine system config dir, use user home instead.", err)
		if home, err2 := os.UserHomeDir(); err2 == nil {
			path = home
		}
	}
	return path
}

func NewSettings(bus *bus.EventBus) *Settings {
	st, err := openSettings(filepath.Join(userConfigDir(), legacyAppDirName), ConfigRoot(), bus)
	if err != nil {
		log.Fatalln("init failed: ", err)
	}
	return st
}

// openSettings creates root if necessary, with the data of legacyDir if that exists. The tour
// is shown to everyone who starts Acribo for the first time.
func openSettings(legacyDir, root string, bus *bus.EventBus) (*Settings, error) {
	_, err := os.Lstat(root)
	isNew := errors.Is(err, fs.ErrNotExist)
	if err := migrateAppData(legacyDir, root); err != nil {
		log.Printf("copy the data of Typstify failed: %v", err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}

	st := newSettings(root, bus)
	if isNew {
		onboarding := st.Onboarding()
		onboarding.Tour = TourPending
		if err := onboarding.Save(); err != nil {
			log.Printf("save settings failed: %v", err)
		}
	}
	return st, nil
}

func newSettings(rootDir string, bus *bus.EventBus) *Settings {
	return &Settings{
		store:    newSettingsStore(rootDir),
		eventbus: bus,
	}
}

func (s *Settings) Close() {
}

func (s *Settings) General() *GeneralSettings {
	if s.general == nil {
		s.general = &GeneralSettings{
			baseModel: s.initModel("general"),
		}
	}

	s.general.Load()
	return s.general
}

func (s *Settings) Editor() *EditorSettings {
	if s.editor == nil {
		s.editor = &EditorSettings{
			baseModel: s.initModel("editor"),
		}
	}

	s.editor.Load()

	return s.editor
}

func (s *Settings) Typst() *TypstSettings {
	if s.typst == nil {
		s.typst = &TypstSettings{
			baseModel: s.initModel("typst"),
		}
	}

	s.typst.Load()
	return s.typst
}

func (s *Settings) Lsp() *LspSettings {
	if s.lsp == nil {
		s.lsp = &LspSettings{
			baseModel: s.initModel("lsp"),
		}
	}

	s.lsp.Load()
	return s.lsp
}

func (s *Settings) Tpix() *TpixSettings {
	if s.tpix == nil {
		s.tpix = &TpixSettings{
			baseModel: s.initModel("tpix"),
		}
	}

	s.tpix.Load()
	return s.tpix
}

func (s *Settings) AcpAgent() *AcpAgentSettings {
	if s.acpAgent == nil {
		s.acpAgent = &AcpAgentSettings{
			baseModel: s.initModel("acpAgent"),
		}
	}

	s.acpAgent.Load()
	return s.acpAgent
}

func (s *Settings) Grammar() *GrammarSettings {
	if s.grammar == nil {
		s.grammar = &GrammarSettings{
			baseModel: s.initModel("grammar"),
		}
	}

	s.grammar.Load()
	return s.grammar
}

func (s *Settings) Layout() *LayoutSettings {
	if s.layout == nil {
		s.layout = &LayoutSettings{
			baseModel: s.initModel("layout"),
		}
	}

	s.layout.Load()
	s.layout.Validate()
	return s.layout
}

func (s *Settings) Shortcuts() *ShortcutSettings {
	if s.shortcut == nil {
		s.shortcut = &ShortcutSettings{
			baseModel: s.initModel("shortcuts"),
		}
	}

	s.shortcut.Load()
	return s.shortcut
}

func (s *Settings) Onboarding() *OnboardingSettings {
	if s.onboarding == nil {
		s.onboarding = &OnboardingSettings{
			baseModel: s.initModel("onboarding"),
		}
	}

	s.onboarding.Load()
	return s.onboarding
}

func (s *Settings) initModel(name string) baseModel {
	return baseModel{name: name, store: s.store, onSave: func(model Model) {
		if s.eventbus != nil {
			s.eventbus.Emit(bus.TopicSettingsUpdated, model)
		}
	}}
}
