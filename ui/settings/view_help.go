package settings

import (
	"image"

	"acribo/i18n"
	"acribo/version"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"

	gvimg "github.com/oligo/gioview/image"
	"github.com/oligo/gioview/theme"
)

type AppMeta struct {
	desc    string
	version string
	license string
}

type HelpView struct{}

var (
	iconImg = gvimg.ImageFromBuf(version.AppIcon)
	appMeta = AppMeta{
		desc:    "An elegant and intuitive editor designed for Typst.",
		version: version.VersionStr(),
		license: "Open source software, distributed under the Apache License 2.0.",
	}
)

func (va *HelpView) Title() string {
	return i18n.Translate("About")
}

func (va *HelpView) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return layout.Center.Layout(gtx, func(gtx C) D {
		return layout.Flex{
			Axis:      layout.Vertical,
			Alignment: layout.Middle,
		}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				sz := 160
				gtx.Constraints = layout.Exact(image.Pt(sz, sz))
				return gvimg.ImageStyle{Src: iconImg}.Layout(gtx)
			}),

			layout.Rigid(layout.Spacer{Height: unit.Dp(20)}.Layout),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = 0

				return layout.Flex{
					Axis:      layout.Vertical,
					Alignment: layout.Middle,
				}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						label := material.Label(th.Theme, th.TextSize, "Acribo")
						// label.Color = misc.WithAlpha(th.Palette.Fg, 0xf6)
						return label.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),

					layout.Rigid(func(gtx C) D {
						label := material.Label(th.Theme, th.TextSize*0.9, appMeta.desc)
						// label.Color = misc.WithAlpha(th.Palette.Fg, 0xbb)
						return label.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),

					layout.Rigid(func(gtx C) D {
						label := material.Label(th.Theme, th.TextSize*0.9, appMeta.version)
						// label.Color = misc.WithAlpha(th.Palette.Fg, 0xbb)
						return label.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx C) D {
						label := material.Label(th.Theme, th.TextSize*0.9, appMeta.license)
						// label.Color = misc.WithAlpha(th.Palette.Fg, 0xbb)
						return label.Layout(gtx)
					}),
				)
			}),
		)
	})

}
