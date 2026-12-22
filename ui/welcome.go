package ui

import (
	"log"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/inkeliz/giohyperlink"
	gvimg "github.com/oligo/gioview/image"
	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/service"
	"looz.ws/typstify/ui/navpanel"
	"looz.ws/typstify/version"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

const (
	typstifyUrl = "https://typstify.com"
	tpixUrl     = "https://tpix.typstify.com"
)

var (
	openFolderIcon    = icons.NewSvgIcon(icons.FolderOpen)
	createProjectIcon = icons.NewSvgIcon(icons.FolderPlus)
	browseIcon        = icons.NewSvgIcon(icons.PackageSearch)
	searchIcon        = icons.NewSvgIcon(icons.Search)
	newFileIcon       = icons.NewSvgIcon(icons.FilePlus)
	keyboardIcon      = icons.NewSvgIcon(icons.Keyboard)
	linkIcon          = icons.NewSvgIcon(icons.ExternalLink)
	appIcon           = gvimg.ImageFromBuf(version.AppIcon)
)

// WelcomeView is shown if no tab is open.
type WelcomeView struct {
	srv *service.ServiceFacade
	run func(id keymap.ID)

	list    widget.List
	actions [6]widget.Clickable
	recent  []widget.Clickable
	links   [2]widget.Clickable
}

type welcomeAction struct {
	id   keymap.ID
	icon *icons.SvgIcon
	text string
}

// welcomeActions returns the most useful commands, depending on whether a project is open.
func (vw *WelcomeView) welcomeActions() []welcomeAction {
	if vw.srv.CurrentProjectDir() != "" {
		return []welcomeAction{
			{keymap.SearchFiles, searchIcon, i18n.Translate("Search files and text")},
			{keymap.NewFile, newFileIcon, i18n.Translate("New file")},
			{keymap.ToggleAssistant, assistantIcon, i18n.Translate("Ask the AI assistant")},
			{keymap.TogglePreview, previewIcon, i18n.Translate("Show the preview")},
			{keymap.OpenPath, openFolderIcon, i18n.Translate("Open a file or folder")},
			{keymap.CommandPalette, keyboardIcon, i18n.Translate("Show all commands")},
		}
	}
	return []welcomeAction{
		{keymap.OpenPath, openFolderIcon, i18n.Translate("Open a file or folder")},
		{keymap.NewProject, createProjectIcon, i18n.Translate("New project")},
		{keymap.OpenPackages, browseIcon, i18n.Translate("Browse packages and templates")},
		{keymap.CommandPalette, keyboardIcon, i18n.Translate("Show all commands")},
	}
}

func (vw *WelcomeView) Layout(gtx C, th *theme.Theme) D {
	urls := [...]string{typstifyUrl, tpixUrl}
	for i := range vw.links {
		if vw.links[i].Clicked(gtx) {
			if err := giohyperlink.Open(urls[i]); err != nil {
				log.Printf("error: opening hyperlink: %v", err)
			}
		}
	}

	size := gtx.Constraints.Max
	vw.list.Axis = layout.Vertical
	vw.list.List.Layout(gtx, 1, func(gtx C, _ int) D {
		// Center the content if there is enough space.
		gtx.Constraints.Min = size
		return layout.Center.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(480)))
			return layout.UniformInset(unit.Dp(24)).Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				gtx.Constraints.Min.Y = 0
				return vw.layoutContent(gtx, th)
			})
		})
	})
	return D{Size: size}
}

func (vw *WelcomeView) layoutContent(gtx C, th *theme.Theme) D {
	children := []layout.FlexChild{
		layout.Rigid(func(gtx C) D { return vw.layoutTitle(gtx, th) }),
		layout.Rigid(layout.Spacer{Height: unit.Dp(24)}.Layout),
	}

	for i, action := range vw.welcomeActions() {
		children = append(children, layout.Rigid(func(gtx C) D {
			if vw.actions[i].Clicked(gtx) {
				vw.run(action.id)
			}
			return vw.layoutAction(gtx, th, &vw.actions[i], action)
		}))
	}

	if vw.srv.CurrentProjectDir() == "" {
		recent := navpanel.RecentProjects(vw.srv, 6)
		for len(vw.recent) < len(recent) {
			vw.recent = append(vw.recent, widget.Clickable{})
		}
		if len(recent) > 0 {
			children = append(children, layout.Rigid(func(gtx C) D {
				return layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(4), Left: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize*0.9, i18n.Translate("Recent Projects"))
					lb.Color = widgets.FaintColor(th)
					return lb.Layout(gtx)
				})
			}))
		}
		for i, project := range recent {
			children = append(children, layout.Rigid(func(gtx C) D {
				if vw.recent[i].Clicked(gtx) {
					project.OnClick()
				}
				return navpanel.LayoutProject(gtx, th, &vw.recent[i], project)
			}))
		}
	}

	children = append(children,
		layout.Rigid(layout.Spacer{Height: unit.Dp(24)}.Layout),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return layoutLink(gtx, th, &vw.links[0], i18n.Translate("About Typstify")) }),
				layout.Rigid(func(gtx C) D { return layoutLink(gtx, th, &vw.links[1], i18n.Translate("About TPIX")) }),
			)
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (vw *WelcomeView) layoutTitle(gtx C, th *theme.Theme) D {
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(14))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			size := gtx.Dp(unit.Dp(52))
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = size, size
			gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = size, size
			return gvimg.ImageStyle{Src: appIcon}.Layout(gtx)
		}),
		layout.Flexed(1, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(2))}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize*1.7, i18n.Translate("Typstify"))
					lb.Font.Weight = font.SemiBold
					return lb.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					slogan := i18n.Translate("Crafting Typst documents at the speed of thought.")
					if name := vw.srv.Settings().Tpix().Username; name != "" {
						slogan = i18n.Translate("Welcome, %s!", name)
					}
					lb := material.Label(th.Theme, th.TextSize, slogan)
					lb.Color = widgets.MutedColor(th)
					return lb.Layout(gtx)
				}),
			)
		}),
	)
}

func (vw *WelcomeView) layoutAction(gtx C, th *theme.Theme, click *widget.Clickable, action welcomeAction) D {
	inset := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(8), Right: unit.Dp(8)}
	return widgets.Row(gtx, th, click, false, inset, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(12))}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return action.icon.Layout(gtx, th.ContrastBg, th.TextSize*1.3) }),
			layout.Flexed(1, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize, action.text)
				lb.MaxLines = 1
				return lb.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = 0
				chords := vw.srv.Keymap().Bindings(action.id)
				if len(chords) == 0 {
					return D{}
				}
				return widgets.KeyCaps(gtx, th, chords[0].Keys())
			}),
		)
	})
}

func layoutLink(gtx C, th *theme.Theme, click *widget.Clickable, text string) D {
	return widgets.Row(gtx, th, click, false, layout.UniformInset(unit.Dp(8)), func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(5))}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.9, text)
				lb.Color = widgets.MutedColor(th)
				return lb.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D { return linkIcon.Layout(gtx, widgets.FaintColor(th), th.TextSize*0.9) }),
		)
	})
}
