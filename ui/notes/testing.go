package notes

import "acribo/service"

// This file exposes internals to the tests. The names end with ForTest, and must not be used by
// other code.

// NotesForTest returns the displayed comments.
func (p *Panel) NotesForTest() []service.NoteUse { return p.notes }

func (p *Panel) OpenForTest(i int)    { p.rows[i].click.Click() }
func (p *Panel) EditForTest(i int)    { Edit(p.srv, p.notes[i]) }
func (p *Panel) ResolveForTest(i int) { p.resolve(p.notes[i]) }
