package dialog

import (
	"context"
	"errors"
	"path/filepath"

	"acribo/i18n"
	"acribo/service"
	"acribo/service/bus"
	"acribo/typst/convert"
	"acribo/ui/statusbar"
	"acribo/utils"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"
	gw "github.com/oligo/gioview/widget"
)

var ImportDialogViewID = view.NewViewID("ImportDialogView")

// ImportDialog converts a Word or Markdown file to a new Typst file.
type ImportDialog struct {
	*DialogModal
	srv    *service.ServiceFacade
	queue  utils.UIQueue
	pandoc pandocSetup
	cancel context.CancelFunc
	// open opens the new file.
	open func(path string)

	source, folder           string
	sourceBtn, folderBtn     widget.Clickable
	sourceInput, folderInput gw.TextField
}

func NewImportDialog(srv *service.ServiceFacade, open func(path string)) view.View {
	d := &ImportDialog{srv: srv, open: open}
	d.queue.Invalidate = srv.RefreshWindow
	d.pandoc.srv = srv
	d.DialogModal = NewDialogModal(ImportDialogViewID, i18n.Translate("Import Document"), i18n.Translate("Import"))
	d.DialogModal.Dialog = d
	return d
}

func (d *ImportDialog) OnInit(view.Intent) error {
	d.folder = d.srv.CurrentProjectDir()
	return nil
}

func (d *ImportDialog) OnFinish() {
	d.DialogModal.OnFinish()
	if d.cancel != nil {
		d.cancel()
	}
}

func (d *ImportDialog) Layout(gtx C, th *theme.Theme) D {
	d.queue.Run()
	return d.DialogModal.Layout(gtx, th)
}

func (d *ImportDialog) setSource(path string) {
	if path == "" {
		return
	}
	d.source = path
	if d.folder == "" {
		d.folder = filepath.Dir(path)
	}
}

func (d *ImportDialog) OnConfirm() error {
	if exists, isDir := utils.CheckFileExists(d.source); d.source == "" || !exists || isDir || !convert.CanImport(d.source) {
		return errors.New(i18n.Translate("Please select a Word (.docx) or Markdown (.md) file."))
	}
	if exists, isDir := utils.CheckFileExists(d.folder); d.folder == "" || !exists || !isDir {
		return errors.New(i18n.Translate("Please select the folder for the new file."))
	}
	pandoc, err := d.pandoc.converter()
	if err != nil {
		return err
	}
	bibliographies := map[string]string{}
	if references := d.srv.References().Get(); references != nil {
		for _, file := range references.Files {
			for _, reference := range file.References {
				bibliographies[reference.Key] = file.Path
			}
		}
	}

	var ctx context.Context
	ctx, d.cancel = context.WithTimeout(context.Background(), convertTimeout)
	cancel, source, folder := d.cancel, d.source, d.folder
	d.begin(i18n.Translate("Importing the document…"))
	go func() {
		defer cancel()
		out, err := pandoc.Import(ctx, source, folder, bibliographies)
		d.queue.Post(func() { d.imported(out, err) })
	}()
	return nil
}

func (d *ImportDialog) imported(out convert.Imported, err error) {
	if !d.end(err) || err != nil {
		return
	}
	msg := statusbar.Notification{Content: i18n.Translate("Imported as %s", filepath.Base(out.Path))}
	if out.Images+out.Formulas > 0 {
		msg.Level = 1
		msg.Content = i18n.Translate("Imported as %s, but some parts could not be converted. Images: %d, formulas: %d", filepath.Base(out.Path), out.Images, out.Formulas)
	}
	d.srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, msg)
	d.open(out.Path)
}

func (d *ImportDialog) LayoutBody(gtx C, th *theme.Theme) D {
	if d.sourceBtn.Clicked(gtx) {
		dir := d.srv.CurrentProjectDir()
		if d.source != "" {
			dir = filepath.Dir(d.source)
		}
		go func() {
			if path, err := ChooseOpenPath(d.srv, dir); err == nil {
				d.queue.Post(func() { d.setSource(path) })
			}
		}()
	}
	if d.folderBtn.Clicked(gtx) {
		go func() {
			if dir, err := d.srv.FileChooser().ChooseFolder(); err == nil && dir != "" {
				d.queue.Post(func() { d.folder = dir })
			}
		}()
	}

	path := func(title, description, hint, value string, btn *widget.Clickable, input *gw.TextField) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return formItem{Axis: layout.Vertical}.Layout(gtx, th, title, description, func(gtx C) D {
				return btn.Layout(gtx, func(gtx C) D {
					input.Alignment = text.Start
					input.SingleLine = true
					input.State().ReadOnly = true
					input.Leading = func(gtx C) D {
						return folderOpenIcon.Layout(gtx, th.ContrastBg, th.TextSize*1.2)
					}
					if value != input.Text() {
						input.SetText(value)
					}
					return input.Layout(gtx, th, hint)
				})
			})
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		path(i18n.Translate("Document"), i18n.Translate("A Word (.docx) or Markdown (.md) file. It is not changed."),
			i18n.Translate("Select a file"), d.source, &d.sourceBtn, &d.sourceInput),
		path(i18n.Translate("Folder"), i18n.Translate("A new Typst file is created in this folder, with a folder for the images next to it. Existing files are not overwritten."),
			i18n.Translate("Select a directory"), d.folder, &d.folderBtn, &d.folderInput),
		layout.Rigid(material.Label(th.Theme, th.TextSize*0.9, i18n.Translate("Text, headings, tables, images, formulas, footnotes and links are imported. The fonts and the layout of the pages are not.")).Layout),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Top: 12}.Layout(gtx, func(gtx C) D { return d.pandoc.Layout(gtx, th) })
		}),
	)
}
