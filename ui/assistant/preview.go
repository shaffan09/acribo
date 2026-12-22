package assistant

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/fsnotify/fsnotify"
	"looz.ws/typstify/lsp"
	"looz.ws/typstify/service/bus"
	"looz.ws/typstify/service/mcp"
	"looz.ws/typstify/ui/preview"
)

// documentPreview shows the preview of a file when the agent asks for it, and updates it
// when the agent changes the file.
type documentPreview struct {
	panel     *Panel
	previewer *preview.Previewer
	file      string
}

func (d *documentPreview) init(p *Panel, previewer *preview.Previewer) {
	d.panel = p
	d.previewer = previewer

	p.srv.EventBus().Subscribe(d, "assistant.preview", `preview\.toggle`, func(topic string, data interface{}) {
		if params, ok := data.(mcp.PreviewParams); ok {
			p.queue.Post(func() { d.toggle(params) })
		}
	})
	p.srv.EventBus().Subscribe(d, "assistant.previewfile", `workspace\.file\.changed`, func(topic string, data interface{}) {
		evt, ok := data.(bus.FileChangedEvent)
		if !ok {
			return
		}
		p.queue.Post(func() {
			if d.file != "" && filepath.Clean(evt.Path) == filepath.Clean(d.file) {
				d.focusFile()
			}
		})
	})
}

func (d *documentPreview) toggle(params mcp.PreviewParams) {
	switch params.Action {
	case "show":
		if params.TargetFile != "" {
			d.show(params.TargetFile)
		}
	case "close":
		d.previewer.Hide()
		d.reset()
	}
}

func (d *documentPreview) show(file string) {
	file, err := filepath.Abs(file)
	if err != nil {
		log.Println("invalid preview file: ", err)
		return
	}
	if file != d.file {
		d.reset()
		d.file = file
		if err := d.panel.srv.Workspace().WatchFile(file); err != nil {
			log.Println("watch file failed: ", err)
		}
	}

	d.focusFile()
	d.previewer.Show()
}

// Resume shows the file again after the view was switched.
func (d *documentPreview) Resume() {
	if d.file == "" || !d.previewer.IsVisible() {
		return
	}
	d.focusFile()
	if srv := d.panel.srv.PreviewService(); srv != nil && srv.Address() != "" {
		d.previewer.Navigate(srv.Address())
	}
}

// focusFile makes the language server render the file.
func (d *documentPreview) focusFile() {
	content, err := os.ReadFile(d.file)
	if err != nil {
		log.Println("read file failed: ", err)
		return
	}
	client := lsp.GetLspClient(d.panel.srv.CurrentProjectDir(), d.panel.srv.Settings())
	if client != nil {
		client.OnEditorUpdated(d.file, bytes.NewReader(content))
	}
}

func (d *documentPreview) reset() {
	if d.file == "" {
		return
	}
	if err := d.panel.srv.Workspace().UnwatchFile(d.file); err != nil && !errors.Is(err, fsnotify.ErrNonExistentWatch) {
		log.Println("unwatch file failed: ", err)
	}
	d.file = ""
}
