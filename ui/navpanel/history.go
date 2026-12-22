package navpanel

import (
	"fmt"
	"path/filepath"
	"time"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/service"
	"looz.ws/typstify/service/bus"
	"looz.ws/typstify/ui/statusbar"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

var folderIcon = icons.NewSvgIcon(icons.Folder)

// RecentProjects returns the recently opened projects as menu items.
func RecentProjects(srv *service.ServiceFacade, limit int) []widgets.MenuItem {
	recent := srv.Workspace().GetHistory(100)
	items := make([]widgets.MenuItem, 0, min(limit, len(recent)))
	for _, project := range recent[:min(limit, len(recent))] {
		path := project.Path
		parent := filepath.Dir(path)
		if project.RelPath != "" {
			parent = filepath.Dir(project.RelPath)
		}
		items = append(items, widgets.MenuItem{
			Label:   filepath.Base(path),
			Detail:  parent,
			Icon:    folderIcon,
			Checked: path == srv.CurrentProjectDir(),
			OnClick: func() { openRecent(srv, path) },
		})
	}
	return items
}

func openRecent(srv *service.ServiceFacade, path string) {
	if !dirExists(path) {
		srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{
			Level: 1, Content: fmt.Sprintf(i18n.Translate("The folder does not exist anymore:")+" %s", path), Duration: time.Second * 5,
		})
		return
	}
	srv.EventBus().Emit(bus.TopicProjectSwitched, path)
}
