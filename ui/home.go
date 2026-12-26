package ui

import (
	"image"
	"log"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/lsp"
	"acribo/service"
	"acribo/service/bus"
	"acribo/service/settings"
	"acribo/ui/assistant"
	"acribo/ui/changes"
	"acribo/ui/dialog"
	"acribo/ui/formula"
	"acribo/ui/navpanel"
	"acribo/ui/preview"
	"acribo/ui/problems"
	"acribo/ui/references"
	"acribo/ui/search"
	st "acribo/ui/settings"
	"acribo/ui/statusbar"
	"acribo/ui/tour"
	"acribo/utils"
	"acribo/widgets"
	"acribo/widgets/console"
	"acribo/widgets/icons"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

var (
	previewIcon   = icons.NewSvgIcon(icons.Columns2)
	exportIcon    = icons.NewSvgIcon(icons.FileDown)
	assistantIcon = icons.NewSvgIcon(icons.Sparkles)
	slidesIcon    = icons.NewSvgIcon(icons.Presentation)
	reloadIcon    = icons.NewSvgIcon(icons.RefreshCcw)
	closeIcon     = icons.NewSvgIcon(icons.X)
)

// Sizes of the panels.
const (
	minMainWidth      = unit.Dp(320)
	minExplorerWidth  = unit.Dp(180)
	maxExplorerWidth  = unit.Dp(560)
	minAssistantWidth = unit.Dp(280)
	maxAssistantWidth = unit.Dp(900)
)

// previewable is implemented by views that render preview related controls in
// their own chrome. The preview panel itself is project level and drawn by the home view.
type previewable interface {
	SetPreviewer(previewer *preview.Previewer)
}

// sourceNavigator is implemented by views which can show a source position of a file.
type sourceNavigator interface {
	File() string
	GoTo(resolve func(text string) (line, col int))
}

// focuser is implemented by views which can take the keyboard focus.
type focuser interface {
	Focus(gtx C)
}

// shortcutReplacer is implemented by views which use some global shortcuts for other commands
// while they have the focus.
type shortcutReplacer interface {
	ReplacesShortcuts(gtx C) []keymap.Scope
}

// visualToggler is implemented by views which can switch to the visual editor and back.
type visualToggler interface {
	ToggleVisual()
}

// HomeView is the content of the window. The activity rail and the explorer are at one
// side, the assistant can be docked at any side, and the remaining space is used by the
// tabs with the preview and the console.
type HomeView struct {
	view.ViewManager
	window *app.Window
	srv    *service.ServiceFacade
	queue  utils.UIQueue

	rail      *navpanel.Rail
	sidebar   *navpanel.NavDrawer
	tabbar    *navpanel.Tabbar
	statusBar *statusbar.StatusBar
	assistant *assistant.Panel
	palette   *search.Palette
	welcome   *WelcomeView
	tour      *tour.Tour
	// areas are the positions of the parts of the window in the last frame.
	areas map[tour.Target]image.Rectangle
	// tourAfterSetup is set while the dialog to install components is shown at the start.
	tourAfterSetup bool

	explorerDock  widgets.Dock
	assistantDock widgets.Dock
	// assistantOpen is set if the assistant is shown at a side. It is not saved, as showing
	// it starts the agent.
	assistantOpen bool

	// The panel below the views shows the console or the problems. It is visible if
	// ShowConsole of the console is set.
	consolePanel   *console.Console
	problems       *problems.Panel
	showProblems   bool
	consoleTab     widget.Clickable
	problemsTab    widget.Clickable
	consoleResizer widgets.Resize
	consoleBar     *widgets.ResizeBar

	previewer      *preview.Previewer
	previewResizer widgets.Resize
	previewBar     *widgets.ResizeBar

	searchBtn, previewBtn, exportBtn, assistantBtn widgets.IconButton
	slidesBtn, reloadBtn, hidePreviewBtn           widgets.IconButton

	// focusEditor requests the keyboard focus for the current view.
	focusEditor bool
	sequence    keySequence
	title       string
	// hideSidebar is kept for each window. The last change is used for new ones.
	hideSidebar bool
	choosing    atomic.Bool
	hasModal    bool
}

func (hv *HomeView) ID() string {
	return "Home"
}

func (hv *HomeView) update(gtx C) {
	hv.queue.Run()
	hv.sidebar.Explorer().Update(gtx)
	hv.assistant.Update()
	if next := hv.srv.References().Update(gtx.Now); !next.IsZero() {
		gtx.Execute(op.InvalidateCmd{At: next})
	}
	hv.srv.References().Watch()

	hv.hasModal = false
	for range hv.ModalViews() {
		hv.hasModal = true
	}

	// A key is delivered to the first one asking for it, so this has to be done before any
	// widget is updated.
	hv.tour.Update(gtx)
	hv.runShortcuts(gtx)
	wasVisible := hv.palette.IsVisible()
	hv.palette.Update(gtx)
	if wasVisible && !hv.palette.IsVisible() && !hv.assistantVisible() {
		hv.focusEditor = true
	}

	if console, chat := hv.statusBar.Update(gtx); console {
		hv.Run(keymap.ToggleConsole)
	} else if chat {
		hv.Run(keymap.ToggleAssistant)
	}
	hv.problems.Update(gtx)
	if hv.consoleTab.Clicked(gtx) {
		hv.showProblems = false
	}
	if hv.problemsTab.Clicked(gtx) {
		hv.showProblems = true
	}

	hv.previewer.Update(gtx)
	if jump := hv.srv.TakeSourceJump(); jump != nil {
		hv.openSource(gtx, *jump)
	}

	for btn, id := range map[*widgets.IconButton]keymap.ID{
		&hv.searchBtn:      keymap.SearchFiles,
		&hv.previewBtn:     keymap.TogglePreview,
		&hv.exportBtn:      keymap.Export,
		&hv.assistantBtn:   keymap.ToggleAssistant,
		&hv.hidePreviewBtn: keymap.TogglePreview,
	} {
		if btn.Clicked(gtx) {
			hv.Run(id)
		}
	}
	if hv.slidesBtn.Clicked(gtx) {
		hv.previewer.ToggleMode()
	}
	if hv.reloadBtn.Clicked(gtx) {
		hv.previewer.Restart()
	}
}

func (hv *HomeView) Layout(gtx C, th *theme.Theme, deco *widget.Decorations, title string) layout.Dimensions {
	hv.update(gtx)
	widgets.FillBackground(gtx, th.Bg)
	hv.layoutSequence(gtx)

	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D { return hv.layoutPanels(gtx, th) }),
		layout.Rigid(func(gtx C) D { return hv.statusBar.Layout(gtx, th) }),
	)

	hv.palette.Layout(gtx, th)
	hv.layoutModals(gtx, th)
	hv.tour.Layout(gtx, th, hv.areas)

	if hv.focusEditor {
		hv.focusEditor = false
		if vw, ok := hv.CurrentView().(focuser); ok && !hv.palette.IsVisible() {
			vw.Focus(gtx)
		}
	}
	hv.updateTitle()
	return dims
}

// updateTitle shows the file and the project in the title, to tell the windows apart.
func (hv *HomeView) updateTitle() {
	title := "Acribo"
	if project := hv.srv.CurrentProjectDir(); project != "" {
		title = filepath.Base(project)
	}
	if vw := hv.CurrentView(); vw != nil {
		if project := hv.srv.CurrentProjectDir(); project != "" {
			title = vw.Title() + " — " + title
		} else {
			title = vw.Title()
		}
	}
	if title != hv.title {
		hv.title = title
		hv.window.Option(app.Title(title))
	}
}

func (hv *HomeView) layoutModals(gtx C, th *theme.Theme) {
	var modals []*view.ModalView
	for modal := range hv.ModalViews() {
		modal.Halted = true
		modal.MaxWidth = unit.Dp(960)
		if modal.ID() == dialog.SetupDialogViewID {
			modal.MaxWidth = unit.Dp(640)
		}
		modal.MaxHeight = 0.8
		modal.Radius = widgets.RadiusLarge
		modal.Padding = layout.Inset{Top: unit.Dp(24), Bottom: unit.Dp(24), Left: unit.Dp(20), Right: unit.Dp(20)}
		modals = append(modals, modal)
	}

	for i, modal := range modals {
		modal.ShowUp(gtx)
		if i == len(modals)-1 {
			modal.Halted = false
		}

		if modal.IsClosed(gtx) {
			// It is the top most view.
			hv.FinishModalView()
			if id := modal.ID(); id == formula.DialogViewID || id == dialog.LinkDialogViewID || len(modals) == 1 && (id == references.CiteDialogViewID || id == references.AddDialogViewID) {
				hv.focusEditor = true
			} else if id == dialog.SetupDialogViewID && hv.tourAfterSetup {
				hv.tourAfterSetup = false
				hv.startPendingTour()
			}
			gtx.Execute(op.InvalidateCmd{})
		} else {
			modal.Layout(gtx, th)
		}
	}
}

// layoutPanels arranges the rail, the explorer, the assistant and the main area.
func (hv *HomeView) layoutPanels(gtx C, th *theme.Theme) D {
	size := gtx.Constraints.Max
	places := hv.layoutSettings()
	explorerRight := places.ExplorerSide == settings.PlaceRight
	assistantRight := places.AssistantPlace != settings.PlaceLeft
	showExplorer, showAssistant := hv.sidebarVisible(), hv.assistantDocked()

	// The panels shrink before the main area gets too small.
	available := size.X - gtx.Dp(navpanel.RailWidth) - gtx.Dp(minMainWidth)
	explorerWidth, assistantWidth := 0, 0
	if showExplorer {
		reserved := 0
		if showAssistant {
			reserved = gtx.Dp(minAssistantWidth)
		}
		explorerWidth = hv.explorerDock.Update(gtx, explorerRight, available-reserved)
		if hv.explorerDock.Resized() {
			hv.saveLayout(func(l *settings.LayoutSettings) { l.ExplorerWidth = float32(hv.explorerDock.Width) })
		}
	}
	if showAssistant {
		assistantWidth = hv.assistantDock.Update(gtx, assistantRight, available-explorerWidth)
		if hv.assistantDock.Resized() {
			hv.saveLayout(func(l *settings.LayoutSettings) { l.AssistantWidth = float32(hv.assistantDock.Width) })
		}
	}

	rail := func(gtx C) D {
		return hv.rail.Layout(gtx, th, explorerRight, showExplorer, hv.sidebar.Current())
	}
	explorer := func(gtx C) D {
		if !showExplorer {
			return D{}
		}
		return hv.explorerDock.Layout(gtx, th, explorerRight, explorerWidth, th.Bg2, func(gtx C) D { return hv.sidebar.Layout(gtx, th) })
	}
	chat := func(gtx C) D {
		if !showAssistant {
			return D{}
		}
		return hv.assistantDock.Layout(gtx, th, assistantRight, assistantWidth, th.Bg, func(gtx C) D { return hv.assistant.Layout(gtx, th, true) })
	}

	mainX := 0
	if !explorerRight {
		mainX += gtx.Dp(navpanel.RailWidth) + explorerWidth
	}
	if !assistantRight {
		mainX += assistantWidth
	}
	clear(hv.areas)
	railX, sidebar := 0, image.Rect(0, 0, gtx.Dp(navpanel.RailWidth)+explorerWidth, size.Y)
	if explorerRight {
		railX = size.X - gtx.Dp(navpanel.RailWidth)
		sidebar = sidebar.Add(image.Pt(size.X-sidebar.Dx(), 0))
	}
	hv.areas[tour.Sidebar] = sidebar
	mainArea := layout.Flexed(1, func(gtx C) D { return hv.layoutMain(gtx, th, mainX) })

	// The explorer is at the edge of the window.
	var children []layout.FlexChild
	if !explorerRight {
		children = append(children, layout.Rigid(rail), layout.Rigid(explorer))
	}
	if !assistantRight {
		children = append(children, layout.Rigid(chat))
	}
	children = append(children, mainArea)
	if assistantRight {
		children = append(children, layout.Rigid(chat))
	}
	if explorerRight {
		children = append(children, layout.Rigid(explorer), layout.Rigid(rail))
	}
	layout.Flex{}.Layout(gtx, children...)
	hv.areas[tour.SettingsButton] = hv.rail.SettingsArea.Add(image.Pt(railX, 0))
	return D{Size: size}
}

// layoutMain lays out the tabs and the current view. originX is the position of the area
// in the window.
func (hv *HomeView) layoutMain(gtx C, th *theme.Theme, originX int) D {
	gtx.Constraints.Min = gtx.Constraints.Max
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return hv.layoutTabStrip(gtx, th, originX) }),
		layout.Flexed(1, func(gtx C) D {
			origin := image.Pt(originX, gtx.Dp(widgets.HeaderHeight))
			if !hv.consolePanel.ShowConsole {
				return hv.layoutView(gtx, th, origin)
			}
			return hv.consoleResizer.Layout(gtx,
				func(gtx C) D { return hv.layoutView(gtx, th, origin) },
				func(gtx C) D {
					if hv.showProblems {
						return hv.problems.Layout(gtx, th)
					}
					return hv.consolePanel.Layout(gtx, th)
				},
				func(gtx C) D { return hv.consoleBar.Layout(gtx, th) },
			)
		}),
	)
}

// toggleBottomPanel shows the problems or the console, or hides them.
func (hv *HomeView) toggleBottomPanel(problems bool) {
	hv.consolePanel.ShowConsole = !hv.consolePanel.ShowConsole || hv.showProblems != problems
	hv.showProblems = problems
}

// layoutBottomTabs lays out the buttons to switch between the console and the problems.
func (hv *HomeView) layoutBottomTabs(gtx C, th *theme.Theme) D {
	title := i18n.Translate("Problems")
	if errors, warnings := hv.problems.Counts(); errors+warnings > 0 {
		title += " " + strconv.Itoa(errors+warnings)
	}
	return layout.Flex{Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return widgets.Choice(gtx, th, &hv.consoleTab, i18n.Translate("Console"), !hv.showProblems)
		}),
		layout.Rigid(func(gtx C) D { return widgets.Choice(gtx, th, &hv.problemsTab, title, hv.showProblems) }),
	)
}

// actionsInset is the space at both sides of the buttons next to the tabs.
const actionsInset = unit.Dp(8)

// layoutTabStrip lays out the tabs, and the actions of the project next to them.
func (hv *HomeView) layoutTabStrip(gtx C, th *theme.Theme, originX int) D {
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(widgets.HeaderHeight))
	paint.FillShape(gtx.Ops, th.Bg2, clip.Rect{Max: size}.Op())
	line := max(1, gtx.Dp(unit.Dp(1)))
	paint.FillShape(gtx.Ops, widgets.LineColor(th), clip.Rect{Min: image.Pt(0, size.Y-line), Max: size}.Op())
	gtx.Constraints = layout.Exact(size)

	km := hv.srv.Keymap()
	var widths [4]int
	next := 0
	action := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string, id keymap.ID, active, enabled bool) layout.FlexChild {
		i := next
		next++
		return layout.Rigid(func(gtx C) D {
			if !enabled {
				gtx = gtx.Disabled()
			}
			// The preview covers everything below the tabs, so the tips are at the side.
			dims := btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, Shortcut: km.Label(id), TipSide: layout.W, Active: active})
			widths[i] = dims.Size.X
			return dims
		})
	}
	hasProject := hv.srv.CurrentProjectDir() != ""

	defer func() { hv.markActions(gtx, originX+size.X, widths) }()
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D { return hv.tabbar.Layout(gtx, th) }),
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			return layout.Inset{Left: actionsInset, Right: actionsInset}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(4))}.Layout(gtx,
					action(&hv.searchBtn, searchIcon, i18n.Translate("Search"), keymap.SearchFiles, false, true),
					action(&hv.previewBtn, previewIcon, i18n.Translate("Preview"), keymap.TogglePreview, hv.previewer.IsVisible(), hasProject),
					action(&hv.exportBtn, exportIcon, i18n.Translate("Export"), keymap.Export, false, hasProject),
					action(&hv.assistantBtn, assistantIcon, i18n.Translate("AI Assistant"), keymap.ToggleAssistant, hv.assistantVisible(), true),
				)
			})
		}),
	)
}

// openSource moves the caret to the source of an element clicked in the preview.
func (hv *HomeView) openSource(gtx C, jump lsp.SourceJump) {
	resolve := hv.previewer.ResolveJump(gtx.Now, jump)

	// Ignore elements generated by packages.
	rel, err := filepath.Rel(hv.srv.CurrentProjectDir(), jump.File)
	if err != nil || !filepath.IsLocal(rel) {
		return
	}

	hv.previewer.KeepPage = true
	nav := hv.navigateTo(jump.File)
	hv.previewer.KeepPage = false
	if nav != nil {
		nav.GoTo(resolve)
		// The webview has the keyboard focus after it is clicked.
		go hv.window.Run(preview.FocusWindow)
	}
}

// navigateTo shows a file and returns its view, or nil if it has no source text.
func (hv *HomeView) navigateTo(file string) sourceNavigator {
	isTarget := func(v view.View) bool {
		nav, ok := v.(sourceNavigator)
		return ok && filepath.Clean(nav.File()) == filepath.Clean(file)
	}

	if !isTarget(hv.CurrentView()) {
		if idx := slices.IndexFunc(hv.OpenedViews(), isTarget); idx >= 0 {
			hv.SwitchTab(idx)
		} else if err := hv.sidebar.Explorer().OpenFile(file); err != nil {
			log.Println("open source file failed: ", err)
			return nil
		}
	}
	if cv := hv.CurrentView(); isTarget(cv) {
		return cv.(sourceNavigator)
	}
	return nil
}

// layoutView lays out the current view and the preview next to it.
func (hv *HomeView) layoutView(gtx C, th *theme.Theme, origin image.Point) D {
	current := func(gtx C) D {
		cv := hv.CurrentView()
		if cv == nil {
			return hv.welcome.Layout(gtx, th)
		}
		if pv, ok := cv.(previewable); ok {
			pv.SetPreviewer(hv.previewer)
		}
		return cv.Layout(gtx, th)
	}

	// The preview belongs to the project instead of the active view, so it stays visible
	// while switching tabs.
	size := gtx.Constraints.Max
	if !hv.previewer.IsVisible() || hv.srv.CurrentProjectDir() == "" {
		hv.markMain(gtx, origin, size, 0)
		return current(gtx)
	}

	width := size.X
	return hv.previewResizer.Layout(gtx, current,
		func(gtx C) D {
			hv.markMain(gtx, origin, size, gtx.Constraints.Max.X)
			return hv.layoutPreview(gtx, th, origin.Add(image.Pt(width-gtx.Constraints.Max.X, 0)))
		},
		func(gtx C) D { return hv.previewBar.Layout(gtx, th) },
	)
}

func (hv *HomeView) layoutPreview(gtx C, th *theme.Theme, origin image.Point) D {
	button := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip string, active bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, TipSide: layout.W, Active: active, Size: unit.Dp(24)})
		})
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return widgets.PanelHeader(gtx, th, th.Bg, layout.Inset{Left: unit.Dp(14), Right: unit.Dp(8)}, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(2))}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D {
						lb := material.Label(th.Theme, th.TextSize, i18n.Translate("Preview"))
						lb.Font.Weight = font.SemiBold
						lb.MaxLines = 1
						return lb.Layout(gtx)
					}),
					button(&hv.slidesBtn, slidesIcon, i18n.Translate("Show as Slides"), hv.previewer.Mode() == lsp.SlidePreviewMode),
					button(&hv.reloadBtn, reloadIcon, i18n.Translate("Reload"), false),
					button(&hv.hidePreviewBtn, closeIcon, i18n.Translate("Close"), false),
				)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			// The native webview covers everything, so it is hidden below other layers.
			if hv.hidesPreview() {
				widgets.FillBackground(gtx, th.Bg2)
				return D{Size: gtx.Constraints.Max}
			}
			hv.srv.PreviewOrigin = origin.Add(image.Pt(0, gtx.Dp(widgets.HeaderHeight)))
			return hv.previewer.Layout(gtx, th)
		}),
	)
}

func (hv *HomeView) OnClose() {
	hv.sidebar.Close()
	if hv.previewer != nil {
		hv.previewer.Destroy()
	}
}

// paletteHost connects the search palette with the window.
type paletteHost struct{ *HomeView }

func (h paletteHost) ProjectDir() string { return h.srv.CurrentProjectDir() }

func (h paletteHost) OpenedFiles() []string {
	var files []string
	for _, vw := range h.OpenedViews() {
		if nav, ok := vw.(sourceNavigator); ok {
			files = append(files, nav.File())
		}
	}
	return files
}

func (h paletteHost) OpenFile(path string, line, col int) {
	h.focusEditor = true
	if nav := h.navigateTo(path); nav != nil && line >= 0 {
		nav.GoTo(func(string) (int, int) { return line, col })
	}
}

func newHome(window *app.Window, srv *service.ServiceFacade) *HomeView {
	vm := view.DefaultViewManager(window)
	places := srv.Settings().Layout()

	hv := &HomeView{
		ViewManager:    vm,
		window:         window,
		srv:            srv,
		tabbar:         navpanel.NewTabbar(vm),
		statusBar:      statusbar.NewStatusBar(srv, vm),
		previewer:      preview.NewPreviewer(srv),
		consolePanel:   console.NewConsolePanel(srv.Console()),
		consoleResizer: widgets.Resize{Axis: layout.Vertical, Ratio: 0.7},
		consoleBar:     widgets.NewResizeBar(layout.Horizontal),
		previewResizer: widgets.Resize{Axis: layout.Horizontal, Ratio: 0.5},
		previewBar:     widgets.NewResizeBar(layout.Vertical),
		explorerDock:   widgets.Dock{Width: unit.Dp(places.ExplorerWidth), MinWidth: minExplorerWidth, MaxWidth: maxExplorerWidth},
		hideSidebar:    places.HideSidebar == "true",
		areas:          make(map[tour.Target]image.Rectangle),
		assistantDock:  widgets.Dock{Width: unit.Dp(places.AssistantWidth), MinWidth: minAssistantWidth, MaxWidth: maxAssistantWidth},
	}
	hv.queue.Invalidate = vm.Invalidate
	hv.sidebar = navpanel.NewNavDrawer(vm, srv, hv.Run, references.Host{Open: hv.openReference, Cite: hv.cite, Run: hv.Run, Add: hv.addReference},
		changes.Host{Show: func(change utils.GitFileChange) { hv.request(changes.Intent(change)) }})
	hv.rail = navpanel.NewRail(srv, hv.Run, func() { hv.request(st.Intent(st.TpixTab)) })
	hv.assistant = assistant.NewPanel(srv, hv.previewer, hv.Run, vm.Invalidate)
	hv.assistant.OpenSettings = func() { hv.request(st.Intent(st.AgentTab)) }
	hv.palette = search.NewPalette(paletteHost{hv}, srv.Keymap(), vm.Invalidate)
	hv.problems = problems.NewPanel(srv, func(file string, resolve func(text string) (line, col int)) {
		hv.focusEditor = true
		if nav := hv.navigateTo(file); nav != nil {
			nav.GoTo(resolve)
		}
	})
	hv.problems.Title, hv.consolePanel.Title = hv.layoutBottomTabs, hv.layoutBottomTabs
	hv.problems.Close = func() { hv.consolePanel.ShowConsole = false }
	hv.welcome = &WelcomeView{srv: srv, run: hv.Run}
	hv.tour = tour.New(tourHost{hv}, srv.Keymap())
	srv.EventBus().Subscribe(hv, "home.onComponentInstalled", bus.TopicComponentInstalled, hv.onComponentInstalled)
	srv.EventBus().Subscribe(hv, "home.onShowProblems", bus.TopicShowProblems, func(string, any) {
		hv.queue.Post(func() { hv.showProblems, hv.consolePanel.ShowConsole = true, true })
	})
	return hv
}
