//go:build !linux

package preview

import (
	_ "embed"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"log"
	"sync"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"github.com/gioui-plugins/gio-plugins/plugin/gioplugins"
	"github.com/gioui-plugins/gio-plugins/webviewer/giowebview"
	"github.com/oligo/gioview/theme"
)

//go:embed sync.js
var syncScript string

type WebView struct {
	tag         int
	currentURL  string
	initialized bool // true after first frame with WebViewOp
	installed   bool // true after syncScript is installed
	messageTag  int
	messages    []string
	scripts     []string
	once        sync.Once
}

func NewWebView() *WebView {
	if runtime.GOOS == "windows" {
		ensureWebView2UserDataFolder()
	}

	return &WebView{}
}

// ensureWebView2UserDataFolder set the UDF for WebView2 on Windows.
// For UDF in WebView2, see https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/user-data-folder?tabs=win32.
//
// If the app is installed in folder like 'Program Files', we may have no
// privileges to write to the installation folder.
func ensureWebView2UserDataFolder() {
	candidates := []string{}

	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		candidates = append(candidates, filepath.Join(cacheDir, "Typstify", "WebView2"))
	}
	candidates = append(candidates,
		filepath.Join(os.TempDir(), "Typstify", "WebView2"),
		os.TempDir(),
	)

	for _, dataDir := range candidates {
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			continue
		}

		// WebView2 needs a writable user-data folder. When the app is run elevated
		// from Program Files, the default sibling folder is not writable.
		if err := os.Setenv("WEBVIEW2_USER_DATA_FOLDER", dataDir); err == nil {
			return
		}
	}

	log.Println("WebView2: could not set a writable user-data folder; preview may fail when run elevated")
}

func (wv *WebView) Navigate(url string) {
	wv.currentURL = url
	wv.initialized = false
	wv.once = sync.Once{}
}

// Execute runs a script in the current page.
func (wv *WebView) Execute(script string) {
	wv.scripts = append(wv.scripts, script)
}

// Messages returns new messages sent by syncScript.
func (wv *WebView) Messages(gtx layout.Context) []string {
	for {
		evt, ok := gioplugins.Event(gtx, giowebview.Filter{Target: &wv.messageTag})
		if !ok {
			break
		}
		if msg, ok := evt.(giowebview.MessageEvent); ok {
			wv.messages = append(wv.messages, msg.Message)
		}
	}

	messages := wv.messages
	wv.messages = nil
	return messages
}

func (wv *WebView) initialize(gtx layout.Context) {
	if wv.currentURL == "" {
		return
	}

	if !wv.installed {
		// Scripts are installed asynchronously, so navigate in the next frame.
		wv.installed = true
		gioplugins.Execute(gtx, giowebview.MessageReceiverCmd{View: &wv.tag, Tag: &wv.messageTag, Name: "typstifySync"})
		gioplugins.Execute(gtx, giowebview.InstallJavascriptCmd{View: &wv.tag, Script: syncScript})
		gtx.Execute(op.InvalidateCmd{})
		return
	}

	wv.once.Do(func() {
		gioplugins.Execute(gtx, giowebview.NavigateCmd{
			View: &wv.tag,
			URL:  wv.currentURL,
		})
	})

	for _, script := range wv.scripts {
		gioplugins.Execute(gtx, giowebview.ExecuteJavascriptCmd{View: &wv.tag, Script: script})
	}
	wv.scripts = nil

}

// Destroy sends a DestroyCmd to giowebview to permanently destroy the native webview.
func (wv *WebView) Destroy(gtx layout.Context) {
	if !wv.initialized {
		return
	}

	// DestroyCmd does not work for now, as it's just a empty cmd in giowebview.
	// We place it here to wait for it to be implemented in the future.
	gioplugins.Execute(gtx, giowebview.DestroyCmd{View: &wv.tag})
	// Reset state so a new webview can be created if needed
	wv.initialized = false
	wv.currentURL = ""
}

// Layout renders the webview at the given absolute offset within the window
// content area. The giowebview plugin does not track Gio's transform stack,
// so the caller must provide the absolute position.
func (wv *WebView) Layout(gtx layout.Context, th *theme.Theme, absOffset f32.Point) layout.Dimensions {
	// Drain webview events.
	for {
		evt, ok := gioplugins.Event(gtx, giowebview.Filter{Target: &wv.tag})
		if !ok {
			break
		}
		switch evt.(type) {
		case giowebview.NavigationEvent, giowebview.TitleEvent:
			// The page may have been loaded before the script was installed. The script
			// does nothing if it is already loaded.
			wv.Execute(syncScript)
		}
	}

	w := float32(gtx.Constraints.Max.X)
	h := float32(gtx.Constraints.Max.Y)

	// Push WebViewOp to create the webview instance (processed at frame end).
	defer giowebview.WebViewOp{Tag: &wv.tag}.Push(gtx.Ops).Pop(gtx.Ops)
	giowebview.OffsetOp{Point: absOffset}.Add(gtx.Ops)
	giowebview.RectOp{Size: f32.Point{X: w, Y: h}}.Add(gtx.Ops)

	if !wv.initialized {
		wv.initialized = true
		gtx.Execute(op.InvalidateCmd{})
	} else {
		wv.initialize(gtx)
	}

	return layout.Dimensions{Size: image.Point{X: int(w), Y: int(h)}}
}
