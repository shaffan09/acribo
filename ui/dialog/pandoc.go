package dialog

import (
	"errors"
	"time"

	"acribo/i18n"
	"acribo/service"
	"acribo/toolchain"
	"acribo/typst/convert"
	"acribo/widgets"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
)

// convertTimeout is the limit for the conversion of a document.
const convertTimeout = 5 * time.Minute

// pandocSetup offers to install Pandoc if it is missing.
type pandocSetup struct {
	srv *service.ServiceFacade

	path       string
	checked    bool
	running    bool
	installBtn widget.Clickable
	cancelBtn  widget.Clickable
}

// converter returns the installed Pandoc.
func (p *pandocSetup) converter() (convert.Pandoc, error) {
	p.find()
	if p.path == "" {
		return convert.Pandoc{}, errors.New(i18n.Translate("Please install Pandoc first."))
	}
	return convert.Pandoc{Path: p.path, Log: p.srv.Console()}, nil
}

func (p *pandocSetup) find() { p.path, p.checked = p.srv.FindComponent(toolchain.Pandoc), true }

func (p *pandocSetup) update(gtx C) {
	installer := p.srv.Installer()
	if p.installBtn.Clicked(gtx) {
		installer.Install(toolchain.Pandoc)
	}
	if p.cancelBtn.Clicked(gtx) {
		installer.Cancel(toolchain.Pandoc)
	}
	running := installer.State(toolchain.Pandoc).Running
	if !p.checked || p.running && !running {
		p.find()
	}
	p.running = running
}

// Layout lays out nothing if Pandoc is installed.
func (p *pandocSetup) Layout(gtx C, th *theme.Theme) D {
	p.update(gtx)
	if p.path != "" {
		return D{}
	}
	pandoc := toolchain.Get(toolchain.Pandoc)
	asset, available := pandoc.Asset()
	state := p.srv.Installer().State(toolchain.Pandoc)
	label := func(text string) layout.FlexChild {
		return layout.Flexed(1, func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize, text)
			lb.Color = widgets.MutedColor(th)
			return lb.Layout(gtx)
		})
	}
	row := func(children ...layout.FlexChild) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(12))}.Layout(gtx, children...)
		})
	}

	var children []layout.FlexChild
	switch {
	case p.running:
		children = append(children,
			row(label(i18n.Translate("Downloading Pandoc…")), layout.Rigid(func(gtx C) D {
				return widgets.ButtonStyle{Text: i18n.Translate("Cancel")}.Layout(gtx, th, &p.cancelBtn)
			})),
			layout.Rigid(func(gtx C) D {
				bar := material.ProgressBar(th.Theme, state.Progress)
				bar.TrackColor = widgets.LineColor(th)
				return bar.Layout(gtx)
			}))
	case available:
		children = append(children, row(
			label(i18n.Translate("Pandoc converts the document, and has to be installed once. It is downloaded from GitHub (%d MB).", megabytes(asset.Size))),
			layout.Rigid(func(gtx C) D {
				return widgets.ButtonStyle{Text: i18n.Translate("Install Pandoc"), Primary: true}.Layout(gtx, th, &p.installBtn)
			})))
	default:
		children = append(children, row(label(i18n.Translate("Pandoc converts the document. There is no download for this computer, please install it yourself from pandoc.org."))))
	}
	if state.Err != nil && !p.running {
		children = append(children, layout.Rigid(func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.9, state.Err.Error())
			lb.Color = widgets.DangerColor
			return lb.Layout(gtx)
		}))
	}
	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx, children...)
}
