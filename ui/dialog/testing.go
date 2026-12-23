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
