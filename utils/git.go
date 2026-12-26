package utils

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type GitFileChange struct {
	Status Status
	// File is the path relative to the folder of the project, with slashes.
	File string
	// OldFile is the path before the file was renamed.
	OldFile string
	// untracked is set if the file has to be added before it can be committed.
	untracked bool
}

type RefKind int

const (
	RefLocal RefKind = iota
	RefRemote
	RefTag
)

type BranchInfo struct {
	Name    string  // short name (e.g. "main", "origin/main", "v1.0")
	Kind    RefKind // local branch, remote branch, or tag
	Commit  string  // short commit hash
	Author  string
	Date    string // relative time
	Message string // commit subject / tag message
}

func IsGitRepo(filePath string) bool {
	if _, err := exec.LookPath("git"); err != nil {
		log.Println("No git found in PATH, diff will be disabled.")
		return false
	}

	// Get the absolute path and directory
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		log.Printf("Failed to get absolute path: %v", err)
		return false
	}
	dir := filepath.Dir(absPath)

	// Run git diff
	cmd := BuildCmd(context.Background(), "git", "rev-parse", "--is-inside-work-tree")
	cmd.Dir = dir
	output, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(output)) != "true" {
		if err != nil {
			log.Println("Failed to detect git repo: ", err)
		}
		return false
	}

	return true

}

func CurrentGitBranch(projectPath string) (string, error) {
	cmd := BuildCmd(context.Background(), "git", "branch", "--show-current")
	cmd.Dir = projectPath

	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// CurrentCommitHash returns the short hash of HEAD (e.g. "4f3a2b1").
func CurrentCommitHash(projectPath string) (string, error) {
	cmd := BuildCmd(context.Background(), "git", "rev-parse", "--short", "HEAD")
	cmd.Dir = projectPath
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// HeadRefName returns a human-readable name for HEAD when in detached state.
// It tries to find a matching tag or remote branch; falls back to the short
// commit hash. Returns empty string if HEAD is on a local branch (not detached).
func HeadRefName(projectPath string) string {
	// git describe --all --exact-match returns the ref name if HEAD
	// exactly matches a tag or branch tip.
	cmd := BuildCmd(context.Background(), "git", "describe", "--all", "--exact-match", "HEAD")
	cmd.Dir = projectPath
	out, err := cmd.Output()
	if err == nil {
		name := strings.TrimSpace(string(out))
		// Strip prefixes: heads/ tags/ remotes/
		name = strings.TrimPrefix(name, "heads/")
		name = strings.TrimPrefix(name, "tags/")
		name = strings.TrimPrefix(name, "remotes/")
		return name
	}

	// Fall back to short hash.
	hash, err := CurrentCommitHash(projectPath)
	if err != nil {
		return ""
	}
	return hash
}

type Status int

const (
	StatusUnchanged Status = iota
	StatusUntracked
	StatusModified
	StatusStaged
	StatusStagedModified // Staged changes exist, AND further unstaged changes exist
	StatusAdded
	StatusDeleted
	StatusRenamed
	StatusConflict
)

// String representation for debugging or UI tooltips
func (s Status) String() string {
	return []string{
		"Unchanged", "Untracked", "Modified", "Staged",
		"Staged + Modified", "Added", "Deleted", "Renamed", "Conflict",
	}[s]
}

func mapCharsToStatus(x, y rune) Status {
	switch {
	// Untracked
	case x == '?' && y == '?':
		return StatusUntracked

	// Conflicts (U is common in merge conflicts)
	case x == 'U' || y == 'U' || (x == 'A' && y == 'A') || (x == 'D' && y == 'D'):
		return StatusConflict

	// Deletions, also of files which were staged before
	case x == 'D' || y == 'D':
		return StatusDeleted

	case x == 'R' || y == 'R':
		return StatusRenamed

	// Added to the index, and maybe modified after that. Copies are new files too.
	case x == 'A' || y == 'A' || x == 'C' || y == 'C':
		return StatusAdded

	// The type changes if a file is replaced with a link.
	case x == ' ' && (y == 'M' || y == 'T'):
		return StatusModified
	case (x == 'M' || x == 'T') && y == ' ':
		return StatusStaged
	case (x == 'M' || x == 'T') && (y == 'M' || y == 'T'):
		return StatusStagedModified

	default:
		return StatusUnchanged
	}
}

// runGit runs Git in a folder, and returns its output. Its messages are the error.
func runGit(dir string, input []byte, args ...string) ([]byte, error) {
	cmd := BuildCmd(context.Background(), "git", args...)
	cmd.Dir = dir
	// There is no terminal to ask for a password. Reading must not lock or change the index.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	var out, messages bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(input), &out, &messages
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return nil, err
		}
		for _, text := range []string{messages.String(), out.String()} {
			if text = strings.TrimSpace(text); text != "" {
				return nil, errors.New(text)
			}
		}
		return nil, err
	}
	return out.Bytes(), nil
}

// HasGit reports whether Git is installed.
func HasGit() bool {
	_, err := exec.LookPath("git")
	return err == nil
}

// GitDir returns the folder with the data of the repository which contains a folder.
func GitDir(dir string) (string, error) {
	out, err := runGit(dir, nil, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	return filepath.FromSlash(strings.TrimRight(string(out), "\r\n")), nil
}

// GitFileStatus returns the status of the file.
func GitFileStatus(filePath string) Status {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return StatusUnchanged
	}
	// --porcelain=v1 for stable output.
	out, err := runGit(filepath.Dir(absPath), nil, "--literal-pathspecs", "status", "--porcelain=v1", "-z", "--", filepath.Base(absPath))
	if err != nil || len(out) < 2 {
		return StatusUnchanged
	}

	// X = Staged status, Y = Unstaged status
	return mapCharsToStatus(rune(out[0]), rune(out[1]))
}

// GitRepoStatus returns the changed files in a folder, which can be a part of a repository.
func GitRepoStatus(projectDir string) []GitFileChange {
	prefix, err := runGit(projectDir, nil, "rev-parse", "--show-prefix")
	if err != nil {
		return nil
	}
	out, err := runGit(projectDir, nil, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ".")
	if err != nil {
		return nil
	}
	return parseGitStatus(out, strings.TrimRight(string(prefix), "\r\n"))
}

// parseGitStatus parses the output of git status with -z. The prefix is the path of the folder
// in the repository, with a slash at its end.
func parseGitStatus(out []byte, prefix string) []GitFileChange {
	relative := func(name string) string {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			return rest
		}
		// A file can be moved from another folder of the repository.
		return strings.Repeat("../", strings.Count(prefix, "/")) + name
	}
	changes := make([]GitFileChange, 0)
	entries := strings.Split(string(out), "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		x, y := rune(entry[0]), rune(entry[1])
		change := GitFileChange{Status: mapCharsToStatus(x, y), File: relative(entry[3:]), untracked: x == '?'}
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			i++ // The old name is the next entry.
			if i < len(entries) && change.Status == StatusRenamed {
				change.OldFile = relative(entries[i])
			}
		}
		if strings.HasSuffix(change.File, "/") {
			continue // another repository
		}
		// A file which was only removed from the index is listed twice.
		if j := slices.IndexFunc(changes, func(c GitFileChange) bool { return c.File == change.File }); change.untracked && j >= 0 {
			changes[j].Status, changes[j].untracked = StatusModified, true
			continue
		}
		changes = append(changes, change)
	}
	return changes
}

// GitCommittedContent returns the content of a file in the last commit. The path is relative to
// the folder, with slashes.
func GitCommittedContent(dir, file string) ([]byte, error) {
	if !strings.HasPrefix(file, "../") {
		file = "./" + file
	}
	return runGit(dir, nil, "show", "HEAD:"+file)
}

// GitInit creates a repository in a folder.
func GitInit(dir string) error {
	_, err := runGit(dir, nil, "init")
	return err
}

// GitCommit commits the current content of the files, and nothing else. Other files which are
// staged stay staged.
func GitCommit(dir, message string, changes []GitFileChange) error {
	list := func(files []string) []byte {
		if len(files) == 0 {
			return nil
		}
		return []byte(strings.Join(files, "\x00") + "\x00")
	}
	var files, untracked []string
	for _, c := range changes {
		if c.Status == StatusConflict {
			return errors.New(c.File + ": " + "unmerged")
		}
		files = append(files, c.File)
		if c.OldFile != "" {
			files = append(files, c.OldFile)
		}
		if c.untracked {
			untracked = append(untracked, c.File)
		}
	}
	if len(files) == 0 {
		return errors.New("no files")
	}
	// The names are sent as input, as there can be too many for the arguments, and they are not
	// patterns. This does the same as names after --.
	names := []string{"--pathspec-from-file=-", "--pathspec-file-nul"}
	if len(untracked) > 0 {
		if _, err := runGit(dir, list(untracked), append([]string{"--literal-pathspecs", "add"}, names...)...); err != nil {
			return err
		}
	}
	_, err := runGit(dir, list(files), append([]string{"--literal-pathspecs", "commit", "--quiet", "--only", "--message=" + message}, names...)...)
	if err != nil && len(untracked) > 0 {
		if _, err := runGit(dir, list(untracked), append([]string{"--literal-pathspecs", "reset", "--quiet"}, names...)...); err != nil {
			log.Println("unstage the new files failed: ", err)
		}
	}
	return err
}

// ListGitBranches returns all local and remote branches with commit metadata,
// sorted by most recently committed.
func ListGitBranches(projectDir string) ([]BranchInfo, error) {
	cmd := BuildCmd(context.Background(), "git", "for-each-ref",
		"--sort=-committerdate",
		"--format=%(refname:short)|%(refname)|%(objectname:short)|%(authorname)|%(committerdate:relative)|%(subject)",
		"refs/heads", "refs/remotes", "refs/tags",
	)
	cmd.Dir = projectDir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}

	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return nil, nil
	}

	lines := strings.Split(trimmed, "\n")
	branches := make([]BranchInfo, 0, len(lines))
	for _, line := range lines {
		parts := strings.SplitN(line, "|", 6)
		if len(parts) < 6 {
			continue
		}
		kind := RefLocal
		if strings.HasPrefix(parts[1], "refs/remotes/") {
			kind = RefRemote
		} else if strings.HasPrefix(parts[1], "refs/tags/") {
			kind = RefTag
		}
		branches = append(branches, BranchInfo{
			Name:    parts[0],
			Kind:    kind,
			Commit:  parts[2],
			Author:  parts[3],
			Date:    parts[4],
			Message: parts[5],
		})
	}

	return branches, nil
}

// SwitchGitBranch checks out the named branch.
func SwitchGitBranch(projectDir, branch string) error {
	cmd := BuildCmd(context.Background(), "git", "checkout", branch)
	cmd.Dir = projectDir
	return cmd.Run()
}
