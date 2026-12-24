package ui

import (
	"image"
	"log"

	"acribo/i18n"
	"acribo/lsp"
	"acribo/service/bus"
	"acribo/service/settings"
	"acribo/toolchain"
	"acribo/ui/dialog"
	"acribo/ui/editors"
	"acribo/ui/statusbar"
	"acribo/ui/tour"
	"acribo/widgets"
	"gioui.org/unit"
	"github.com/oligo/gioview/view"
)

// startOnboarding offers to install missing executables, and shows the tour afterwards if
// Acribo is new to the user.
func (hv *HomeView) startOnboarding() {
	hv.queue.Post(func() {
		if dialog.NeedsSetup(hv.srv) {
			hv.tourAfterSetup = true
			hv.showSetup()
			return
		}
		hv.startPendingTour()
	})
}

func (hv *HomeView) showSetup() {
	hv.request(view.Intent{Target: dialog.SetupDialogViewID, ShowAsModal: true})
}

func (hv *HomeView) startPendingTour() {
	if hv.srv.Settings().Onboarding().Tour == settings.TourPending {
		hv.startTour()
	}
}

// startTour explains the window with the current project, or with a sample if there is none.
func (hv *HomeView) startTour() {
	if hv.srv.CurrentProjectDir() == "" {
		file, err := tour.CreateSample(hv.srv.Settings().General().RootDir)
		if err != nil {
			log.Println("create sample document failed: ", err)
		} else {
			hv.sidebar.Explorer().OpenPath(file)
		}
	}
	hv.tour.Start()
}

// onComponentInstalled uses an executable as soon as it is installed.
func (hv *HomeView) onComponentInstalled(topic string, data any) {
	evt, ok := data.(bus.ComponentEvent)
	if !ok {
		return
	}
	hv.queue.Post(func() {
		id := toolchain.ID(evt.ID)
		name := toolchain.Get(id).Name
		msg := statusbar.Notification{Content: i18n.Translate("%s is installed.", name)}
		if evt.Err != nil {
			msg = statusbar.Notification{Content: evt.Err.Error(), Level: 2}
		} else {
			hv.srv.UseComponent(id)
		}
		hv.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, msg)
	})
}

// tourHost connects the tour with the window.
type tourHost struct{ *HomeView }

func (h tourHost) HasTarget(target tour.Target) bool {
	switch target {
	case tour.Editor, tour.EditorHeader:
		_, ok := h.CurrentView().(*editors.TypstEditor)
		return ok
	case tour.Preview:
		return h.canPreview()
	case tour.PreviewButton:
		return !h.canPreview()
	}
	return true
}

// canPreview reports whether the preview can be shown in the window.
func (h tourHost) canPreview() bool {
	return h.srv.CurrentProjectDir() != "" && lsp.Available() && !h.previewer.InBrowser()
}

func (h tourHost) ShowTarget(target tour.Target) {
	if target == tour.Preview && !h.previewer.IsVisible() {
		h.previewer.Show()
	}
}

func (h tourHost) TourFinished() {
	h.focusEditor = true
	onboarding := h.srv.Settings().Onboarding()
	if onboarding.Tour == settings.TourDone {
		return
	}
	onboarding.Tour = settings.TourDone
	if err := onboarding.Save(); err != nil {
		log.Println("save settings failed: ", err)
	}
}

// markMain stores the areas of the main area, which starts at origin.
func (hv *HomeView) markMain(gtx C, origin, size image.Point, previewWidth int) {
	document := image.Rectangle{Max: size}.Add(origin)
	if previewWidth > 0 {
		hv.areas[tour.Preview] = image.Rect(document.Max.X-previewWidth, document.Min.Y, document.Max.X, document.Max.Y)
		document.Max.X -= previewWidth
	}
	if _, ok := hv.CurrentView().(*editors.TypstEditor); ok {
		hv.areas[tour.Editor] = document
		header := document
		header.Max.Y = header.Min.Y + gtx.Dp(editors.HeaderHeight)
		hv.areas[tour.EditorHeader] = header
	}
}

// markActions stores the areas of the buttons at the end of the tabs, given their widths.
func (hv *HomeView) markActions(gtx C, right int, widths [4]int) {
	gap, pad := gtx.Dp(unit.Dp(4)), gtx.Dp(unit.Dp(2))
	height := gtx.Dp(widgets.HeaderHeight)
	var buttons [4]image.Rectangle
	x := right - gtx.Dp(actionsInset)
	for i := len(widths) - 1; i >= 0; i-- {
		buttons[i] = image.Rect(x-widths[i], (height-widths[i])/2, x, (height+widths[i])/2).Inset(-pad)
		x -= widths[i] + gap
	}
	hv.areas[tour.SearchButton] = buttons[0]
	hv.areas[tour.PreviewButton] = buttons[1]
	hv.areas[tour.Actions] = buttons[2].Union(buttons[3])
}

// hidesPreview reports whether something is drawn above of the preview. Its native webview
// would cover that.
func (hv *HomeView) hidesPreview() bool {
	return hv.hasModal || hv.palette.IsVisible() ||
		hv.tour.IsVisible() && (hv.tour.Target() != tour.Preview || hv.tour.Covers(hv.areas[tour.Preview]))
}
