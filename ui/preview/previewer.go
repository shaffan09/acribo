package preview

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"runtime"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/inkeliz/giohyperlink"
	"github.com/oligo/gioview/theme"

	"acribo/lsp"
	"acribo/service"
	"acribo/utils"
)

type Previewer struct {
	srv *service.ServiceFacade
	err error
	// visible reports whether the preview panel is shown. The preview is a
	// project level feature, so this state is shared by all views instead of
	// being owned by the active editor.
	visible bool
	// loadedAddr is the preview server address the webview currently shows. It
	// is used to reload the panel when the preview server is restarted, e.g. on
	// a project switch or a preview mode change.
	loadedAddr     string
	webview        *WebView
	previewMode    lsp.PreviewMode
	destroyPending bool // true when webview should be destroyed on next layout

	// KeepPage prevents views from reloading the page when they are resumed. It is set
	// while the view is switched because of a click in the preview.
	KeepPage bool
	// click is the last click in the preview, at clickedAt. It is waiting until Tinymist
	// has reported the source position.
	click     *clickMessage
	clickedAt time.Time
	waiting   bool
}

const (
	// resolveTimeout is the time to wait for the source position of a click.
	resolveTimeout = 400 * time.Millisecond
	// clickLifetime limits how long a click is applied to reported positions.
	clickLifetime = 2 * time.Second
)

// Update handles messages of the preview. It has to be called before ResolveJump.
func (p *Previewer) Update(gtx layout.Context) {
	if p.webview == nil {
		return
	}

	for _, raw := range p.webview.Messages(gtx) {
		var msg clickMessage
		if err := json.Unmarshal([]byte(raw), &msg); err != nil {
			log.Println("invalid message from preview: ", err)
			continue
		}
		if msg.Type == messageOpen {
			openURL(msg.URL)
			continue
		}
		p.click = &msg
		p.clickedAt = gtx.Now
		p.waiting = msg.Type == messageClick
	}

	if !p.waiting {
		return
	}
	if deadline := p.clickedAt.Add(resolveTimeout); gtx.Now.Before(deadline) {
		gtx.Execute(op.InvalidateCmd{At: deadline})
		return
	}
	// Let the page look for another text with a known source position.
	p.waiting = false
	p.webview.Execute(fmt.Sprintf("globalThis.__acriboSync?.unresolved(%d)", p.click.ID))
	gtx.Execute(op.InvalidateCmd{})
}

// ResolveJump returns a function which refines the source position reported by
// Tinymist to the position that was clicked.
func (p *Previewer) ResolveJump(now time.Time, jump lsp.SourceJump) func(text string) (line, col int) {
	p.waiting = false
	click := p.click
	if click == nil || now.Sub(p.clickedAt) > clickLifetime {
		click = &clickMessage{Type: messageClick}
	}

	return func(text string) (int, int) {
		return click.resolve(text, jump.Line, jump.Column)
	}
}

// SetCaret shows the caret of the editor in the preview, given the text around it.
// Tinymist has to be asked for its position too, see [lsp.PreviewService.ScrollToSource].
func (p *Previewer) SetCaret(before, after string) {
	if p.webview == nil {
		return
	}

	args, err := json.Marshal([]string{before, after})
	if err != nil {
		return
	}
	p.webview.Execute(fmt.Sprintf("globalThis.__acriboSync?.setCaret(...%s)", args))
}

func openURL(link string) {
	u, err := url.Parse(link)
	if err != nil {
		return
	}

	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto":
		if err := giohyperlink.Open(link); err != nil {
			log.Printf("error: opening hyperlink: %v, url: %s", err, link)
		}
	}
}

func NewPreviewer(srv *service.ServiceFacade) *Previewer {
	return &Previewer{
		srv:         srv,
		webview:     NewWebView(),
		previewMode: lsp.PreviewMode(srv.Workspace().LoadWorkspaceSettings().PreviewMode),
	}
}

func (p *Previewer) Navigate(url string) {
	p.loadedAddr = url
	p.webview.Navigate(url)
}

// IsVisible reports whether the preview panel should be shown.
func (p *Previewer) IsVisible() bool {
	return p.visible
}

// Toggle hides the preview panel when it is visible and shows it otherwise.
func (p *Previewer) Toggle() {
	if p.visible {
		p.Hide()
		return
	}

	p.Show()
}

// Hide hides the preview panel.
func (p *Previewer) Hide() {
	p.visible = false
}

// InBrowser reports whether the preview is opened in an external browser instead of the panel.
func (p *Previewer) InBrowser() bool {
	return p.srv.Settings().Lsp().OpenPreviewInBrowser != 0 || runtime.GOOS == "linux"
}

// Show makes the preview panel visible. When the preview is configured to open
// in an external browser, the preview URL is opened instead and no panel is
// shown.
func (p *Previewer) Show() {
	previewSrv := p.srv.PreviewService()
	if previewSrv == nil {
		return
	}

	serverAddr := previewSrv.Address()
	if p.InBrowser() {
		if serverAddr == "" {
			log.Println("preview ERR: no preview server address")
			return
		}
		utils.OpenInExternalApp(serverAddr)
		p.visible = false
		return
	}

	p.visible = true
	// If the server is still starting, Layout loads the page as soon as it is available.
	if serverAddr != "" {
		p.Navigate(serverAddr)
	}
}

func (p *Previewer) Mode() lsp.PreviewMode {
	return p.previewMode
}

func (p *Previewer) ToggleMode() {
	p.previewMode = lsp.PreviewMode(p.srv.Workspace().LoadWorkspaceSettings().PreviewMode)

	switch p.previewMode {
	case lsp.DocumentPreviewMode:
		p.previewMode = lsp.SlidePreviewMode
	case lsp.SlidePreviewMode:
		p.previewMode = lsp.DocumentPreviewMode
	default:
		p.previewMode = lsp.DocumentPreviewMode
	}

	p.srv.Workspace().SetPreviewMode(string(p.previewMode))
	p.srv.RestartPreview(context.Background(), func() {
		// The project may be closed in the meantime.
		if previewSrv := p.srv.PreviewService(); previewSrv != nil && previewSrv.Address() != "" {
			p.Navigate(previewSrv.Address())
		}
	})

}

func (p *Previewer) Restart() {
	p.srv.RestartPreview(context.Background(), func() {
		// The project may be closed in the meantime.
		if previewSrv := p.srv.PreviewService(); previewSrv != nil && previewSrv.Address() != "" {
			p.Navigate(previewSrv.Address())
		}
	})
}

func (p *Previewer) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	// Handle pending destroy request
	if p.destroyPending {
		p.webview.Destroy(gtx)
		p.webview = nil
		p.destroyPending = false
		return layout.Dimensions{}
	}

	// If webview was destroyed and not recreated, return empty dimensions
	if p.webview == nil {
		return layout.Dimensions{}
	}

	// Load the preview of the current project when the preview server changed,
	// e.g. after switching projects. This keeps the panel from showing a stale
	// document.
	if p.visible {
		if previewSrv := p.srv.PreviewService(); previewSrv != nil {
			if serverAddr := previewSrv.Address(); serverAddr != "" && serverAddr != p.loadedAddr {
				p.Navigate(serverAddr)
			}
		}
	}

	// Left inset so the native webview doesn't cover the resize drag handle.
	inset := unit.Dp(6)
	return layout.Inset{Left: inset}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		origin := p.srv.PreviewOrigin
		absOffset := f32.Point{X: float32(origin.X + gtx.Dp(inset)), Y: float32(origin.Y)}
		return p.webview.Layout(gtx, th, absOffset)
	})
}

// Destroy permanently destroys the native webview.
// Called when switching to OpenInBrowser mode to release resources.
func (p *Previewer) Destroy() {
	// We need a valid context to execute the destroy command.
	// Since this is called outside of layout, we defer it to the next layout.
	// The webview will be destroyed on the next frame.
	// Actually, we need to handle this differently - the Destroy needs to be
	// called during a frame. We'll use a flag that gets processed in Layout.
	p.destroyPending = true
}
