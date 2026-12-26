package tests

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"acribo/i18n"
	"acribo/keymap"
	"acribo/ui/search"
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

func TestFind(t *testing.T) {
	for _, test := range []struct {
		query search.Query
		src   string
		want  []int
	}{
		{search.Query{Text: "aa"}, "aaaAa", []int{0, 2}},
		{search.Query{Text: "über"}, "Über ÜBER über", []int{0, 5, 10}},
		{search.Query{Text: "über", MatchCase: true}, "Über ÜBER über", []int{10}},
		{search.Query{Text: "art", WholeWord: true}, "art part arts art_ (art) Art", []int{0, 20, 25}},
		{search.Query{Text: "@art", WholeWord: true}, "x@art @arts @art", []int{1, 12}},
		{search.Query{Text: "Σ"}, "σς", []int{0, 1}},
		{search.Query{Text: "k"}, "Kk", []int{0, 1}}, // the Kelvin sign
		{search.Query{Text: "😀b"}, "π😀b", []int{1}},
		{search.Query{}, "text", nil},
		{search.Query{Text: "longer"}, "long", nil},
	} {
		if got := test.query.FindForTest(test.src); !slices.Equal(got, test.want) {
			t.Errorf("%+v in %q: got %v, want %v", test.query, test.src, got, test.want)
		}
	}
}

func TestReplaceText(t *testing.T) {
	src := "Ein Haus.\r\nHaus und haus\n\nHaustür"
	query := search.Query{Text: "haus", Replacement: "Gebäude$1"}
	for _, test := range []struct {
		skip []int
		want string
	}{
		{nil, "Ein Gebäude$1.\r\nGebäude$1 und Gebäude$1\n\nGebäude$1tür"},
		{[]int{0, 2}, "Ein Haus.\r\nGebäude$1 und haus\n\nGebäude$1tür"},
		{[]int{0, 1, 2, 3}, src},
	} {
		change, err := query.ReplaceForTest(src, src, test.skip...)
		if got := string(change.Apply([]rune(src))); err != nil || got != test.want {
			t.Errorf("without %v: got %q, %v", test.skip, got, err)
		}
	}
	// The matches are found again if other lines were changed.
	moved := "Neu\n" + src
	if change, err := query.ReplaceForTest(src, moved, 1, 2, 3); err != nil || change.Start != 8 || change.End != 12 {
		t.Errorf("got %+v, %v after a line was added", change, err)
	}
	for _, changed := range []string{"", "Haus\n" + src, "Mein Haus.\r\nHaus und haus\n\nHaustür"} {
		if change, err := query.ReplaceForTest(src, changed); err == nil {
			t.Errorf("%q was changed by %+v", changed, change)
		}
	}
}

func TestSearchProject(t *testing.T) {
	root := writeFiles(t, map[string]string{
		"main.typ": "One one\n\none", "parts/a.typ": "x\n  a one", "open.typ": "one", ".hidden": "one",
		"image.png": "one\x00", "target/out.txt": "one",
	})
	outside := writeFiles(t, map[string]string{"other.typ": "one"})
	if err := os.Symlink(filepath.Join(outside, "other.typ"), filepath.Join(root, "link.typ")); err != nil {
		t.Log("no links: ", err)
	}
	got := search.Query{Text: "one"}.SearchProjectForTest(root, map[string]string{filepath.Join(root, "open.typ"): "\nnew one"})
	want := []string{"main.typ:0:0:One", "main.typ:0:4:one", "main.typ:2:0:one", "open.typ:1:4:one", "parts/a.typ:1:4:one"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
