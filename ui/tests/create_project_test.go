package tests

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"acribo/keymap"
	"acribo/ui/dialog"
)

func TestCreateProject(t *testing.T) {
	a := newAppUI(t)
	a.openProject(map[string]string{"main.typ": "Text"})
	var picture bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 309, 400))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for y := 40; y < 360; y += 20 {
		for x := 40; x < 270; x++ {
			img.Set(x, y, color.Black)
		}
	}
	if err := png.Encode(&picture, img); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/index.json":
			io.WriteString(w, `[{"name": "missing-note", "version": "0.1.0", "categories": ["report"], "description": "Notes of a lecture", "updatedAt": 1, "template": {}},
				{"name": "missing-thesis", "version": "1.0.0", "categories": ["thesis"], "updatedAt": 2, "template": {}}]`)
		case strings.HasPrefix(r.URL.Path, "/thumbnails/missing-thesis"):
			w.Write(picture.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	open := func() dialog.CreateProjectForTest {
		t.Helper()
		a.shortcut(keymap.NewProject)
		a.wait("the dialog", func() bool { return a.Modal() != nil })
		return dialog.NewCreateProjectForTest(a.Modal())
	}

	// Without a connection a blank document can be created.
	d := open()
	a.wait("the templates of the computer", func() bool { _, _, ok := d.Templates(); return ok })
	if _, online, _ := d.Templates(); online {
		t.Fatal("the templates were loaded without a server")
	}
	d.Create("", "")
	a.wait("the missing name", func() bool { _, err, _ := d.State(); return err != nil })
	d.Create("../outside", t.TempDir())
	a.wait("the wrong name", func() bool {
		_, err, _ := d.State()
		return err != nil && strings.Contains(err.Error(), "folder")
	})
	parent := t.TempDir()
	d.Create("Meine Arbeit", parent)
	want := filepath.Join(parent, "Meine Arbeit")
	a.wait("the project", func() bool { return a.srv.CurrentProjectDir() == want })
	if _, err := os.Stat(filepath.Join(want, "main.typ")); err != nil {
		t.Error(err)
	}
	a.wait("the closed dialog", func() bool { return a.Modal() == nil })

	a.srv.PkgService().SetServer(server.URL + "/")
	d = open()
	a.wait("the picture", func() bool { return d.HasPicture("@preview/missing-thesis:1.0.0") })
	d.Search("report", "lecture")
	if names, online, _ := d.Templates(); !online || !slices.Equal(names, []string{"@preview/missing-note:0.1.0"}) {
		t.Errorf("found the templates %q", names)
	}
	d.Search("", "")
	if !d.Select("missing-thesis") {
		t.Fatal("the template is not shown")
	}
	a.shot("templates")

	// The dialog stays open, and shows why the project was not created.
	d.Create("Other", filepath.Join(parent, "does not exist"))
	a.wait("the error", func() bool { progress, err, _ := d.State(); return progress == "" && err != nil })
	if _, _, closed := d.State(); closed || a.srv.CurrentProjectDir() != want {
		t.Error("the dialog was closed after an error")
	}
	a.shot("templates-error")
}
