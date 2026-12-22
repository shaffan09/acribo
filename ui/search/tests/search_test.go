package tests

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/ui/search"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestFiles(t *testing.T) {
	root := writeFiles(t, map[string]string{"main.typ": "", "chapters/intro.typ": "", ".git/config": ""})
	files := search.ListFilesForTest(root)
	slices.Sort(files)
	if want := []string{"chapters/intro.typ", "main.typ"}; !slices.Equal(files, want) {
		t.Fatalf("got files %q, want %q", files, want)
	}
	if got := search.MatchFilesForTest(files, "intr"); len(got) != 1 || got[0] != "chapters/intro.typ" {
		t.Fatalf("got matches %q", got)
	}
}

func TestText(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"a.typ": "first\nÜber Licht und LICHT\n",
		"b.typ": "İ licht", // is longer in lower case
		"c.bin": "licht\x00",
	})
	got := search.SearchTextForTest(root, []string{"a.typ", "b.typ", "c.bin"}, "licht")
	if want := []string{"a.typ:1:5:Licht", "b.typ:0:2:licht"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// The titles of the commands are variables, so gotext can not find missing ones.
func TestCommandsAreTranslated(t *testing.T) {
	texts := search.CommandTexts()
	zh, _ := i18n.Get("zh-cn")
	for _, cmd := range keymap.Commands() {
		for _, text := range []string{cmd.Category, cmd.Title} {
			if !slices.Contains(texts, text) {
				t.Errorf("%q is missing in CommandTexts", text)
			}
			if zh.Translate(text) == text {
				t.Errorf("%q is not translated", text)
			}
		}
	}
}
