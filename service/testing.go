package service

import (
	"context"

	"looz.ws/typstify/service/bus"
	"looz.ws/typstify/service/settings"
)

// NewServiceForTest returns a service which stores its data in rootDir and does not access
// the network. It must not be used by other code than tests.
func NewServiceForTest(ctx context.Context, rootDir string) (*ServiceFacade, error) {
	eventbus := bus.NewEventBus(ctx, false)
	st := settings.NewSettingsForTest(rootDir, eventbus)

	general := st.General()
	general.RootDir = rootDir
	general.CheckUpdate = "false"
	if err := general.Save(); err != nil {
		return nil, err
	}
	return newService(ctx, eventbus, st), nil
}
