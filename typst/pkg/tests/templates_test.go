package tests

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"acribo/service/settings"
	"acribo/typst"
	"acribo/typst/pkg"
)

const index = `[
	{"name": "note", "version": "0.9.0", "compiler": "0.11.0", "categories": ["report"], "updatedAt": 10, "template": {"path": "template"}},
	{"name": "note", "version": "0.10.0", "categories": ["report"], "updatedAt": 20, "description": "Lecture Notes", "keywords": ["maths"], "template": {"path": "template"}},
	{"name": "note", "version": "0.11.0", "compiler": "99.0.0", "categories": ["report"], "updatedAt": 90, "template": {"path": "template"}},
	{"name": "library", "version": "1.0.0", "updatedAt": 40},
	{"name": "empty", "version": "1.0.0", "updatedAt": 40, "template": null},
	{"name": "thesis", "version": "1.0.0", "categories": ["thesis", "book"], "updatedAt": 30, "template": {"path": "template"}}
]`

func names(list []pkg.TypstPkg) []string {
	var names []string
	for _, p := range list {
		names = append(names, p.ImportPath())
	}
	return names
}

func TestParseTemplates(t *testing.T) {
	list, err := pkg.ParseTemplatesForTest([]byte(index), "0.15.1")
	if want := []string{"@preview/thesis:1.0.0", "@preview/note:0.10.0"}; err != nil || !slices.Equal(names(list), want) {
		t.Fatalf("got %q, %v, want %q", names(list), err, want)
	}
	if list, _ := pkg.ParseTemplatesForTest([]byte(index), ""); names(list)[0] != "@preview/note:0.11.0" {
		t.Errorf("without a known version of Typst: got %q", names(list))
	}
	if _, err := pkg.ParseTemplatesForTest([]byte("<html>"), ""); err == nil {
		t.Error("a damaged index is accepted")
	}

	note := list[1]
	for _, test := range []struct {
		category, query string
		want            bool
	}{
		{"", "", true}, {"report", "", true}, {"thesis", "", false}, {"", "LECTURE note", true}, {"report", "math", true}, {"", "lecture thesis", false},
	} {
		if got := note.Matches(test.category, test.query); got != test.want {
			t.Errorf("%q in %q: got %v", test.query, test.category, got)
		}
	}
}

func TestTemplates(t *testing.T) {
	typst.SetupCmdBuilder("")
	cache := t.TempDir()
	for version, kind := range map[string]string{"local/letter/0.9.0": "template", "local/letter/0.10.0": "template", "local/tools/1.0.0": "library"} {
		dir := filepath.Join(cache, filepath.FromSlash(version))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := "[package]\nname = \"" + filepath.Base(filepath.Dir(dir)) + "\"\nversion = \"" + filepath.Base(dir) + "\"\nentrypoint = \"lib.typ\"\n"
		if kind == "template" {
			manifest += "[template]\npath = \"template\"\nentrypoint = \"main.typ\"\n"
		}
		if err := os.WriteFile(filepath.Join(dir, "typst.toml"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	service := pkg.NewTypstPkgService(&settings.TypstSettings{PackageCacheDir: cache}, &settings.TpixSettings{}, io.Discard)

	online, requests := false, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch {
		case !online:
			http.Error(w, "no", http.StatusServiceUnavailable)
		case r.URL.Path == "/index.json":
			io.WriteString(w, index)
		case r.URL.Path == "/thumbnails/note-0.10.0-small.webp":
			io.WriteString(w, "picture")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	service.SetServer(server.URL + "/")

	list, ok, err := service.Templates(context.Background())
	if want := []string{"@local/letter:0.10.0"}; err != nil || ok || !slices.Equal(names(list), want) {
		t.Fatalf("without a connection: got %q, %v, %v, want %q", names(list), ok, err, want)
	}
	if list[0].HasPicture() {
		t.Error("a template of the computer has a picture")
	}

	online, requests = true, 0
	for range 2 {
		if list, ok, err = service.Templates(context.Background()); err != nil || !ok || len(list) != 2 {
			t.Fatalf("got %q, %v, %v", names(list), ok, err)
		}
	}
	if requests != 1 {
		t.Errorf("the index was loaded %d times", requests)
	}
	i := slices.IndexFunc(list, func(p pkg.TypstPkg) bool { return p.Name == "note" })
	if data, err := service.Picture(context.Background(), list[i]); err != nil || string(data) != "picture" {
		t.Errorf("got the picture %q, %v", data, err)
	}
	if _, err := service.Picture(context.Background(), list[1-i]); err == nil {
		t.Error("a missing picture is no error")
	}
}
