package dialog

import (
	"image"
	"log"
	"math"

	"acribo/i18n"
	"acribo/service"
	"acribo/toolchain"
	"acribo/widgets"
	"acribo/widgets/icons"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"
)

var SetupDialogViewID = view.NewViewID("SetupDialog")

var installedIcon = icons.NewSvgIcon(icons.Check)

// SetupDialog offers to install the executables Acribo depends on.
type SetupDialog struct {
	*view.BaseView
	srv  *service.ServiceFacade
	rows []*setupRow

	installBtn widget.Clickable
	closeBtn   widget.Clickable
}

type setupRow struct {
	component toolchain.Component
	// asset is the download, if there is one for this computer.
	asset     toolchain.Asset
	available bool

	found     bool
	running   bool
	selected  widget.Bool
	cancelBtn widget.Clickable
}

// NeedsSetup reports whether the dialog should be shown at the start: if a required component
// is missing, or if the grammar checker is missing and has not been offered before.
func NeedsSetup(srv *service.ServiceFacade) bool {
	for _, c := range toolchain.Components() {
		if c.OnDemand || srv.FindComponent(c.ID) != "" {
			continue
		}
		_, available := c.Asset()
		if c.Required || available && srv.Settings().Onboarding().HarperOffered != "true" {
			return true
		}
	}
	return false
}

func NewSetupDialog(srv *service.ServiceFacade) view.View {
	return &SetupDialog{BaseView: &view.BaseView{}, srv: srv}
}

func (d *SetupDialog) ID() view.ViewID { return SetupDialogViewID }
func (d *SetupDialog) Title() string   { return i18n.Translate("Set Up Acribo") }

func (d *SetupDialog) OnNavTo(intent view.Intent) error {
	d.BaseView.OnNavTo(intent)
	d.rows = nil
	for _, c := range toolchain.Components() {
		if c.OnDemand {
			continue
		}
		row := &setupRow{component: c, found: d.srv.FindComponent(c.ID) != ""}
		row.asset, row.available = c.Asset()
		row.selected.Value = !row.found && row.available
		d.rows = append(d.rows, row)
	}

	if onboarding := d.srv.Settings().Onboarding(); onboarding.HarperOffered != "true" {
		onboarding.HarperOffered = "true"
		if err := onboarding.Save(); err != nil {
			log.Println("save settings failed: ", err)
		}
	}
	return nil
}

func (d *SetupDialog) update(gtx C) {
	installer := d.srv.Installer()
	for _, row := range d.rows {
		running := installer.State(row.component.ID).Running
		if row.running && !running {
			row.found = d.srv.FindComponent(row.component.ID) != ""
		}
		row.running = running
		if row.cancelBtn.Clicked(gtx) {
			installer.Cancel(row.component.ID)
		}
	}
	if d.installBtn.Clicked(gtx) {
		for _, row := range d.rows {
			if row.canInstall() && row.selected.Value {
				installer.Install(row.component.ID)
				row.running = true
			}
		}
	}
	if d.closeBtn.Clicked(gtx) {
		d.OnFinish()
	}
}

func (r *setupRow) canInstall() bool { return !r.found && !r.running && r.available }

func (d *SetupDialog) Layout(gtx C, th *theme.Theme) D {
	d.update(gtx)

	children := []layout.FlexChild{
		layout.Rigid(func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize, i18n.Translate("Acribo works with these programs. Missing ones are downloaded from GitHub into the data folder of Acribo, nothing else on your computer is changed."))
			lb.Color = widgets.MutedColor(th)
			return lb.Layout(gtx)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
	}
	for _, row := range d.rows {
		children = append(children,
			layout.Rigid(func(gtx C) D { return widgets.HLine(gtx, th) }),
			layout.Rigid(func(gtx C) D { return d.layoutRow(gtx, th, row) }),
		)
	}
	children = append(children,
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Rigid(func(gtx C) D { return d.layoutButtons(gtx, th) }),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (d *SetupDialog) layoutRow(gtx C, th *theme.Theme, row *setupRow) D {
	state := d.srv.Installer().State(row.component.ID)
	label := func(gtx C, text string) D {
		lb := material.Label(th.Theme, th.TextSize, text)
		lb.Color = widgets.MutedColor(th)
		return lb.Layout(gtx)
	}

	texts := []layout.FlexChild{
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize, row.component.Name)
					lb.Font.Weight = font.SemiBold
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					text := i18n.Translate("Optional")
					if row.component.Required {
						text = i18n.Translate("Required")
					}
					lb := material.Label(th.Theme, th.TextSize*0.85, text)
					lb.Color = widgets.FaintColor(th)
					return lb.Layout(gtx)
				}),
			)
		}),
		layout.Rigid(func(gtx C) D { return label(gtx, purpose(row.component.ID)) }),
	}
	switch {
	case row.running:
		texts = append(texts, layout.Rigid(func(gtx C) D {
			return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
				bar := material.ProgressBar(th.Theme, state.Progress)
				bar.TrackColor = widgets.LineColor(th)
				return bar.Layout(gtx)
			})
		}))
	case !row.found && !row.available:
		texts = append(texts, layout.Rigid(func(gtx C) D {
			return label(gtx, i18n.Translate("There is no download for this computer. Please install it yourself, and set its path in the settings if it is not found."))
		}))
	case !row.found && state.Err != nil:
		texts = append(texts, layout.Rigid(func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.9, state.Err.Error())
			lb.Color = widgets.DangerColor
			return lb.Layout(gtx)
		}))
	}

	return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(12))}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return d.layoutMark(gtx, th, row) }),
			layout.Flexed(1, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(2))}.Layout(gtx, texts...)
			}),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				switch {
				case row.running:
					return widgets.ButtonStyle{Text: i18n.Translate("Cancel")}.Layout(gtx, th, &row.cancelBtn)
				case row.found:
					return label(gtx, i18n.Translate("Installed"))
				case row.available:
					return label(gtx, i18n.Translate("Version %s, %d MB", row.component.Version, megabytes(row.asset.Size)))
				}
				return D{}
			}),
		)
	})
}

// layoutMark lays out the checkbox, or a check mark if the component is installed.
func (d *SetupDialog) layoutMark(gtx C, th *theme.Theme, row *setupRow) D {
	size := image.Pt(gtx.Dp(unit.Dp(28)), gtx.Dp(unit.Dp(28)))
	gtx.Constraints = layout.Exact(size)
	layout.Center.Layout(gtx, func(gtx C) D {
		if row.found {
			return installedIcon.Layout(gtx, widgets.SuccessColor, th.TextSize*1.4)
		}
		if !row.canInstall() {
			gtx = gtx.Disabled()
		}
		check := material.CheckBox(th.Theme, &row.selected, "")
		check.Size = unit.Dp(20)
		return check.Layout(gtx)
	})
	return D{Size: size}
}

func (d *SetupDialog) layoutButtons(gtx C, th *theme.Theme) D {
	running, missing, selected := false, false, false
	for _, row := range d.rows {
		running = running || row.running
		missing = missing || !row.found && row.component.Required
		selected = selected || row.canInstall() && row.selected.Value
	}

	closeText := i18n.Translate("Continue")
	switch {
	case running:
		closeText = i18n.Translate("Continue in Background")
	case missing || selected:
		closeText = i18n.Translate("Not Now")
	}

	children := []layout.FlexChild{
		layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Max.X, 0)} }),
		layout.Rigid(func(gtx C) D {
			return widgets.ButtonStyle{Text: closeText, Primary: !selected && !missing}.Layout(gtx, th, &d.closeBtn)
		}),
	}
	if selected {
		children = append(children, layout.Rigid(func(gtx C) D {
			return widgets.ButtonStyle{Text: i18n.Translate("Install"), Primary: true}.Layout(gtx, th, &d.installBtn)
		}))
	}
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(10))}.Layout(gtx, children...)
}

func purpose(id toolchain.ID) string {
	switch id {
	case toolchain.Typst:
		return i18n.Translate("Exports your documents as PDF and draws formulas.")
	case toolchain.Tinymist:
		return i18n.Translate("Shows the live preview, suggestions and errors while you write.")
	case toolchain.Harper:
		return i18n.Translate("Checks English spelling and grammar. Your documents are never uploaded.")
	}
	return ""
}

func megabytes(size int64) int { return int(math.Round(float64(size) / 1e6)) }
