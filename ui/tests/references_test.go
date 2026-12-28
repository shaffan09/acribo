package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"acribo/keymap"
	"acribo/typst/richdoc"
	"acribo/ui/editors"
	"acribo/ui/navpanel"
	"acribo/ui/references"
	"acribo/widgets"
)

const refsBib = `@book{newton,
  author = {Newton, Isaac},
  title = {Opticks},
  publisher = {Smith and Walford},
  year = {1704},
}

@article{young,
  author = {Young, Thomas},
  title = {Experiments and Calculations Relative to Physical Optics},
  journal = {Philosophical Transactions},
  year = 1804,
  volume = 94,
}

@article{curie,
  author = {Curie, Marie and Curie, Pierre},
  title = {Rayons},
}
`

const refsDocument = "= Light\n\nSee @newton[p. 7] and more.\n\n#bibliography(\"refs.bib\")\n"

// openReferences opens a project with a document and a bibliography.
func openReferences(t *testing.T) (*appUI, string) {
	t.Helper()
	a := newAppUI(t)
	dir := a.openProject(map[string]string{"main.typ": refsDocument, "refs.bib": refsBib})
	a.openFile("main")
	a.wait("the references", func() bool { return len(a.srv.References().Get().Files) == 1 && !a.srv.References().Get().IsEmpty() })
	return a, dir
}

func (a *appUI) bib() editors.BibForTest {
	a.t.Helper()
	be, ok := a.Home().CurrentView().(*editors.BibEditor)
	if !ok {
		a.t.Fatalf("got the view %v", a.currentID())
	}
	return editors.BibForTest{BibEditor: be}
}

func (a *appUI) panelKeys() []string {
	var keys []string
	for _, item := range a.References().ListForTest().ItemsForTest() {
		keys = append(keys, item.Key)
	}
	return keys
}

func (a *appUI) fileIs(path, want string) {
	a.t.Helper()
	a.wait(filepath.Base(path)+" to be saved", func() bool {
		data, _ := os.ReadFile(path)
		return strings.Contains(string(data), want)
	})
}

// typeIn replaces the text of the focused field.
func (a *appUI) typeIn(text string) {
	a.press("A", key.ModShortcut)
	a.typeText(text)
	a.frame()
}

func TestReferencesPanel(t *testing.T) {
	a, _ := openReferences(t)
	a.shortcut(keymap.ToggleReferences)
	a.frame()
	if got, want := a.panelKeys(), []string{"newton", "young", "curie"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	items := a.References().ListForTest().ItemsForTest()
	if items[0].Title != "Newton 1704" || items[0].Uses != 1 || items[1].Problem != "" || items[2].Problem == "" {
		t.Errorf("got %+v", items)
	}
	a.shot("references-panel")

	a.typeText("optic young")
	if got := a.panelKeys(); !slices.Equal(got, []string{"young"}) {
		t.Errorf("found %q", got)
	}
	a.press(key.NameEscape, 0)
	a.References().PressForTest("problems")
	a.frame()
	if got := a.panelKeys(); !slices.Equal(got, []string{"curie"}) {
		t.Errorf("got the problems %q", got)
	}
	a.References().PressForTest("cited")
	a.frame()
	if got := a.panelKeys(); !slices.Equal(got, []string{"newton"}) {
		t.Errorf("got the cited references %q", got)
	}
	a.References().PressForTest("all")
	a.frame()

	// The selected reference is cited at the caret of the document.
	a.source().SetSelection(9, 9)
	a.press(key.NameDownArrow, 0)
	a.press(key.NameDownArrow, 0)
	a.press(key.NameReturn, 0)
	a.checkText("= Light\n\n#cite(<young>)See @newton[p. 7] and more.\n\n#bibliography(\"refs.bib\")\n")
	a.wait("the citation", func() bool { return len(a.srv.References().Get().Uses["young"]) == 1 })

	for _, style := range []struct{ title, name string }{{"APA", "apa"}, {"MLA", "mla"}, {"Chicago (Author-Date)", "chicago-author-date"}} {
		a.References().SetStyleForTest(style.title)
		a.wait("the style", func() bool { return a.srv.References().Get().Style == style.name })
		if !strings.Contains(a.source().Text(), `#bibliography("refs.bib", style: "`+style.name+`")`) {
			t.Errorf("got %q", a.source().Text())
		}
	}
}

// TestUnknownCitation adds the reference which is missing.
func TestUnknownCitation(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(map[string]string{"main.typ": "See @hooke.\n\n#bibliography(\"refs.bib\")\n", "refs.bib": refsBib})
	a.openFile("main")
	a.shortcut(keymap.ToggleReferences)
	a.References().PressForTest("problems")
	a.wait("the problems", func() bool { return slices.Equal(a.panelKeys(), []string{"curie", "@hooke"}) })
	a.References().ListForTest().ClickForTest("missing:hooke")
	a.frame()
	a.shot("references-problems")
	a.References().PressForTest("add missing")
	a.waitForModal(true)
	d := a.Modal().(*references.AddDialog)
	d.FormForTest().FocusForTest("title")
	a.frame()
	a.typeText("Micrographia")
	d.FormForTest().FocusForTest("author")
	a.frame()
	a.typeText("Hooke, Robert")
	a.shot("references-add")
	d.ConfirmForTest()
	a.waitForModal(false)
	a.fileIs(filepath.Join(dir, "refs.bib"), "@article{hooke,\n  title = {Micrographia},\n  author = {Hooke, Robert},\n}\n")
	a.wait("the reference", func() bool { return a.srv.References().Get().IsUsed("hooke") })
}

func TestBibEditor(t *testing.T) {
	a, dir := openReferences(t)
	path := filepath.Join(dir, "refs.bib")
	a.openFile("refs")
	b := a.bib()
	if !b.IsVisual() || b.Selected() != "newton" {
		t.Fatalf("got visual %v, selected %q", b.IsVisual(), b.Selected())
	}
	a.shot("bib-editor")

	// Typing in the form changes only the field.
	b.Form().FocusForTest("title")
	a.frame()
	a.typeIn("Opticks: ")
	a.typeText("or, a Treatise")
	want := strings.Replace(refsBib, "{Opticks}", "{Opticks: or, a Treatise}", 1)
	if got := b.Source().Text(); got != want {
		t.Fatalf("got %s", got)
	}
	a.fileIs(path, "or, a Treatise")

	// Values which would make the file unreadable are not saved.
	b.Form().FocusForTest("year")
	a.frame()
	a.typeIn("in press")
	if text, message := b.Form().TextForTest("year"); text != "in press" || message == "" || b.Source().Text() != want {
		t.Errorf("got %q with the message %q", text, message)
	}
	a.typeIn("1706")
	if got := b.Source().Text(); !strings.Contains(got, "year = {1706}") {
		t.Errorf("got %s", got)
	}

	// The form and the source code have the same history.
	for range 20 {
		a.press("Z", key.ModShortcut)
	}
	if got := b.Source().Text(); got != refsBib {
		t.Errorf("got %s", got)
	}
	if text, _ := b.Form().TextForTest("title"); text != "Opticks" {
		t.Errorf("the title is %q", text)
	}

	// The same entry is shown after a switch.
	b.List().ClickForTest("1")
	a.frame()
	a.shortcut(keymap.ToggleVisual)
	a.frame()
	a.frame()
	if caret, _ := b.Source().Selection(); caret != strings.Index(refsBib, "@article{young") || b.IsVisual() {
		t.Errorf("the caret is at %d", caret)
	}
	at := strings.Index(refsBib, "Rayons")
	b.Source().ApplyEdit(at, at+len("Rayons"), "Rayons X", at)
	a.frame()
	a.shortcut(keymap.ToggleVisual)
	a.frame()
	if text, _ := b.Form().TextForTest("title"); text != "Rayons X" || b.Selected() != "curie" {
		t.Errorf("got the entry %q with the title %q", b.Selected(), text)
	}
	b.SetType("book")
	a.frame()
	if got := b.Source().Text(); !strings.Contains(got, "@book{curie,") {
		t.Errorf("got %s", got)
	}
	b.Remove()
	a.frame()
	if got, want := b.Keys(), []string{"newton", "young"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestRenameReference changes the citations in an open document and in a closed one.
func TestRenameReference(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(map[string]string{"main.typ": refsDocument, "refs.bib": refsBib, "chapter.typ": "And @newton again.\n"})
	a.openFile("main")
	a.wait("the references", func() bool { return len(a.srv.References().Get().Uses["newton"]) == 2 })
	a.openFile("refs")
	a.bib().Form().SetKeyForTest("young")
	a.frame()
	if _, message := a.bib().Form().TextForTest("key"); message == "" || a.bib().Selected() != "newton" {
		t.Errorf("a used key was accepted: %q", message)
	}
	a.bib().Form().SetKeyForTest("newton1704")
	a.frame()
	a.frame()
	if got := a.bib().Selected(); got != "newton1704" {
		t.Errorf("got the key %q", got)
	}
	a.fileIs(filepath.Join(dir, "chapter.typ"), "And @newton1704 again.")
	a.fileIs(filepath.Join(dir, "main.typ"), "See @newton1704[p. 7] and more.")
	a.fileIs(filepath.Join(dir, "refs.bib"), "@book{newton1704,")
}

func TestBibliographyChangedOutside(t *testing.T) {
	a, dir := openReferences(t)
	a.openFile("refs")
	a.bib().List().ClickForTest("1")
	a.frame()
	entry := "@misc{first,\n  title = {First},\n}\n\n"
	if err := os.WriteFile(filepath.Join(dir, "refs.bib"), []byte(entry+strings.Replace(refsBib, "Transactions", "Papers", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	a.wait("the change", func() bool { return len(a.bib().Keys()) == 4 })
	a.frame()
	// The same entry is still displayed.
	if text, _ := a.bib().Form().TextForTest("journal"); text != "Philosophical Papers" || a.bib().Selected() != "young" {
		t.Errorf("got %q with the journal %q", a.bib().Selected(), text)
	}
}

func TestBrokenBibliography(t *testing.T) {
	a := newAppUI(t)
	a.openProject(map[string]string{"main.typ": refsDocument, "refs.bib": "@book{one,\n  title = {One}\n  year = 2000,\n}\n\n" + refsBib})
	a.openFile("refs")
	a.frame()
	if got := a.bib().Keys(); !slices.Equal(got, []string{"newton", "young", "curie"}) {
		t.Errorf("got %q", got)
	}
	a.shot("bib-broken")
}

func (a *appUI) citeDialog() *references.CiteDialog {
	a.t.Helper()
	a.waitForModal(true)
	d, ok := a.Modal().(*references.CiteDialog)
	if !ok {
		a.t.Fatalf("got the dialog %v", a.Modal().ID())
	}
	a.frame()
	return d
}

func TestCiteInSource(t *testing.T) {
	a, _ := openReferences(t)
	at := strings.Index(refsDocument, " and more")
	a.source().SetSelection(at, at)
	a.shortcut(keymap.InsertCitation)
	d := a.citeDialog()
	d.ListForTest().ClickForTest("young")
	d.ListForTest().ClickForTest("curie")
	a.frame()
	d.SetForTest(1, "ch. 2", "")
	a.frame()
	a.shot("cite-dialog")
	a.press(key.NameReturn, key.ModShortcut)
	a.waitForModal(false)
	a.checkText(strings.Replace(refsDocument, " and more", "@young @curie[ch. 2] and more", 1))

	// The citation at the caret is changed.
	at = strings.Index(a.source().Text(), "@newton") + 3
	a.source().SetSelection(at, at)
	a.shortcut(keymap.InsertCitation)
	d = a.citeDialog()
	if got := d.SelectedForTest(); !slices.Equal(got, []string{"newton[p. 7]"}) {
		t.Fatalf("got %q", got)
	}
	d.SetForTest(0, "p. 8", "prose")
	d.ConfirmForTest()
	a.waitForModal(false)
	if got := a.source().Text(); !strings.Contains(got, "See #cite(<newton>, form: \"prose\", supplement: [p. 8])@young") {
		t.Errorf("got %q", got)
	}
}

func TestCiteInVisual(t *testing.T) {
	a, _ := openReferences(t)
	a.shortcut(keymap.ToggleVisual)
	at := strings.Index(refsDocument, "more")
	a.source().SetSelection(at, at)
	a.frame()
	a.shortcut(keymap.InsertCitation)
	d := a.citeDialog()
	a.typeText("rayons")
	a.press(key.NameReturn, 0)
	a.waitForModal(false)
	a.checkText(strings.Replace(refsDocument, "more", "#cite(<curie>)more", 1))
	if got, want := a.visual().CitationsForTest(), []string{"Newton 1704, p. 7", "Curie & Curie"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	a.shot("cite-visual")

	// A double click changes the citation.
	p, _ := a.visual().PointForTest(richdoc.Pos{Block: 1, Index: 4})
	p.X += 10
	a.now = a.now.Add(time.Second)
	for range 2 {
		a.pointer(pointer.Press, pointer.ButtonPrimary, p)
		a.pointer(pointer.Release, 0, p)
	}
	d = a.citeDialog()
	if got := d.SelectedForTest(); !slices.Equal(got, []string{"newton[p. 7]"}) {
		t.Fatalf("got %q", got)
	}
	d.ListForTest().ClickForTest("young")
	a.frame()
	d.SetForTest(0, "", "year")
	d.ConfirmForTest()
	a.waitForModal(false)
	if got := a.source().Text(); !strings.Contains(got, "See #cite(<young>, form: \"year\") and") {
		t.Errorf("got %q", got)
	}
	a.press("Z", key.ModShortcut)
	if got := a.source().Text(); !strings.Contains(got, "See @newton[p. 7] and") {
		t.Errorf("got %q", got)
	}
}

// TestAddReferenceButton clicks with the mouse, as drawing the button must not drop the click.
func TestAddReferenceButton(t *testing.T) {
	a, _ := openReferences(t)
	a.shortcut(keymap.ToggleReferences)
	// The button is at the right side of the header.
	right := float32(navpanel.RailWidth) + a.srv.Settings().Layout().ExplorerWidth
	a.click(right-19, float32(widgets.HeaderHeight)/2)
	a.waitForModal(true)
	if _, ok := a.Modal().(*references.AddDialog); !ok {
		t.Errorf("got the dialog %q", a.Modal().Title())
	}
}

// TestFirstCitation has neither a list of references nor a bibliography.
func TestFirstCitation(t *testing.T) {
	a := newAppUI(t)
	dir := a.openProject(map[string]string{"main.typ": "See .\n"})
	a.openFile("main")
	a.source().SetSelection(4, 4)
	a.Home().Run(keymap.AddReference)
	a.waitForModal(true)
	d := a.Modal().(*references.AddDialog)
	d.SetInputForTest("@book{hooke, title = {Micrographia}, author = {Hooke, Robert}, year = 1665, publisher = {Martyn}}")
	a.frame()
	a.frame()
	if text, _ := d.FormForTest().TextForTest("title"); text != "Micrographia" {
		t.Fatalf("the title is %q", text)
	}
	d.ConfirmForTest()
	a.waitForModal(false)
	a.fileIs(filepath.Join(dir, "references.bib"), "@book{hooke,")
	a.wait("the reference", func() bool { return a.srv.References().Get().IsUsed("hooke") })
	a.shortcut(keymap.InsertCitation)
	a.citeDialog().ListForTest().ClickForTest("hooke")
	a.frame()
	a.press(key.NameReturn, key.ModShortcut)
	a.waitForModal(false)
	a.checkText("See @hooke.\n\n#bibliography(\"references.bib\")\n")
}

func TestImportReferences(t *testing.T) {
	a, dir := openReferences(t)
	other := filepath.Join(t.TempDir(), "zotero.bib")
	source := "@string{pt = \"Philosophical Transactions\"}\n" + strings.Replace(refsBib, "@article{young", "@article{other", 1) +
		"\n@article{newton, author = {Faraday, Michael}, title = {Electricity}, journal = pt, year = 1832}\n"
	if err := os.WriteFile(other, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Home().Run(keymap.AddReference)
	a.waitForModal(true)
	d := a.Modal().(*references.AddDialog)
	if err := d.ImportForTest(other); err != nil {
		t.Fatal(err)
	}
	a.frame()
	a.shot("references-import")
	d.ConfirmForTest()
	a.waitForModal(false)
	// Only the new one is added, with a key which is not used.
	a.fileIs(filepath.Join(dir, "refs.bib"), "@article{newtona,\n  author = {Faraday, Michael},\n  title = {Electricity},\n  journal = {Philosophical Transactions},\n  year = {1832},\n}\n")
	data, _ := os.ReadFile(filepath.Join(dir, "refs.bib"))
	if strings.Contains(string(data), "@article{other") || !strings.HasPrefix(string(data), refsBib) {
		t.Errorf("got %s", data)
	}
}

func TestStyleFile(t *testing.T) {
	a, dir := openReferences(t)
	style := filepath.Join(t.TempDir(), "own.csl")
	if err := os.WriteFile(style, []byte("<style/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.References().UseStyleFileForTest(style); err != nil {
		t.Fatal(err)
	}
	a.frame()
	if got := a.source().Text(); !strings.Contains(got, `style: "own.csl"`) {
		t.Errorf("got %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "own.csl")); err != nil {
		t.Error(err)
	}
}

// waitPreview waits until the reference in the form is rendered.
func (a *appUI) waitPreview() { a.wait("the preview", func() bool { return a.bib().HasPreview() }) }

func TestReferencePreview(t *testing.T) {
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("typst is not installed")
	}
	a, _ := openReferences(t)
	a.openFile("refs")
	a.waitPreview()
	a.shot("bib-preview")
}

func TestReferencesAppearance(t *testing.T) {
	if os.Getenv("ACRIBO_SCREENSHOTS") == "" {
		t.Skip("only for screenshots")
	}
	a, _ := openReferences(t)
	a.setTheme("Default Dark")
	a.shortcut(keymap.ToggleVisual)
	a.shortcut(keymap.ToggleReferences)
	a.source().SetSelection(len(refsDocument)-3, len(refsDocument)-3)
	a.frame()
	a.shot("references-dark")
	a.openFile("refs")
	a.waitPreview()
	a.shot("bib-editor-dark")
	a.size.X = 760
	a.frame()
	a.shot("bib-editor-narrow")
	a.bib().List().ClickForTest("1")
	a.frame()
	a.waitPreview()
	a.shot("bib-editor-narrow-form")
}

// TestSyncedBibliography shows a file which is replaced by a server.
func TestSyncedBibliography(t *testing.T) {
	a := newAppUI(t)
	// Files without an ID are not requested from the server.
	a.openProject(map[string]string{
		"main.typ": refsDocument, "refs.bib": refsBib, "other.bib": "@misc{other, title = {Other}}\n",
		".acribo/bibliography.json": `[{"file": "refs.bib", "export_id": ""}, {"file": "other.bib", "export_id": ""}]`,
	})
	a.openFile("main")
	a.wait("the references", func() bool { return !a.srv.References().Get().IsEmpty() })
	if !a.srv.References().Get().Files[0].ReadOnly {
		t.Error("the file is not read-only")
	}
	for file, title := range map[string]string{"refs": "Opticks", "other": "Other"} {
		a.openFile(file)
		b := a.bib()
		source := b.Source().Text()
		b.Form().FocusForTest("title")
		a.frame()
		a.typeIn("Changed")
		b.Remove()
		a.frame()
		if text, _ := b.Form().TextForTest("title"); text != title || b.Source().Text() != source {
			t.Errorf("%s was changed: %q", file, text)
		}
		if file == "refs" {
			a.shot("bib-synced")
		}
	}
}
