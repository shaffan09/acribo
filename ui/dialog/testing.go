package dialog

import (
	"github.com/oligo/gioview/view"

	"acribo/toolchain"
)

// SetupForTest gives access to the dialog to install components. It must not be used by other
// code than tests.
type SetupForTest struct{ dialog *SetupDialog }

func NewSetupForTest(vw view.View) SetupForTest { return SetupForTest{vw.(*SetupDialog)} }

func (s SetupForTest) row(id toolchain.ID) *setupRow {
	for _, row := range s.dialog.rows {
		if row.component.ID == id {
			return row
		}
	}
	return nil
}

func (s SetupForTest) Select(id toolchain.ID, selected bool) { s.row(id).selected.Value = selected }
func (s SetupForTest) Selected(id toolchain.ID) bool         { return s.row(id).selected.Value }
func (s SetupForTest) Found(id toolchain.ID) bool            { return s.row(id).found }
func (s SetupForTest) Running(id toolchain.ID) bool          { return s.row(id).running }
func (s SetupForTest) Cancel(id toolchain.ID)                { s.row(id).cancelBtn.Click() }
func (s SetupForTest) Install()                              { s.dialog.installBtn.Click() }
func (s SetupForTest) Close()                                { s.dialog.closeBtn.Click() }

// CreateProjectForTest gives access to the dialog to create a project. It must not be used by
// other code than tests.
type CreateProjectForTest struct{ dialog *CreateProjectDialog }

func NewCreateProjectForTest(vw view.View) CreateProjectForTest {
	return CreateProjectForTest{vw.(*CreateProjectDialog)}
}

// Templates returns the names of the templates which are shown, and false while they are loaded.
func (c CreateProjectForTest) Templates() (names []string, online, ok bool) {
	g := c.dialog.gallery
	for _, p := range g.shown {
		names = append(names, p.ImportPath())
	}
	return names, g.online, g.started && !g.loading
}

// HasPicture reports whether the picture of a template is loaded.
func (c CreateProjectForTest) HasPicture(name string) bool {
	p := c.dialog.gallery.pictures[name]
	return p != nil && p.image != nil
}

func (c CreateProjectForTest) Search(category, query string) {
	c.dialog.gallery.category = category
	c.dialog.gallery.search.SetText(query)
	c.dialog.gallery.filter()
}

func (c CreateProjectForTest) Select(name string) bool { return c.dialog.gallery.selectTemplate(name) }

// Create confirms the dialog with a name and a location.
func (c CreateProjectForTest) Create(name, dir string) {
	c.dialog.nameInput.SetText(name)
	c.dialog.projectDir = dir
	c.dialog.confirmBtn.Click()
}

// State returns what is displayed next to the buttons.
func (c CreateProjectForTest) State() (progress string, err error, closed bool) {
	return c.dialog.progress, c.dialog.err, c.dialog.Finished()
}

// ConvertForTest gives access to the dialogs which use Pandoc: the export and the import. It must
// not be used by other code than tests.
type ConvertForTest struct {
	modal  *DialogModal
	pandoc *pandocSetup
	export *ExportDialog
	imp    *ImportDialog
}

func NewConvertForTest(vw view.View) ConvertForTest {
	if d, ok := vw.(*ExportDialog); ok {
		return ConvertForTest{modal: d.DialogModal, pandoc: &d.pandoc, export: d}
	}
	d := vw.(*ImportDialog)
	return ConvertForTest{modal: d.DialogModal, pandoc: &d.pandoc, imp: d}
}

func (c ConvertForTest) SetFormat(format string) { c.export.formatEnum.Value = format }

func (c ConvertForTest) SetSource(path string) { c.imp.setSource(path) }

func (c ConvertForTest) Folder() string { return c.imp.folder }

func (c ConvertForTest) InstallPandoc() { c.pandoc.installBtn.Click() }

// Pandoc reports whether Pandoc is found, and whether it is being installed.
func (c ConvertForTest) Pandoc() (found, running bool) { return c.pandoc.path != "", c.pandoc.running }

func (c ConvertForTest) Confirm() { c.modal.confirmBtn.Click() }

// State returns what is displayed next to the buttons.
func (c ConvertForTest) State() (progress string, err error, closed bool) {
	return c.modal.progress, c.modal.err, c.modal.Finished()
}
