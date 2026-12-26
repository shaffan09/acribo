package dialog

import (
	"errors"
	"path/filepath"
	"strings"

	"acribo/i18n"
	"acribo/service"
	"acribo/service/bus"
	"acribo/typst"
	"acribo/utils"
	"acribo/widgets"
	"acribo/widgets/icons"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"
	gw "github.com/oligo/gioview/widget"
)

type ProjectKind string

const (
	DocumentKind ProjectKind = "Document"
	PackageKind  ProjectKind = "Package"
	TemplateKind ProjectKind = "Template"
)

type ProjectCreateReq struct {
	Kind       ProjectKind
	ProjectDir string
	Name       string
	// template to use, for package or template kind this should be omitted.
	TemplateName string
}

type CreateProjectDialog struct {
	*DialogModal
	srv             *service.ServiceFacade
	queue           utils.UIQueue
	kindEnum        widget.Enum
	gallery         *gallery
	templateInput   gw.TextField
	typeNameBtn     widget.Clickable
	typeName        bool
	nameInput       gw.TextField
	projectDir      string
	projectDirInput gw.TextField
	openFolderBtn   widget.Clickable

	kindChoices []layout.FlexChild
}

var CreateProjectDialogViewID = view.NewViewID("CreateProjectDialogView")

var (
	tip1 = `Choose document if you want to write articles ,books, slides, etc. For package or template development, please choose the other two.`
)

var projectKinds = []ProjectKind{DocumentKind, PackageKind, TemplateKind}

var (
	folderOpenIcon = icons.NewSvgIcon(icons.FolderOpen)
)

func NewCreateProjectDialog(srv *service.ServiceFacade) view.View {
	d := &CreateProjectDialog{srv: srv}
	d.queue.Invalidate = srv.RefreshWindow
	d.gallery = newGallery(srv.PkgService(), &d.queue)
	d.DialogModal = NewDialogModal(CreateProjectDialogViewID, i18n.Translate("Create New Project"), i18n.Translate("Create"))
	d.DialogModal.Dialog = d
	return d
}

func (d *CreateProjectDialog) OnInit(intent view.Intent) error {
	d.kindEnum.Value = string(DocumentKind)
	if dir := d.srv.CurrentProjectDir(); dir != "" {
		d.projectDir = filepath.Dir(dir) // next to the current project
	}
	if val, ok := intent.Params["template"].(string); ok {
		d.templateInput.SetText(val)
		d.typeName = true
	}
	return nil
}

func (d *CreateProjectDialog) OnFinish() {
	d.DialogModal.OnFinish()
	d.gallery.close()
}

func (d *CreateProjectDialog) Layout(gtx C, th *theme.Theme) D {
	d.queue.Run()
	return d.DialogModal.Layout(gtx, th)
}

// template returns the full name of the selected template, or an empty string.
func (d *CreateProjectDialog) template() string {
	if d.typeName {
		return strings.TrimSpace(d.templateInput.Text())
	}
	if p := d.gallery.selected; p != nil {
		return p.ImportPath()
	}
	return ""
}

func (d *CreateProjectDialog) createDocumentProject(req *ProjectCreateReq) (string, error) {
	if req.Kind != DocumentKind {
		return "", nil
	}

	if req.Name == "" {
		return "", errors.New(i18n.Translate("Please set a name for your project."))
	}

	if req.ProjectDir == "" {
		return "", errors.New(i18n.Translate("Please select the location of the project."))
	}

	if req.TemplateName != "" && !strings.HasPrefix(req.TemplateName, "@") {
		return "", errors.New(i18n.Translate("Please input a valid full template name."))
	}

	if req.TemplateName != "" {
		dir := filepath.Join(req.ProjectDir, req.Name)
		err := d.srv.PkgService().CreateFromTemplate(req.TemplateName, dir, &typst.InitCmdOptions{
			PackagePath:      d.srv.Settings().Typst().PackageDir,
			PackageCachePath: d.srv.Settings().Typst().PackageCacheDir,
		})
		if err != nil {
			return "", err
		}
		return dir, nil

	} else {
		return d.srv.PkgService().CreateSampleDocument(req.ProjectDir, req.Name)
	}

}

func (d *CreateProjectDialog) createPackageProject(req *ProjectCreateReq) (string, error) {
	if req.Kind != PackageKind && req.Kind != TemplateKind {
		return "", errors.New("not a package creation request")
	}

	if req.Name == "" {
		return "", errors.New(i18n.Translate("Please set a name for your package/template."))
	}

	if req.ProjectDir == "" {
		return "", errors.New(i18n.Translate("Please select the location of the project."))
	}

	return d.srv.PkgService().CreatePkg(req.ProjectDir, req.Name, req.Kind == TemplateKind)
}

func (d *CreateProjectDialog) OnConfirm() error {
	req := ProjectCreateReq{
		Kind:       ProjectKind(d.kindEnum.Value),
		Name:       strings.TrimSpace(d.nameInput.Text()),
		ProjectDir: d.projectDir,
	}
	if req.Name != "" && (!filepath.IsLocal(req.Name) || strings.ContainsAny(req.Name, `/\`)) {
		return errors.New(i18n.Translate("The name of the project can't be used for a folder."))
	}
	if req.ProjectDir != "" {
		if exists, isDir := utils.CheckFileExists(req.ProjectDir); !exists || !isDir {
			return errors.New(i18n.Translate("The location of the project does not exist."))
		}
	}
	create := d.createPackageProject
	if req.Kind == DocumentKind {
		req.TemplateName = d.template()
		create = d.createDocumentProject
	}

	d.begin(i18n.Translate("Creating the project…"))
	go func() {
		dir, err := create(&req)
		d.queue.Post(func() { d.created(dir, err) })
	}()
	return nil
}

// created opens the new project, or shows the error in the dialog.
func (d *CreateProjectDialog) created(dir string, err error) {
	if d.end(err) && err == nil {
		d.srv.EventBus().Emit(bus.TopicProjectCreate, dir)
	}
}

func (d *CreateProjectDialog) LayoutBody(gtx C, th *theme.Theme) D {
	if d.openFolderBtn.Clicked(gtx) {
		go func() {
			if dir, err := d.srv.FileChooser().ChooseFolder(); err == nil && dir != "" {
				d.queue.Post(func() { d.projectDir = dir })
			}
		}()
	}
	if d.typeNameBtn.Clicked(gtx) {
		d.typeName = !d.typeName
	}

	if d.kindChoices == nil {
		for _, name := range projectKinds {
			name := name
			d.kindChoices = append(d.kindChoices, layout.Rigid(func(gtx C) D {
				return material.RadioButton(th.Theme, &d.kindEnum, string(name), string(name)).Layout(gtx)
			}))
		}
	}

	return layout.Flex{
		Axis: layout.Vertical,
	}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return formItem{Axis: layout.Vertical}.Layout(gtx, th, i18n.Translate("Project Type"), i18n.Translate(strings.ReplaceAll(tip1, "\t", " ")),
				func(gtx C) D {
					return layout.Flex{
						Axis: layout.Horizontal,
					}.Layout(gtx, d.kindChoices...)
				})
		}),

		layout.Rigid(func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(unit.Dp(24))}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return formItem{Axis: layout.Vertical}.Layout(gtx, th, i18n.Translate("Project Name"),
						i18n.Translate("The name of your project. A new folder will be created inside of the directory selected."),
						func(gtx C) D {
							d.nameInput.Alignment = text.Start
							d.nameInput.SingleLine = true
							return d.nameInput.Layout(gtx, th, "")
						})
				}),
				layout.Flexed(1, func(gtx C) D {
					return formItem{Axis: layout.Vertical}.Layout(gtx, th, i18n.Translate("Project Location"),
						i18n.Translate("Select the location where the project will be created."),
						func(gtx C) D {
							return d.openFolderBtn.Layout(gtx, func(gtx C) D {
								d.projectDirInput.Alignment = text.Start
								d.projectDirInput.SingleLine = true
								d.projectDirInput.State().ReadOnly = true
								d.projectDirInput.Leading = func(gtx layout.Context) layout.Dimensions {
									return folderOpenIcon.Layout(gtx, th.ContrastBg, th.TextSize*1.2)
								}
								if d.projectDir != d.projectDirInput.Text() {
									d.projectDirInput.SetText(d.projectDir)
								}

								return d.projectDirInput.Layout(gtx, th, i18n.Translate("Select a directory"))
							})
						})
				}),
			)
		}),

		layout.Rigid(func(gtx C) D {
			if d.kindEnum.Value != string(DocumentKind) {
				return D{}
			}
			tip, other := "", i18n.Translate("Type the name of a template…")
			body := func(gtx C) D { return d.gallery.Layout(gtx, th) }
			if d.typeName {
				tip, other = i18n.Translate("The full name of a public template or of one of your teams, for example: @preview/aero-check:0.1.1"), i18n.Translate("Choose from the list…")
				body = func(gtx C) D {
					d.templateInput.Alignment = text.Start
					d.templateInput.SingleLine = true
					return d.templateInput.Layout(gtx, th, "")
				}
			}
			return formItem{Axis: layout.Vertical}.Layout(gtx, th, i18n.Translate("Typst Template"), tip, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
					layout.Rigid(body),
					layout.Rigid(func(gtx C) D { return widgets.Choice(gtx, th, &d.typeNameBtn, other, false) }),
				)
			})
		}),
	)

}
