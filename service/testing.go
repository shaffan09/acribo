package service

import (
	"context"

	"looz.ws/typstify/service/bus"
	"looz.ws/typstify/service/settings"
)

// NewServiceForTest returns the services of a single window, see NewApplicationForTest.
func NewServiceForTest(ctx context.Context, rootDir string) (*ServiceFacade, error) {
	app, err := NewApplicationForTest(ctx, rootDir)
	if err != nil {
		return nil, err
	}
	s := app.NewService()
	s.closed = app.Close
	return s, nil
}

// NewApplicationForTest returns an application which stores its data in rootDir and does
// not access the network. It must not be used by other code than tests.
func NewApplicationForTest(ctx context.Context, rootDir string) (*Application, error) {
	eventbus := bus.NewEventBus(ctx, false)
	st := settings.NewSettingsForTest(rootDir, eventbus)

	general := st.General()
	general.RootDir = rootDir
	general.CheckUpdate = "false"
	if err := general.Save(); err != nil {
		return nil, err
	}
	return newApplication(ctx, eventbus, st), nil
}

// NewWorkspaceServiceForTest returns a service which stores its data in dataDir, and a
// function to close it.
func NewWorkspaceServiceForTest(dataDir string, eventbus *bus.EventBus) (*WorkspaceService, func()) {
	store := newWorkspaceStore(dataDir)
	ws := newWorkspaceService(store, eventbus)
	return ws, func() {
		ws.Close()
		store.Close()
	}
}
