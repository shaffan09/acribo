package changes

import "acribo/utils"

// This file exposes internals to the tests. The names end with ForTest, and must not be used by
// other code.

// FilesForTest returns the displayed files.
func (p *Panel) FilesForTest() []utils.GitFileChange { return p.files }

// SelectForTest selects or deselects a file.
func (p *Panel) SelectForTest(file string, selected bool) { p.off[file] = !selected }

// CommitForTest commits the selected files.
func (p *Panel) CommitForTest(message string) {
	p.message.SetText(message)
	p.commit()
}

func (p *Panel) CreateForTest() { p.createBtn.Click() }

func (p *Panel) MessageForTest() string { return p.message.Text() }

// StateForTest returns the last error, and whether Git is running.
func (p *Panel) StateForTest() (running bool, err error) { return p.running, p.err }

// ChangesForTest returns the numbers of changed lines, and false while they are not known.
func (v *View) ChangesForTest() (added, removed int, ok bool) {
	if v.diff == nil {
		return 0, 0, false
	}
	return v.diff.Added, v.diff.Removed, true
}

// ShowForTest shows the differences of a file.
func (p *Panel) ShowForTest(change utils.GitFileChange) { p.host.Show(change) }
