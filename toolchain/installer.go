package toolchain

import (
	"context"
	"errors"
	"log/slog"
	"sync"
)

// State is the progress of installing a component.
type State struct {
	Running  bool
	Progress float32 // 0 to 1
	Err      error   // why the last installation has failed
}

// Installer installs components in the background. It is shared by all windows, so that a
// component is downloaded only once.
type Installer struct {
	// OnChange is called when a state has changed. OnFinished is called after an installation,
	// unless it is canceled. They are called from any goroutine, and must be set before the
	// installer is used.
	OnChange   func()
	OnFinished func(id ID, err error)

	install func(ctx context.Context, id ID, onProgress func(float32)) error

	mu     sync.Mutex
	states map[ID]State
	cancel map[ID]context.CancelFunc
	wg     sync.WaitGroup
}

func NewInstaller() *Installer {
	return &Installer{
		install: func(ctx context.Context, id ID, onProgress func(float32)) error {
			return Get(id).Install(ctx, onProgress)
		},
		states: make(map[ID]State),
		cancel: make(map[ID]context.CancelFunc),
	}
}

// Install starts the installation. It does nothing if it is already running.
func (in *Installer) Install(id ID) {
	in.mu.Lock()
	if in.states[id].Running {
		in.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	in.states[id] = State{Running: true}
	in.cancel[id] = cancel
	in.mu.Unlock()
	in.notify()

	in.wg.Go(func() {
		defer cancel()
		err := in.install(ctx, id, func(ratio float32) {
			in.setState(id, State{Running: true, Progress: ratio})
		})
		if errors.Is(err, context.Canceled) {
			in.setState(id, State{})
			return
		}
		if err != nil {
			slog.Error("installation failed", "component", id, "error", err)
		}
		in.setState(id, State{Err: err})
		if in.OnFinished != nil {
			in.OnFinished(id, err)
		}
	})
}

// Cancel aborts the installation, if it is running.
func (in *Installer) Cancel(id ID) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if cancel := in.cancel[id]; cancel != nil {
		cancel()
	}
}

// Close aborts all installations and waits for them.
func (in *Installer) Close() {
	in.mu.Lock()
	for _, cancel := range in.cancel {
		cancel()
	}
	in.mu.Unlock()
	in.wg.Wait()
}

// State returns the progress of the installation.
func (in *Installer) State(id ID) State {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.states[id]
}

func (in *Installer) setState(id ID, state State) {
	in.mu.Lock()
	in.states[id] = state
	in.mu.Unlock()
	in.notify()
}

func (in *Installer) notify() {
	if in.OnChange != nil {
		in.OnChange()
	}
}
