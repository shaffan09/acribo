package editors

import (
	"image"
	"path/filepath"
	"strings"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/service"
	"acribo/ui/history"
	"acribo/widgets"
	appIcons "acribo/widgets/icons"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
)

var (
	headerChevronIcon = appIcons.NewSvgIcon(appIcons.ChevronRight)
	historyIcon       = appIcons.NewSvgIcon(appIcons.History)
)

// HeaderHeight is the height of the bar above the text.
const HeaderHeight = unit.Dp(28)

type editorHeaderAction struct {
	Name      string
	Shortcut  func() string
	Icon      *appIcons.SvgIcon
	OnClicked func(gtx C)
	// Active reports whether a mode is switched on. It can be nil.
	Active func() bool
}

type editorHeader struct {
	rootDir     string
	currentPath string
	segments    []breadcrumbSegment
	pathList    layout.List
	actions     []editorHeaderAction
	actionState []widgets.IconButton
}

type breadcrumbSegment struct {
	label   string
	current bool
}

func newEditorHeader(rootDir, currentPath string, actions []editorHeaderAction) *editorHeader {
	eh := &editorHeader{
		rootDir: rootDir,
		actions: actions,
	}
	eh.pathList.Axis = layout.Horizontal
	eh.actionState = make([]widgets.IconButton, len(actions))
	eh.SetCurrentPath(currentPath)
	return eh
}

func (eh *editorHeader) SetCurrentPath(path string) {
	if eh.currentPath == path {
		return
	}

	eh.currentPath = path
	eh.segments = buildBreadcrumbSegments(eh.rootDir, path)
}

func (eh *editorHeader) Layout(gtx C, th *theme.Theme) D {
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(HeaderHeight))
	gtx.Constraints = layout.Exact(size)
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()

	return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(10)}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				gtx.Constraints.Min.Y = 0
				return eh.layoutSegments(gtx, th)
			}),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return eh.layoutActions(gtx, th)
			}),
		)
	})
}

func (eh *editorHeader) layoutSegments(gtx C, th *theme.Theme) D {
	if len(eh.segments) == 0 {
		return D{}
	}

	return eh.pathList.Layout(gtx, len(eh.segments), func(gtx C, index int) D {
		segment := eh.segments[index]
		return layout.Flex{
			Axis:      layout.Horizontal,
			Alignment: layout.Middle,
		}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				label := material.Label(th.Theme, th.TextSize*0.9, segment.label)
				if segment.current {
					label.Color = widgets.MutedColor(th)
				} else {
					label.Color = widgets.FaintColor(th)
				}
				return label.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				if index == len(eh.segments)-1 {
					return D{}
				}
				return layout.Inset{
					Left:  unit.Dp(3),
					Right: unit.Dp(3),
				}.Layout(gtx, func(gtx C) D {
					return headerChevronIcon.Layout(gtx, widgets.FaintColor(th), th.TextSize*0.9)
				})
			}),
		)
	})
}

func (eh *editorHeader) layoutActions(gtx C, th *theme.Theme) D {
	children := make([]layout.FlexChild, 0, len(eh.actions))
	for i, action := range eh.actions {
		btn := &eh.actionState[i]
		children = append(children, layout.Rigid(func(gtx C) D {
			if btn.Clicked(gtx) && action.OnClicked != nil {
				action.OnClicked(gtx)
			}
			return btn.Layout(gtx, th, widgets.IconButtonStyle{
				Icon: action.Icon, Tip: action.Name, Shortcut: action.Shortcut(), TipSide: layout.W, Size: unit.Dp(22),
				Active: action.Active != nil && action.Active(),
			})
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

func buildBreadcrumbSegments(rootDir, currentPath string) []breadcrumbSegment {
	if currentPath == "" {
		return nil
	}

	if rel, ok := relativePath(rootDir, currentPath); ok {
		segments := splitBreadcrumbPath(rel)
		if len(segments) == 0 {
			segments = []string{filepath.Base(currentPath)}
		}

		rootLabel := filepath.Base(rootDir)
		if rootLabel == "" {
			rootLabel = rootDir
		}

		return appendBreadcrumbSegments(rootLabel, segments)
	}

	return appendBreadcrumbSegments("", splitBreadcrumbPath(filepath.Clean(currentPath)))
}

func appendBreadcrumbSegments(root string, parts []string) []breadcrumbSegment {
	segments := make([]breadcrumbSegment, 0, len(parts)+1)
	if root != "" && root != "." {
		segments = append(segments, breadcrumbSegment{label: root})
	}

	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		segments = append(segments, breadcrumbSegment{label: part})
	}

	if len(segments) == 0 {
		segments = append(segments, breadcrumbSegment{label: filepath.Base(root)})
	}

	segments[len(segments)-1].current = true
	return segments
}

func relativePath(rootDir, currentPath string) (string, bool) {
	if rootDir == "" {
		return "", false
	}

	rel, err := filepath.Rel(rootDir, currentPath)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", false
	}

	return rel, true
}

func splitBreadcrumbPath(path string) []string {
	clean := filepath.Clean(path)
	volume := filepath.VolumeName(clean)
	if volume != "" {
		clean = strings.TrimPrefix(clean, volume)
	}

	clean = strings.TrimPrefix(clean, string(filepath.Separator))
	parts := strings.Split(clean, string(filepath.Separator))
	if volume != "" {
		return append([]string{volume}, parts...)
	}

	if filepath.IsAbs(path) {
		return append([]string{string(filepath.Separator)}, parts...)
	}

	return parts
}

// historyAction shows the older versions of the file.
func historyAction(srv *service.ServiceFacade, file func() string) editorHeaderAction {
	return editorHeaderAction{
		Name:      i18n.Translate("Version History"),
		Shortcut:  func() string { return srv.Keymap().Label(keymap.ShowHistory) },
		Icon:      historyIcon,
		OnClicked: func(gtx C) { srv.RequestSwitch(history.Intent(file())) },
	}
}
