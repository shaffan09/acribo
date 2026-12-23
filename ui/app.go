package ui

import (
	"context"
	"log"
	"sync"

	"gioui.org/io/system"

	"acribo/service"
)

// App manages the windows of the application.
type App struct {
	services *service.Application
	windows  sync.WaitGroup
	// opened is set after the first window is opened.
	opened bool
	// onboard is set if the first window introduces Acribo to new users.
	onboard bool
	// run shows the window until it is closed.
	run func(ui *UI)
}

func NewApp(ctx context.Context, services *service.Application) *App {
	a := newApp(services, func(ui *UI) {
		if err := ui.Loop(ctx); err != nil {
			log.Println(err)
		}
	})
	a.onboard = true
	return a
}

func newApp(services *service.Application, run func(ui *UI)) *App {
	a := &App{services: services, run: run}
	services.OnOpenWindow(a.Open)
	return a
}

// Open opens a new window, and a file or a folder in it if path is not empty.
func (a *App) Open(path string) {
	ui := NewUI(a.services.NewService(), false)
	ui.first = !a.opened
	a.opened = true
	ui.registerViews()
	if ui.first && a.onboard {
		ui.vm.startOnboarding()
	}
	if path != "" {
		ui.vm.queue.Post(func() { ui.vm.sidebar.Explorer().OpenPath(path) })
	}

	a.windows.Go(func() {
		a.run(ui)
		ui.srv.Close(context.Background())
	})
}

// Wait waits until all windows are closed.
func (a *App) Wait() { a.windows.Wait() }

// frameMu is held by the window which is laid out. The windows run in their own goroutines,
// but they share the settings, the translations and the icons.
//
// Do not wait for another window while holding it. On macOS all of them depend on the main
// thread, which may be waiting for this one.
var frameMu sync.Mutex

// show brings the window to the front and opens path in it.
func (ui *UI) show(path string) {
	ui.vm.queue.Post(func() { ui.vm.sidebar.Explorer().OpenPath(path) })
	if ui.onShow != nil {
		ui.onShow()
		return
	}
	go ui.window.Perform(system.ActionRaise)
}

// close stops everything in the window. Other windows can open the project afterwards.
func (ui *UI) close() {
	frameMu.Lock()
	defer frameMu.Unlock()
	ui.vm.OnClose()
	ui.vm.Reset() // release resources.
	ui.srv.EventBus().Unsubscribe(ui)
	ui.srv.CloseProject()
}
