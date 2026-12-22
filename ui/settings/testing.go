package settings

import (
	"github.com/oligo/gioview/view"

	"looz.ws/typstify/keymap"
)

// This file exposes internals to the tests in the tests directory, which can access only
// exported names. The names end with ForTest, and must not be used by other code.

type ShortcutsPageForTest struct{ page *ShortcutsView }

func ShortcutsForTest(vw view.View) ShortcutsPageForTest {
	return ShortcutsPageForTest{vw.(*SettingsView).subSettings[ShortcutsTab].(*ShortcutsView)}
}

func (p ShortcutsPageForTest) Record(id keymap.ID, index int) { p.page.record(id, index) }
func (p ShortcutsPageForTest) Conflicts() []keymap.Command    { return p.page.recorder.conflicts }
