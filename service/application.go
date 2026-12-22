package service

import (
	"context"
	"log"
	"path/filepath"
	"slices"
	"sync"
	"time"

	gvimage "github.com/oligo/gioview/image"

	"looz.ws/typstify/keymap"
	"looz.ws/typstify/service/bus"
	"looz.ws/typstify/service/net"
	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/utils"
	"looz.ws/typstify/version"
)

// Application is the state shared by all windows: the settings, the recent projects, and
// the knowledge which window has opened which project. Everything else belongs to the
// ServiceFacade of a window.
type Application struct {
	ctx      context.Context
	settings *settings.Settings
	store    *workspaceStore
	update   func() *net.ReleaseInfo

	mu       sync.Mutex
	services []*ServiceFacade
	// projects maps the opened projects to their window. A project is opened in one window
	// only, as the windows would share the language server and overwrite their state.
	projects   map[string]*ServiceFacade
	openWindow func(path string)
}

func NewApplication(ctx context.Context) *Application {
	eventbus := bus.NewEventBus(ctx, false)
	app := newApplication(ctx, eventbus, settings.NewSettings(eventbus))
	app.registerDevice()
	return app
}

func newApplication(ctx context.Context, eventbus *bus.EventBus, st *settings.Settings) *Application {
	app := &Application{
		ctx:      ctx,
		settings: st,
		store:    newWorkspaceStore(st.General().RootDir),
		projects: make(map[string]*ServiceFacade),
	}
	app.update = sync.OnceValue(app.checkUpdate)

	// The settings can be changed in any window.
	eventbus.Subscribe(app, "application.onSettingUpdate", bus.TopicSettingsUpdated, func(topic string, data interface{}) {
		for _, s := range app.windows() {
			s.eventbus.Emit(topic, data)
		}
	})
	return app
}

func (app *Application) Settings() *settings.Settings { return app.settings }

func (app *Application) windows() []*ServiceFacade {
	app.mu.Lock()
	defer app.mu.Unlock()
	return slices.Clone(app.services)
}

// NewService returns the services of a new window. They have to be closed with the window.
func (app *Application) NewService() *ServiceFacade {
	s := newService(app)
	app.mu.Lock()
	defer app.mu.Unlock()
	app.services = append(app.services, s)
	return s
}

func (app *Application) remove(s *ServiceFacade) {
	app.mu.Lock()
	defer app.mu.Unlock()
	app.services = slices.DeleteFunc(app.services, func(other *ServiceFacade) bool { return other == s })
	app.releaseLocked(s)
}

func (app *Application) releaseLocked(s *ServiceFacade) {
	for dir, owner := range app.projects {
		if owner == s {
			delete(app.projects, dir)
		}
	}
}

// claim reserves the project for the window. It returns false if another window has it.
func (app *Application) claim(s *ServiceFacade, dir string) bool {
	app.mu.Lock()
	defer app.mu.Unlock()
	dir = filepath.Clean(dir)
	if owner := app.projects[dir]; owner != nil && owner != s {
		return false
	}
	app.releaseLocked(s)
	app.projects[dir] = s
	return true
}

func (app *Application) release(s *ServiceFacade) {
	app.mu.Lock()
	defer app.mu.Unlock()
	app.releaseLocked(s)
}

// ShowProject brings the window which has opened the project of path to the front, and
// opens path in it. It returns false if there is none.
func (app *Application) ShowProject(path string) bool {
	app.mu.Lock()
	owner := app.projects[projectOf(path)]
	app.mu.Unlock()
	if owner == nil || owner.show == nil {
		return false
	}
	owner.show(path)
	return true
}

// projectOf returns the folder which is opened as the project of a file or a folder.
func projectOf(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if exists, isDir := utils.CheckFileExists(path); exists && !isDir {
		return filepath.Dir(path)
	}
	return filepath.Clean(path)
}

// OnOpenWindow sets the function which opens a new window, and path in it if it is not
// empty.
func (app *Application) OnOpenWindow(open func(path string)) {
	app.mu.Lock()
	defer app.mu.Unlock()
	app.openWindow = open
}

// OpenWindow opens a new window, with a file or a folder if path is not empty. If its
// project is already open, that window is used instead.
func (app *Application) OpenWindow(path string) {
	if path != "" && app.ShowProject(path) {
		return
	}
	app.mu.Lock()
	open := app.openWindow
	app.mu.Unlock()
	if open == nil {
		log.Println("new windows are not supported")
		return
	}
	open(path)
}

// Close releases the shared state. All windows have to be closed before.
func (app *Application) Close() {
	gvimage.ClearCache()
	app.store.Close()
}

// newKeymap returns the shortcuts for a window. Changes are saved for all windows.
func (app *Application) newKeymap() *keymap.Keymap {
	km := keymap.New(app.settings.Shortcuts().Bindings)
	km.OnChange(func(overrides map[string][]string) error {
		shortcuts := app.settings.Shortcuts()
		shortcuts.Bindings = overrides
		return shortcuts.Save()
	})
	return km
}

func (app *Application) registerDevice() {
	api := net.NewRemote()
	go func(dev settings.Device) {
		req := &net.DeviceInfo{
			DeviceID:   dev.ID,
			Hostname:   dev.Hostname,
			OS:         dev.OS,
			Platform:   dev.Platform,
			AppVersion: version.BinVersion,
		}

		tz, _ := time.Now().Zone()
		req.Timezone = tz

		err := api.RegisterDevice(req)
		if err != nil {
			log.Println("Register device failed: ", err)
		}
	}(app.settings.General().GetDeviceInfo())

}

func (app *Application) checkUpdate() *net.ReleaseInfo {
	api := net.NewRemote()
	device := app.settings.General().GetDeviceInfo()
	release, err := api.CheckUpdate(&net.UpdateCheckReq{
		DeviceID:       device.ID,
		CurrentVersion: version.BinVersion,
		UseBeta:        false,
	})

	if err != nil {
		log.Println("check update failed: ", err)
		return nil
	}

	latestVer := utils.ParseVersion(release.AppVersion)
	currentVer := utils.ParseVersion(version.BinVersion)

	if latestVer == nil {
		return nil
	}
	if currentVer == nil {
		return release
	}

	if currentVer.Compare(latestVer) < 0 {
		return release
	}

	return nil
}
