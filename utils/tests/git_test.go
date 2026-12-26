package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"acribo/utils"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q: %v\n%s", args, err, out)
	}
	return string(out)
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	file := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRepo creates a repository which doesn't use the settings of the computer.
func newRepo(t *testing.T, identity bool) string {
	t.Helper()
	if !utils.HasGit() {
		t.Skip("Git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := utils.GitInit(dir); err != nil {
		t.Fatal(err)
	}
	if identity {
		git(t, dir, "config", "user.name", "Test")
		git(t, dir, "config", "user.email", "test@example.com")
	} else {
		git(t, dir, "config", "user.useConfigOnly", "true")
	}
	return dir
}

func describe(changes []utils.GitFileChange) []string {
	names := map[utils.Status]string{utils.StatusUntracked: "untracked", utils.StatusAdded: "added", utils.StatusDeleted: "deleted",
		utils.StatusRenamed: "renamed", utils.StatusModified: "modified", utils.StatusStaged: "staged", utils.StatusStagedModified: "staged+modified", utils.StatusConflict: "conflict"}
	var list []string
	for _, c := range changes {
		text := names[c.Status] + " " + c.File
		if c.OldFile != "" {
			text += " < " + c.OldFile
		}
		list = append(list, text)
	}
	slices.Sort(list)
	return list
}

func expect(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestParseGitStatus(t *testing.T) {
	out := " M p/a b.typ\x00R  p/new.typ\x00old/x.typ\x00AM p/ü.typ\x00UU p/c.typ\x00AA p/d.typ\x00D  p/gone.typ\x00?? p/gone.typ\x00?? p/nested/\x00 T p/link\x00AD p/e.typ\x00"
	expect(t, "status", describe(utils.ParseGitStatusForTest(out, "p/")),
		"added ü.typ", "conflict c.typ", "conflict d.typ", "deleted e.typ", "modified a b.typ", "modified gone.typ", "modified link", "renamed new.typ < ../old/x.typ")
	if got := utils.ParseGitStatusForTest("", ""); len(got) != 0 {
		t.Errorf("got %v for no output", got)
	}
}

func TestGitCommit(t *testing.T) {
	repo := newRepo(t, true)
	project := filepath.Join(repo, "my thesis")
	write(t, repo, "outside.txt", "1\n")
	for _, name := range []string{"main.typ", "old name.typ", "gone.typ", "Übersicht.typ", "kept.typ", "staged.typ"} {
		write(t, project, name, "= "+name+"\n\nSome text which is long enough to be found again.\n")
	}
	// The first commit has no parent.
	if err := utils.GitCommit(project, "First", utils.GitRepoStatus(project)); err != nil {
		t.Fatal(err)
	}
	expect(t, "after the first commit", describe(utils.GitRepoStatus(project)))
	expect(t, "the repository", describe(utils.GitRepoStatus(repo)), "untracked outside.txt")

	if dir, err := utils.GitDir(project); err != nil || dir != filepath.Join(repo, ".git") {
		t.Errorf("the data is in %q, %v", dir, err)
	}

	write(t, project, "main.typ", "new\n")
	write(t, project, "Übersicht.typ", "neu\n")
	write(t, project, "kept.typ", "not committed\n")
	write(t, project, "staged.typ", "staged\n")
	write(t, project, "part/:(odd*) name.typ", "odd\n")
	write(t, project, "part/other.typ", "other\n")
	git(t, project, "add", "staged.typ")
	git(t, project, "mv", "old name.typ", "new name.typ")
	if err := os.Remove(filepath.Join(project, "gone.typ")); err != nil {
		t.Fatal(err)
	}
	changes := utils.GitRepoStatus(project)
	expect(t, "changes", describe(changes), "deleted gone.typ", "modified kept.typ", "modified main.typ", "modified Übersicht.typ",
		"renamed new name.typ < old name.typ", "staged staged.typ", "untracked part/:(odd*) name.typ", "untracked part/other.typ")
	if got := utils.GitFileStatus(filepath.Join(project, "Übersicht.typ")); got != utils.StatusModified {
		t.Errorf("the status of the file is %v", got)
	}
	selected := slices.DeleteFunc(slices.Clone(changes), func(c utils.GitFileChange) bool {
		return c.File == "kept.typ" || c.File == "staged.typ" || c.File == "part/other.typ"
	})
	if err := utils.GitCommit(project, "-m is a message\n\nwith a \"text\"", selected); err != nil {
		t.Fatal(err)
	}
	expect(t, "the rest", describe(utils.GitRepoStatus(project)), "modified kept.typ", "staged staged.typ", "untracked part/other.typ")
	if got := strings.TrimSpace(git(t, repo, "log", "-1", "--format=%B")); got != "-m is a message\n\nwith a \"text\"" {
		t.Errorf("the message is %q", got)
	}
	if content, err := utils.GitCommittedContent(project, "part/:(odd*) name.typ"); err != nil || string(content) != "odd\n" {
		t.Errorf("the committed content is %q, %v", content, err)
	}
	if content, err := utils.GitCommittedContent(project, "../my thesis/main.typ"); err != nil || string(content) != "new\n" {
		t.Errorf("the committed content of another folder is %q, %v", content, err)
	}
}

func TestGitCommitFails(t *testing.T) {
	repo := newRepo(t, false)
	write(t, repo, "main.typ", "text\n")
	before := describe(utils.GitRepoStatus(repo))
	err := utils.GitCommit(repo, "First", utils.GitRepoStatus(repo))
	if err == nil || !strings.Contains(err.Error(), "user.email") && !strings.Contains(err.Error(), "user.useConfigOnly") {
		t.Errorf("the message of Git is missing: %v", err)
	}
	expect(t, "after the failure", describe(utils.GitRepoStatus(repo)), before...)
	if err := utils.GitCommit(repo, "Nothing", nil); err == nil {
		t.Error("a commit without files succeeded")
	}
}

func TestGitConflict(t *testing.T) {
	repo := newRepo(t, true)
	commit := func(text string) {
		write(t, repo, "main.typ", text)
		git(t, repo, "add", "main.typ")
		git(t, repo, "commit", "-qm", text)
	}
	commit("one\n")
	git(t, repo, "checkout", "-qb", "other")
	commit("two\n")
	git(t, repo, "checkout", "-q", "-")
	commit("three\n")
	merge := exec.Command("git", "merge", "other")
	merge.Dir = repo
	if err := merge.Run(); err == nil {
		t.Fatal("there is no conflict")
	}
	changes := utils.GitRepoStatus(repo)
	expect(t, "changes", describe(changes), "conflict main.typ")
	if err := utils.GitCommit(repo, "Merge", changes); err == nil {
		t.Error("a file with a conflict was committed")
	}
	expect(t, "after the commit", describe(utils.GitRepoStatus(repo)), "conflict main.typ")
}
