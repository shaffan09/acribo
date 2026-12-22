package editor

import (
	"log"
	"sync"
	"time"
)

const maxAutoSaveInterval = 10 * time.Second

// AutoSaver saves the content of an editor some time after it has changed. The content is
// handed over by Update, so that the editor is never read while a save is running.
type AutoSaver struct {
	interval time.Duration
	// write saves the content. It is called by one goroutine at a time.
	write func(content string) error

	// saving is held during a save. It is locked before mu.
	saving sync.Mutex

	mu      sync.Mutex
	content string
	// version counts the updates, saved is the version of the last saved content.
	version, saved uint64
	// timer is nil if no save is scheduled.
	timer   *time.Timer
	stopped bool
}

func NewAutoSaver(interval time.Duration, write func(content string) error) *AutoSaver {
	return &AutoSaver{interval: min(interval, maxAutoSaveInterval), write: write}
}

// Update sets the content to save, and schedules a save if there is none yet.
func (as *AutoSaver) Update(content string) {
	as.mu.Lock()
	defer as.mu.Unlock()
	if as.stopped {
		return
	}

	as.content = content
	as.version++
	if as.timer == nil {
		as.timer = time.AfterFunc(as.interval, func() { as.Save() })
	}
}

// HasPendingChanges reports whether there is content which has not been saved.
func (as *AutoSaver) HasPendingChanges() bool {
	as.mu.Lock()
	defer as.mu.Unlock()
	return as.version != as.saved
}

// Save saves the pending content now. The content stays pending if that fails, and is saved
// after the next update or by Stop.
func (as *AutoSaver) Save() error {
	as.saving.Lock()
	defer as.saving.Unlock()

	as.mu.Lock()
	// An update from here on is not part of this save, and has to schedule another one.
	if as.timer != nil {
		as.timer.Stop()
		as.timer = nil
	}
	content, version := as.content, as.version
	pending := version != as.saved
	as.mu.Unlock()

	if !pending {
		return nil
	}
	if err := as.write(content); err != nil {
		log.Printf("autosave error: %v", err)
		return err
	}

	as.mu.Lock()
	defer as.mu.Unlock()
	as.saved = version
	if as.version == version {
		as.content = ""
	}
	return nil
}

// Exclusive calls f while no save is running.
func (as *AutoSaver) Exclusive(f func()) {
	as.saving.Lock()
	defer as.saving.Unlock()
	f()
}

// Stop saves the pending content and ignores later updates.
func (as *AutoSaver) Stop() error {
	as.mu.Lock()
	as.stopped = true
	as.mu.Unlock()
	return as.Save()
}
