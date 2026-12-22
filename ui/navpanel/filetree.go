package navpanel

import (
	"image/color"
	"log"
	"os"
	"path/filepath"
	"slices"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/explorer"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/service"
	"looz.ws/typstify/service/bus"
	"looz.ws/typstify/ui/dialog"
	"looz.ws/typstify/ui/editors"
	"looz.ws/typstify/ui/statusbar"
	"looz.ws/typstify/ui/viewer"
	"looz.ws/typstify/utils"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/filetree"
	"looz.ws/typstify/widgets/icons"
	"looz.ws/typstify/widgets/menu"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var (
	openFolder       = icons.NewSvgIcon(icons.FolderOpen)
	newFolder        = icons.NewSvgIcon(icons.FolderPlus)
	newFileIcon      = icons.NewSvgIcon(icons.FilePlus)
	collapseIcon     = icons.NewSvgIcon(icons.ChevronsDownUp)
	switchSideIcon   = icons.NewSvgIcon(icons.ArrowLeftRight)
	newWindowIcon    = icons.NewSvgIcon(icons.AppWindow)
	closeProjectIcon = icons.NewSvgIcon(icons.FolderX)
)

type FileTreeNav struct {
	title string
	tree  *filetree.TreeView
	srv   *service.ServiceFacade
	vm    view.ViewManager

	run   RunCommand
	queue utils.UIQueue

	newRoot string
	// openAfterSwitch is opened after the project is switched to newRoot.
	openAfterSwitch string
	// revealed is the file of the current view which is selected in the tree.
	revealed string

	projectBtn    widget.Clickable
	projectMenu   widgets.DropMenu
	newFileBtn    widgets.IconButton
	newFolderBtn  widgets.IconButton
	collapseBtn   widgets.IconButton
	moreBtn       widgets.IconButton
	openBtn       widget.Clickable
	createBtn     widget.Clickable
	recentBtns    []widget.Clickable
	recentList    widget.List
	headerWidth   int
	createPending bool
	focusPending  bool
}

// Construct a FileTreeNav object that loads files and folders from rootDir. The skipFolders
// parameter allows you to specify folder name prefixes to exclude from the navigation.
func NewFileTreeNav(title string, srv *service.ServiceFacade, vm view.ViewManager, run RunCommand) *FileTreeNav {
	ftn := &FileTreeNav{
		title: title,
		srv:   srv,
		vm:    vm,
		run:   run,
	}
	ftn.queue.Invalidate = vm.Invalidate

	srv.EventBus().Subscribe(ftn, "filetree", `project\.(switched|create)$`, func(topic string, data interface{}) {
		path, ok := data.(string)
		if !ok {
			panic("not a path")
		}

		ftn.queue.Post(func() { ftn.OpenPath(path) })
	})

	return ftn
}

func (tn *FileTreeNav) switchProject(path string) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if tn.tree != nil && path == tn.tree.Root() {
		return
	}
	if !tn.srv.ClaimProject(path) {
		if tn.openAfterSwitch != "" {
			path = tn.openAfterSwitch
			tn.openAfterSwitch = ""
		}
		tn.srv.ShowProject(path)
		return
	}
	tn.saveLastWorkplace()
	tn.newRoot = path
}

// OpenPath opens a folder as the project, or a file in a new tab. The folder of the file
// becomes the project if there is none.
func (tn *FileTreeNav) OpenPath(path string) {
	if dirExists(path) {
		tn.switchProject(path)
		return
	}
	if tn.tree == nil && tn.newRoot == "" {
		tn.openAfterSwitch = path
		tn.switchProject(filepath.Dir(path))
		return
	}
	if err := tn.OpenFile(path); err != nil {
		tn.notify(err.Error(), 1)
	}
}

// CloseProject closes the project and all its files. They are opened again with the
// project.
func (tn *FileTreeNav) CloseProject() {
	if tn.tree == nil {
		return
	}
	tn.saveLastWorkplace()
	tn.tree.Close()
	tn.tree = nil
	tn.newRoot, tn.openAfterSwitch, tn.revealed = "", "", ""
	tn.focusPending, tn.createPending = false, false
	tn.srv.CloseProject()
}

// OpenFile opens a file in the view for its type.
func (tn *FileTreeNav) OpenFile(path string) error {
	node, err := explorer.NewFileTree(path)
	if err != nil {
		return err
	}
	tn.onFileSelected(node)
	return nil
}

// Focus moves the keyboard focus to the tree when it is laid out.
func (tn *FileTreeNav) Focus() { tn.focusPending = true }

// NewFile creates a file in the selected folder when the explorer is laid out.
func (tn *FileTreeNav) NewFile() { tn.createPending = tn.tree != nil }

func (tn *FileTreeNav) switchRoot() {
	if tn.newRoot == "" {
		return
	}

	newRoot, err := filepath.Abs(tn.newRoot)
	if err != nil {
		log.Println("convert dir to abs dir error: ", err)
		return
	}

	tn.srv.SetProjectDir(newRoot)

	// Restore the workplace.
	states := tn.srv.Workspace().Current().TreeState
	var newTree *filetree.TreeView
	if states != nil {
		restoredTree, err := filetree.RestoreTree(states)
		if err != nil {
			log.Println("Restore file tree error: ", err)
		} else {
			newTree = restoredTree
		}
	}

	if newTree == nil {
		root, err := explorer.NewFileTree(newRoot)
		if err != nil {
			log.Println("open explorer failed: ", err)
			return
		}

		newTree = filetree.NewTreeView(root)
	}

	// set callbacks for file operations
	newTree.OnFileSelectedFunc = tn.onFileSelected
	newTree.OnDropConfirmFunc = onDropConfirmFunc(tn.vm, newTree.Root())
	newTree.OnFileUpdatedFunc = tn.onFileUpdated
	newTree.OnFileRemoveFunc = tn.onFileDeleted
	newTree.OnErrorFunc = func(err error) {
		log.Println("file tree error: ", err)
		tn.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: err.Error(), Level: 1})
	}

	newTree.ExtraMenuOptionProvider = tn.extraMenuOptions
	newTree.NodeMarkerProvider = tn.nodeMarker

	tn.tree = newTree

	files := slices.Clone(tn.srv.Workspace().Current().OpenedFiles)
	if tn.openAfterSwitch != "" {
		files = append(files, tn.openAfterSwitch)
		tn.openAfterSwitch = ""
	}
	for _, file := range files {
		if err := tn.OpenFile(file); err != nil {
			log.Println("open file failed: ", err)
		}
	}

}

func (tn *FileTreeNav) saveLastWorkplace() {
	if tn.tree == nil {
		return
	}

	defer tn.vm.Reset()

	states := tn.tree.Snapshot()
	openedFiles := make([]string, 0)
	views := tn.vm.OpenedViews()
	for _, vw := range views {
		location := vw.Location()
		switch vw.ID() {
		case editors.GenericTextEditorViewID, editors.TypstEditorViewID, viewer.ImgViewerViewID:
			filePath := location.Query().Get("path")
			if filePath != "" {
				openedFiles = append(openedFiles, filePath)
			}
		}
	}

	tn.srv.Workspace().SaveSnapshot(states, openedFiles)
}

func (tn *FileTreeNav) OnClose() {
	tn.saveLastWorkplace()
	if tn.tree != nil {
		tn.tree.Close()
	}
}

func (tn *FileTreeNav) Title() string {
	return tn.title
}

func (tn *FileTreeNav) LayoutHeader(gtx C, th *theme.Theme) D {
	if tn.projectBtn.Clicked(gtx) {
		tn.projectMenu.Toggle(gtx)
	}

	title := i18n.Translate("Explorer")
	if tn.tree != nil {
		title = filepath.Base(tn.tree.Root())
	}
	tn.headerWidth = gtx.Constraints.Max.X

	children := []layout.FlexChild{
		layout.Flexed(1, func(gtx C) D {
			tn.projectMenu.Width = unit.Dp(300)
			button := func(gtx C) D {
				inset := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(4)}
				return widgets.Row(gtx, th, &tn.projectBtn, false, inset, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx C) D {
							gtx.Constraints.Min.X = 0
							lb := material.Label(th.Theme, th.TextSize, title)
							lb.Font.Weight = font.SemiBold
							lb.MaxLines = 1
							return lb.Layout(gtx)
						}),
						layout.Rigid(func(gtx C) D {
							return chevronDownIcon.Layout(gtx, widgets.FaintColor(th), th.TextSize)
						}),
					)
				})
			}
			return widgets.Expand(gtx, func(gtx C) D {
				return tn.projectMenu.Layout(gtx, th, button, tn.projectItems())
			})
		}),
	}
	if tn.tree != nil {
		children = append(children, tn.headerButtons(th)...)
	}
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(2))}.Layout(gtx, children...)
}

// projectItems returns the menu to switch between projects.
func (tn *FileTreeNav) projectItems() []widgets.MenuItem {
	if !tn.projectMenu.IsOpen() {
		return nil
	}
	km := tn.srv.Keymap()
	items := []widgets.MenuItem{
		{Label: i18n.Translate("Open File or Folder"), Detail: km.Label(keymap.OpenPath), Icon: openFolder, OnClick: func() { tn.run(keymap.OpenPath) }},
		{Label: i18n.Translate("New Project"), Detail: km.Label(keymap.NewProject), Icon: newFolder, OnClick: func() { tn.run(keymap.NewProject) }},
		{Label: i18n.Translate("New Window"), Detail: km.Label(keymap.NewWindow), Icon: newWindowIcon, OnClick: func() { tn.run(keymap.NewWindow) }},
		{Label: i18n.Translate("Move Explorer to the Other Side"), Detail: km.Label(keymap.MoveExplorer), Icon: switchSideIcon, OnClick: func() { tn.run(keymap.MoveExplorer) }},
	}
	if tn.tree != nil {
		items = append(items, widgets.MenuItem{Label: i18n.Translate("Close Project"), Detail: km.Label(keymap.CloseProject), Icon: closeProjectIcon, OnClick: func() { tn.run(keymap.CloseProject) }})
	}
	if recent := RecentProjects(tn.srv, 20); len(recent) > 0 {
		items = append(items, widgets.MenuItem{}, widgets.MenuItem{Label: i18n.Translate("Recent Projects")})
		items = append(items, recent...)
	}
	return items
}

func (tn *FileTreeNav) headerButtons(th *theme.Theme) []layout.FlexChild {
	button := func(btn *widgets.IconButton, icon *icons.SvgIcon, tip, shortcut string, onClick func(gtx C)) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			if btn.Clicked(gtx) {
				onClick(gtx)
				gtx.Execute(op.InvalidateCmd{})
			}
			return btn.Layout(gtx, th, widgets.IconButtonStyle{Icon: icon, Tip: tip, Shortcut: shortcut, Size: unit.Dp(24)})
		})
	}

	return []layout.FlexChild{
		button(&tn.newFileBtn, newFileIcon, i18n.Translate("New File"), tn.srv.Keymap().Label(keymap.NewFile), func(gtx C) {
			tn.tree.CreateNode(gtx, explorer.FileNode)
		}),
		button(&tn.newFolderBtn, newFolder, i18n.Translate("New Folder"), "", func(gtx C) {
			tn.tree.CreateNode(gtx, explorer.FolderNode)
		}),
		button(&tn.collapseBtn, collapseIcon, i18n.Translate("Collapse Folders"), "", func(gtx C) {
			tn.tree.CollapseAll()
		}),
		button(&tn.moreBtn, ellipsisIcon, i18n.Translate("More Actions"), "", func(gtx C) {
			tn.tree.ShowRootMenu(f32.Pt(float32(tn.headerWidth), 0))
		}),
	}
}

// Update switches the project if requested. It has to be called in every frame, even if
// the explorer is not visible.
func (tn *FileTreeNav) Update(gtx C) {
	tn.queue.Run()
	if tn.newRoot != "" {
		tn.switchRoot()
		tn.newRoot = ""
		tn.revealed = ""
		gtx.Execute(op.InvalidateCmd{})
	}
}

// revealCurrent selects the file of the current view.
func (tn *FileTreeNav) revealCurrent() {
	current := ""
	if vw := tn.vm.CurrentView(); vw != nil && !vw.Finished() {
		location := vw.Location()
		current = location.Query().Get("path")
	}
	if current == tn.revealed || tn.tree.IsEditing() {
		return
	}
	tn.revealed = current
	if current != "" {
		tn.tree.Reveal(current)
	}
}

func (tn *FileTreeNav) Layout(gtx C, th *theme.Theme) D {
	if tn.tree == nil {
		return tn.layoutEmpty(gtx, th)
	}

	tn.revealCurrent()
	if tn.focusPending {
		tn.focusPending = false
		tn.tree.Focus(gtx)
	}
	if tn.createPending {
		tn.createPending = false
		tn.tree.CreateNode(gtx, explorer.FileNode)
	}
	return tn.tree.Layout(gtx, th)
}

// layoutEmpty offers to open a project.
func (tn *FileTreeNav) layoutEmpty(gtx C, th *theme.Theme) D {
	if tn.openBtn.Clicked(gtx) {
		tn.run(keymap.OpenPath)
	}
	if tn.createBtn.Clicked(gtx) {
		tn.run(keymap.NewProject)
	}

	recent := RecentProjects(tn.srv, 12)
	for len(tn.recentBtns) < len(recent) {
		tn.recentBtns = append(tn.recentBtns, widget.Clickable{})
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(10))}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						lb := material.Label(th.Theme, th.TextSize, i18n.Translate("Open a folder to see its files here."))
						lb.Color = widgets.MutedColor(th)
						return lb.Layout(gtx)
					}),
					layout.Rigid(func(gtx C) D {
						return widgets.Flow{Gap: unit.Dp(8)}.Layout(gtx,
							func(gtx C) D {
								return widgets.ButtonStyle{Text: i18n.Translate("Open"), Icon: openFolder, Primary: true}.Layout(gtx, th, &tn.openBtn)
							},
							func(gtx C) D {
								return widgets.ButtonStyle{Text: i18n.Translate("New Project"), Icon: newFolder}.Layout(gtx, th, &tn.createBtn)
							},
						)
					}),
				)
			})
		}),
		layout.Rigid(func(gtx C) D {
			if len(recent) == 0 {
				return D{}
			}
			return layout.Inset{Left: unit.Dp(12), Top: unit.Dp(8), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.85, i18n.Translate("Recent Projects"))
				lb.Color = widgets.FaintColor(th)
				return lb.Layout(gtx)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			tn.recentList.Axis = layout.Vertical
			return tn.recentList.List.Layout(gtx, len(recent), func(gtx C, i int) D {
				if tn.recentBtns[i].Clicked(gtx) {
					recent[i].OnClick()
				}
				return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx C) D {
					return LayoutProject(gtx, th, &tn.recentBtns[i], recent[i])
				})
			})
		}),
	)
}

// LayoutProject lays out a row to open a recent project.
func LayoutProject(gtx C, th *theme.Theme, click *widget.Clickable, project widgets.MenuItem) D {
	inset := layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(6), Right: unit.Dp(6)}
	return widgets.Row(gtx, th, click, false, inset, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return project.Icon.Layout(gtx, widgets.MutedColor(th), th.TextSize*1.15) }),
			layout.Rigid(func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize, project.Label)
				lb.MaxLines = 1
				return lb.Layout(gtx)
			}),
			layout.Flexed(1, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.9, project.Detail)
				lb.Color = widgets.FaintColor(th)
				lb.MaxLines = 1
				return lb.Layout(gtx)
			}),
		)
	})
}

// onFileUpdated close opened view, and then re-open the updated file.
func (tn *FileTreeNav) onFileUpdated(node *filetree.FileNode, oldPath string) {
	if node.IsDir() {
		return
	}

	// Keep the pin in sync when the pinned entry file is renamed.
	if entryFile := tn.srv.EntryFile(); entryFile != "" && filepath.Clean(entryFile) == filepath.Clean(oldPath) {
		if relPath, err := filepath.Rel(tn.tree.Root(), node.Path); err == nil {
			if err := tn.srv.SetEntryFile(relPath); err != nil {
				log.Printf("update entry file to %s failed: %v", relPath, err)
			}
		}
	}

	views := tn.vm.OpenedViews()
	for idx, vw := range views {
		location := vw.Location()
		switch vw.ID() {
		case editors.GenericTextEditorViewID, editors.TypstEditorViewID, viewer.ImgViewerViewID:
			filePath := location.Query().Get("path")
			if filePath == oldPath {
				tn.vm.CloseTab(idx)
			}
		}
	}

	tn.vm.RequestSwitch(onFileSelected(node))
}

func (tn *FileTreeNav) onFileSelected(node *filetree.FileNode) {
	if node == nil {
		return
	}

	exists, isDir := utils.CheckFileExists(node.Path)
	if !exists || isDir {
		return
	}

	intent := onFileSelected(node)
	// An empty also refresh the UI so do not drop it.
	if err := tn.vm.RequestSwitch(intent); err != nil {
		log.Printf("switching to view %s error: %v", intent.Target, err)
		tn.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: err.Error(), Level: 1})
	}
}

func (tn *FileTreeNav) onFileDeleted(node *filetree.FileNode) {
	rootDir := tn.tree.Root()

	go func() {
		destPath := filepath.Clean(node.Path)
		relPath, err := filepath.Rel(rootDir, destPath)
		if err == nil {
			destPath = relPath
		}

		caller := dialog.NewDialogChooser[bool](tn.vm)
		// It's a blocking call, should call it on a separated goroutine.
		result, err := caller.Call(dialog.DeleteFileDialogViewID, map[string]any{"destination": destPath})
		if err != nil {
			log.Println("delete file error: ", err)
		}

		if result.Params {
			// The pinned entry file is gone, so unpin it.
			if entryFile := tn.srv.EntryFile(); entryFile != "" && filepath.Clean(entryFile) == filepath.Clean(node.Path) {
				if err := tn.srv.SetEntryFile(""); err != nil {
					log.Printf("unpin deleted entry file failed: %v", err)
				}
			}

			tn.tree.Remove(node)
		}
	}()
}

func (tn *FileTreeNav) nodeMarker(nodePath string) *filetree.NodeMarker {
	// First check if it's managed bibliography file.
	managedBibs := tn.srv.Bibliography().LoadBibliographies()
	if len(managedBibs) > 0 {
		relPath, err := filepath.Rel(tn.tree.Root(), nodePath)
		if err != nil {
			log.Println("get relative path error: ", err)
			return nil
		}

		idx := slices.IndexFunc(managedBibs, func(bib service.ManagedBibliography) bool {
			return bib.File == relPath
		})
		if idx >= 0 {
			return &filetree.NodeMarker{
				Kind:  "bib",
				Color: func(baseColor color.NRGBA) color.NRGBA { return utils.DisableColor(baseColor) },
				Meta: map[string]any{
					"meta": managedBibs[idx],
				},
			}
		}
	}

	// Then mark the entry file pinned for preview and export.
	if entryFile := tn.srv.EntryFile(); entryFile != "" && filepath.Clean(entryFile) == filepath.Clean(nodePath) {
		return &filetree.NodeMarker{
			Kind:      "entry",
			Emphasize: true,
		}
	}

	// Then check if its git managed and has changes made.

	// return &filetree.NodeMarker{
	// 	Kind:  "git",
	// 	Color: func(th *theme.Theme) color.NRGBA { return misc.WithAlpha(th.ContrastBg, 0x60) },
	// }

	// It's just regular node, do not set a marker.
	return nil
}

func (tn *FileTreeNav) extraMenuOptions(node *filetree.FileNode) [][]menu.MenuOption {
	isPackage := isPackageProject(tn.tree.Root())
	isTpixLoggedIn := tn.srv.Authenticated()
	publishPackageOpt := menu.MenuOption{
		OnClicked: func(gtx layout.Context) error {
			if !isPackage || !isTpixLoggedIn {
				return nil
			}

			// open the publish dialog
			tn.vm.RequestSwitch(view.Intent{
				Target:      dialog.PublishPkgDialogViewID,
				ShowAsModal: true,
				Params:      map[string]any{"projectDir": tn.tree.Root()},
			})

			return nil
		},

		Layout: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			name := i18n.Translate("Publish Package")
			label := material.Label(th.Theme, th.TextSize, name)
			if !isPackage || !isTpixLoggedIn {
				label.Color = utils.DisableColor(th.Fg)
			}
			return label.Layout(gtx)
		},
	}

	syncDependenciesOpt := menu.MenuOption{
		OnClicked: func(gtx layout.Context) error {
			if !isTpixLoggedIn {
				return nil
			}

			go func() {
				err := tn.srv.PkgService().PullDependencies(tn.tree.Root())
				if err != nil {
					tn.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: i18n.Translate("pull dependencies error: %s", err.Error()), Level: 2})
					return
				}
				tn.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: i18n.Translate("pull dependencies succeeded!")})

			}()
			return nil
		},

		Layout: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			name := i18n.Translate("Sync Dependencies")
			label := material.Label(th.Theme, th.TextSize, name)
			if !isTpixLoggedIn {
				label.Color = utils.DisableColor(th.Fg)
			}
			return label.Layout(gtx)
		},
	}

	syncBibOpt := menu.MenuOption{
		OnClicked: func(gtx layout.Context) error {
			if !isTpixLoggedIn {
				return nil
			}

			relPath, _ := filepath.Rel(tn.tree.Root(), node.Path)
			// open the publish dialog
			tn.vm.RequestSwitch(view.Intent{
				Target:      dialog.SyncBibDialogViewID,
				ShowAsModal: true,
				Params:      map[string]any{"parentDir": relPath},
			})

			return nil
		},

		Layout: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			name := i18n.Translate("Sync Bibliographies")
			label := material.Label(th.Theme, th.TextSize, name)
			if !isTpixLoggedIn {
				label.Color = utils.DisableColor(th.Fg)
			}
			return label.Layout(gtx)
		},
	}

	bibInfoOpt := menu.MenuOption{
		OnClicked: func(gtx layout.Context) error {
			if !isTpixLoggedIn {
				return nil
			}

			state := tn.tree.GetState(node.Path)
			if state.Marker == nil || state.Marker.Kind != "bib" {
				return nil
			}

			meta := state.Marker.Meta["meta"]

			// open the info dialog
			tn.vm.RequestSwitch(view.Intent{
				Target:      dialog.ViewBibInfoDialogViewID,
				ShowAsModal: true,
				Params:      map[string]any{"meta": meta},
			})

			return nil
		},

		Layout: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			name := i18n.Translate("View Bibliography Info")
			label := material.Label(th.Theme, th.TextSize, name)
			if !isTpixLoggedIn {
				label.Color = utils.DisableColor(th.Fg)
			}
			return label.Layout(gtx)
		},
	}

	options := [][]menu.MenuOption{}
	if tn.tree.Root() == node.Path {
		options = append(options, []menu.MenuOption{publishPackageOpt, syncDependenciesOpt})
	}

	if node.IsDir() {
		options = append(options, []menu.MenuOption{syncBibOpt})
	} else {
		state := tn.tree.GetState(node.Path)
		if state.Marker != nil && state.Marker.Kind == "bib" {
			options = append(options, []menu.MenuOption{bibInfoOpt})
		}

		if node.FileType() == ".typ" {
			options = append(options, []menu.MenuOption{tn.entryFileOption(node)})
		}
	}

	return options
}

// entryFileOption builds the menu option that pins or unpins node as the entry
// file for preview and export.
func (tn *FileTreeNav) entryFileOption(node *filetree.FileNode) menu.MenuOption {
	isEntryFile := tn.srv.EntryFile() == filepath.Clean(node.Path)

	return menu.MenuOption{
		OnClicked: func(gtx layout.Context) error {
			var relPath string
			if !isEntryFile {
				rel, err := filepath.Rel(tn.tree.Root(), node.Path)
				if err != nil {
					tn.notify(i18n.Translate("Set entry file failed: %s", err.Error()), 2)
					return err
				}
				relPath = rel
			}

			err := tn.srv.SetEntryFile(relPath)
			if err != nil {
				tn.notify(i18n.Translate("Set entry file failed: %s", err.Error()), 2)
				return err
			}

			if relPath == "" {
				tn.notify(i18n.Translate("Entry file unpinned, preview and export follow the focused document."), 0)
			} else {
				tn.notify(i18n.Translate("Entry file pinned to %s", relPath), 0)
			}

			return nil
		},

		Layout: func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
			name := i18n.Translate("Pin as Entry File")
			if isEntryFile {
				name = i18n.Translate("Unpin Entry File")
			}

			return material.Label(th.Theme, th.TextSize, name).Layout(gtx)
		},
	}
}

func (tn *FileTreeNav) notify(content string, level int) {
	tn.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{
		Content: content,
		Level:   level,
	})
}

func isPackageProject(projectDir string) bool {
	manifestPath := filepath.Join(projectDir, "typst.toml")
	if _, err := os.Stat(manifestPath); err != nil {
		return false
	}

	return true

}

func onDropConfirmFunc(vm view.ViewManager, rootDir string) filetree.OnDropConfirmFunc {
	return func(srcPath string, dest *filetree.FileNode, onConfirm func()) {
		go func() {
			caller := dialog.NewDialogChooser[bool](vm)
			srcPath = filepath.Clean(srcPath)
			relPath, err := filepath.Rel(rootDir, srcPath)
			if err != nil {
				log.Printf("Error calculating relative path: %v\n", err)
			} else {
				srcPath = relPath
			}

			result, err := caller.Call(dialog.DndDropFileDialogViewID, map[string]any{"source": srcPath, "destination": dest.Name()})
			if err != nil {
				log.Println("DnD dialog error: ", err)
				return
			}

			if result.Params {
				onConfirm()
			}
		}()
	}
}

func onFileSelected(node *filetree.FileNode) view.Intent {
	if slices.Contains([]string{".png", ".jpg", ".jpeg", ".gif", ".PNG", ".JPG", ".JPEG", ".GIF"}, node.FileType()) {
		return view.Intent{
			Target:      viewer.ImgViewerViewID,
			ShowAsModal: false,
			RequireNew:  true,
			Params: map[string]interface{}{
				"path": node.Path,
			},
		}
	}

	if node.FileType() == ".typ" {
		return view.Intent{
			Target:      editors.TypstEditorViewID,
			ShowAsModal: false,
			RequireNew:  true,
			Params: map[string]interface{}{
				"path": node.Path,
			},
		}
	}

	// detect its MIME type to see if it's a text file.
	if utils.IsTextFile(node.Path) {
		// open as plain text
		return view.Intent{
			Target:      editors.GenericTextEditorViewID,
			ShowAsModal: false,
			RequireNew:  true,
			Params: map[string]interface{}{
				"path": node.Path,
			},
		}
	}

	return view.Intent{
		Target:      dialog.OpenWithExternalAppDialogViewID,
		ShowAsModal: true,
		Params: map[string]interface{}{
			"path": node.Path,
		},
	}

}
