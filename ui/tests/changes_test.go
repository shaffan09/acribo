package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"acribo/keymap"
	"acribo/typst/markup"
	"acribo/ui/changes"
	"acribo/ui/editors"
	"acribo/utils"
)

func TestCommitChanges(t *testing.T) {
	if !utils.HasGit() {
		t.Skip("Git is not installed")
	}
	// The settings of the computer are not used.
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[user]\n\tuseConfigOnly = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	a := newAppUI(t)
	dir := a.openProject(map[string]string{"main.typ": "= Title\r\n\r\nSome text.\r\n", "part.typ": "Part\n", ".gitignore": ".acribo\n"})
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	a.openFile("main.typ")
	doc := a.Home().CurrentView().(*editors.TypstEditor)
	a.wait("the editor", doc.IsReady)

	a.shortcut(keymap.ToggleChanges)
	a.frame()
	a.shot("changes-start")
	panel := a.Changes()
	finished := func() bool { running, _ := panel.StateForTest(); return !running }
	panel.CreateForTest()
	a.wait("the repository", func() bool { return finished() && len(panel.FilesForTest()) == 3 })

	// Git doesn't know the name of the author, and nothing is changed.
	panel.CommitForTest("First")
	a.wait("the failure", finished)
	if _, err := panel.StateForTest(); err == nil || panel.MessageForTest() != "First" {
		t.Fatalf("got the error %v and the message %q", err, panel.MessageForTest())
	}
	a.shot("changes-error")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.com")
	panel.CommitForTest("First")
	a.wait("the first commit", func() bool { return finished() && len(panel.FilesForTest()) == 0 })
	if _, err := panel.StateForTest(); err != nil || panel.MessageForTest() != "" {
		t.Fatalf("got the error %v and the message %q", err, panel.MessageForTest())
	}

	// The text which is not saved yet is committed too, and a new file is noticed.
	end := len(doc.Text())
	if !doc.ApplyChange(markup.Change{Start: end, End: end, Text: "One more line.\n"}) {
		t.Fatal("the text was not changed")
	}
	if err := os.WriteFile(filepath.Join(dir, "new file.typ"), []byte("New\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.wait("the changes", func() bool { return len(panel.FilesForTest()) == 2 })
	a.shot("changes")
	for _, c := range panel.FilesForTest() {
		if c.File == "main.typ" {
			panel.ShowForTest(c)
		}
	}
	a.wait("the differences", func() bool {
		v, ok := a.Home().CurrentView().(*changes.View)
		if !ok {
			return false
		}
		added, removed, ok := v.ChangesForTest()
		return ok && added == 1 && removed == 0
	})
	a.shot("changes-diff")
	panel.SelectForTest("new file.typ", false)
	panel.CommitForTest("Second")
	a.wait("the second commit", func() bool { return finished() && len(panel.FilesForTest()) == 1 })
	if got := git("show", "HEAD:main.typ"); got != "= Title\r\n\r\nSome text.\r\nOne more line." {
		t.Errorf("committed %q", got)
	}
	if got := git("log", "--format=%s"); got != "Second\nFirst" {
		t.Errorf("the commits are %q", got)
	}
	if got := git("status", "--porcelain"); got != `?? "new file.typ"` {
		t.Errorf("the status is %q", got)
	}
}
