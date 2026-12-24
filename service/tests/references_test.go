package tests

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/oligo/gioview/view"

	"acribo/service"
	"acribo/typst"
	"acribo/typst/markup"
)

// fakeViews are the open editors.
type fakeViews struct {
	view.ViewManager
	views []view.View
}

func (f *fakeViews) OpenedViews() []view.View { return f.views }
func (f *fakeViews) Invalidate()              {}
func (f *fakeViews) CurrentView() view.View {
	if len(f.views) == 0 {
		return nil
	}
	return f.views[0]
}

type fakeEditor struct {
	*view.BaseView
	file, text string
	revision   int
	readOnly   bool
}

func (e *fakeEditor) ID() view.ViewID { return view.NewViewID("fake") }
func (e *fakeEditor) Title() string   { return e.file }
func (e *fakeEditor) File() string    { return e.file }
func (e *fakeEditor) Text() string    { return e.text }
func (e *fakeEditor) Revision() int   { return e.revision }
func (e *fakeEditor) CanEdit() bool   { return !e.readOnly }
func (e *fakeEditor) IsReady() bool   { return true }
func (e *fakeEditor) ApplyChange(c markup.Change) bool {
	if e.readOnly {
		return false
	}
	e.text = string(c.Apply([]rune(e.text)))
	e.revision++
	return true
}

type project struct {
	t     *testing.T
	dir   string
	refs  *service.ReferenceService
	views *fakeViews
}

func newProject(t *testing.T, files map[string]string) *project {
	t.Helper()
	if _, err := exec.LookPath("tinymist"); err != nil {
		t.Skip("tinymist is not installed")
	}
	srv, err := service.NewServiceForTest(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := &project{t: t, dir: t.TempDir(), refs: srv.References(), views: &fakeViews{}}
	srv.SetViewManager(p.views)
	for name, text := range files {
		p.write(name, text)
	}
	srv.SetProjectDir(p.dir)
	t.Cleanup(func() { srv.Close(t.Context()) })
	return p
}

func (p *project) path(name string) string { return filepath.Join(p.dir, filepath.FromSlash(name)) }

func (p *project) write(name, text string) {
	p.t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(p.path(name)), 0o755), os.WriteFile(p.path(name), []byte(text), 0o644)); err != nil {
		p.t.Fatal(err)
	}
}

func (p *project) read(name string) string {
	p.t.Helper()
	data, err := os.ReadFile(p.path(name))
	if err != nil {
		p.t.Fatal(err)
	}
	return string(data)
}

func (p *project) open(name string) *fakeEditor {
	e := &fakeEditor{BaseView: &view.BaseView{}, file: p.path(name), text: p.read(name)}
	p.views.views = append([]view.View{e}, p.views.views...)
	return e
}

// wait returns the references when they fulfill the condition.
func (p *project) wait(what string, cond func(r *service.References) bool) *service.References {
	p.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		p.refs.Update(time.Now())
		p.refs.Watch()
		if r := p.refs.Get(); cond(r) {
			return r
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("timeout waiting for %s: %+v", what, p.refs.Get())
		}
	}
}

const twoBooks = "@book{newton,\n  title = {Opticks},\n  author = {Isaac Newton},\n  year = {1704},\n}\n\n@misc{other, title={Other}}\n"

func TestReferences(t *testing.T) {
	p := newProject(t, map[string]string{
		"main.typ":         "= A <sec>\n@newton @sec @missing\n#include \"chapters/one.typ\"\n#bibliography(\"lib/refs.bib\", style: \"apa\")\n",
		"chapters/one.typ": "@newton[p. 1]",
		"lib/refs.bib":     twoBooks,
		"unused.bib":       "@misc{unused, title={U}}",
		".hidden/x.typ":    "@other",
	})
	chapter := p.open("chapters/one.typ")
	r := p.wait("the references", func(r *service.References) bool { return r.Document != "" })
	if r.Document != p.path("main.typ") || r.Style != "apa" || len(r.Files) != 1 || len(r.Uses["newton"]) != 2 || len(r.Uses["other"]) != 0 {
		t.Fatalf("got %+v", r)
	}
	if ref, file := r.Find("newton"); ref == nil || ref.Label() != "Newton 1704" || file.Path != p.path("lib/refs.bib") {
		t.Errorf("got %+v", ref)
	}
	if got := r.Unknown(); !slices.Equal(got, []string{"missing"}) {
		t.Errorf("got %q", got)
	}

	// The unsaved text of an editor is used.
	chapter.ApplyChange(markup.Change{Text: "@other "})
	p.wait("the new citation", func(r *service.References) bool { return len(r.Uses["other"]) == 1 })
	// Another program changes the file.
	p.write("lib/refs.bib", twoBooks+"@misc{third, title={T}}\n")
	p.wait("the new entry", func(r *service.References) bool { return r.IsUsed("third") })

	if err := p.refs.SetStyle("mla"); err != nil {
		t.Fatal(err)
	}
	if got := p.read("main.typ"); !strings.Contains(got, `#bibliography("lib/refs.bib", style: "mla")`) {
		t.Errorf("got %q", got)
	}
	p.wait("the style", func(r *service.References) bool { return r.Style == "mla" })
}

func TestRenameReference(t *testing.T) {
	p := newProject(t, map[string]string{
		"main.typ": "@newton\\@newton @newtonian #cite(<newton>, form: \"year\")\n\n#bibliography(\"refs.bib\")\n",
		"one.typ":  "// @newton\n@newton[p. 1]",
		"refs.bib": twoBooks,
	})
	chapter := p.open("one.typ")
	p.wait("the references", func(r *service.References) bool { return len(r.Uses["newton"]) == 3 })
	if err := p.refs.Rename(p.path("refs.bib"), "newton", "other"); err == nil {
		t.Error("a key was used twice")
	}
	if err := p.refs.Rename(p.path("refs.bib"), "newton", "a b"); err == nil {
		t.Error("an invalid key was used")
	}
	chapter.readOnly = true
	if err := p.refs.Rename(p.path("refs.bib"), "newton", "x"); err == nil || !strings.Contains(p.read("refs.bib"), "newton") {
		t.Errorf("a read-only file was ignored: %v", err)
	}
	chapter.readOnly = false
	if err := p.refs.Rename(p.path("refs.bib"), "newton", "n/1704"); err != nil {
		t.Fatal(err)
	}
	if got := p.read("main.typ"); got != "#cite(label(\"n/1704\"))\\@newton @newtonian #cite(label(\"n/1704\"), form: \"year\")\n\n#bibliography(\"refs.bib\")\n" {
		t.Errorf("got %q", got)
	}
	if chapter.text != "// @newton\n#cite(label(\"n/1704\"), supplement: [p. 1])" {
		t.Errorf("got %q", chapter.text)
	}
	p.wait("the new key", func(r *service.References) bool { return len(r.Uses["n/1704"]) == 3 && r.IsUsed("n/1704") })
	if err := p.refs.Rename(p.path("refs.bib"), "n/1704", "new"); err != nil {
		t.Fatal(err)
	}
	if got := p.read("main.typ"); !strings.HasPrefix(got, "#cite(label(\"new\"))\\@newton @newtonian #cite(label(\"new\"), form: \"year\")") {
		t.Errorf("got %q", got)
	}
}

func TestAddReference(t *testing.T) {
	const entry = "@misc{new,\n  title = {N},\n}\n"
	t.Run("without a bibliography", func(t *testing.T) {
		p := newProject(t, map[string]string{"main.typ": "Text\n"})
		main := p.open("main.typ")
		p.wait("the document", func(r *service.References) bool { return r.Uses != nil })
		file, err := p.refs.Add(entry)
		if err != nil || file != p.path("references.bib") || p.read("references.bib") != entry {
			t.Fatalf("got %s, %v", file, err)
		}
		p.wait("the entry", func(r *service.References) bool { return r.IsUsed("new") })
		if err := p.refs.EnsureBibliography(); err != nil || main.text != "Text\n\n#bibliography(\"references.bib\")\n" {
			t.Errorf("got %q, %v", main.text, err)
		}
	})
	t.Run("missing file", func(t *testing.T) {
		p := newProject(t, map[string]string{"main.typ": "#bibliography(\"refs.bib\")\n"})
		p.open("main.typ")
		r := p.wait("the document", func(r *service.References) bool { return r.Document != "" })
		if !errors.Is(r.Files[0].Err, fs.ErrNotExist) {
			t.Errorf("got %v", r.Files[0].Err)
		}
		if file, err := p.refs.Add(entry); err != nil || file != p.path("refs.bib") || p.read("refs.bib") != entry {
			t.Errorf("got %s, %v", file, err)
		}
	})
	t.Run("only Hayagriva", func(t *testing.T) {
		p := newProject(t, map[string]string{"doc/main.typ": "#bibliography(\"/refs.yml\")\n", "refs.yml": "a:\n  type: Misc\n  title: A\n"})
		main := p.open("doc/main.typ")
		p.wait("the references", func(r *service.References) bool { return r.IsUsed("a") })
		if file, err := p.refs.Add(entry); err != nil || file != p.path("doc/references.bib") {
			t.Errorf("got %s, %v", file, err)
		}
		if main.text != "#bibliography((\"/refs.yml\", \"references.bib\"))\n" {
			t.Errorf("got %q", main.text)
		}
	})
	t.Run("style without a bibliography", func(t *testing.T) {
		p := newProject(t, map[string]string{"main.typ": "Text", "a.bib": twoBooks})
		main := p.open("main.typ")
		p.wait("the references", func(r *service.References) bool { return r.IsUsed("newton") })
		if err := p.refs.SetStyle("apa"); err != nil || main.text != "Text\n\n#bibliography(\"a.bib\", style: \"apa\")\n" {
			t.Errorf("got %q, %v", main.text, err)
		}
	})
}

// TestCitationStyles compiles a document with every style.
func TestCitationStyles(t *testing.T) {
	path, err := exec.LookPath("typst")
	if err != nil {
		t.Skip("typst is not installed")
	}
	for _, style := range typst.CitationStyles {
		t.Run(style.Name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(path, "compile", "-f", "pdf", "-", "-")
			source := strings.ReplaceAll(twoBooks, "\n", " ")
			cmd.Stdin = strings.NewReader("@newton @other[p. 1]\n#bibliography(bytes(\"" + source + "\"), style: \"" + style.Name + "\")")
			var stderr strings.Builder
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil || stderr.Len() > 0 {
				t.Errorf("%v: %s", err, stderr.String())
			}
		})
	}
	if s, ok := typst.FindCitationStyle("vancouver"); !ok || s.Title != "Vancouver" {
		t.Errorf("got %+v", s)
	}
	if s, ok := typst.FindCitationStyle(""); !ok || s.Title != "IEEE" {
		t.Errorf("got %+v", s)
	}
	if _, ok := typst.FindCitationStyle("own.csl"); ok {
		t.Error("a file is a built-in style")
	}
}
