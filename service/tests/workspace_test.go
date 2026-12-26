package tests

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"acribo/service"
	"acribo/service/bus"
)

func newTestWorkspace(t *testing.T) *service.WorkspaceService {
	t.Helper()

	ws, closeWorkspace := service.NewWorkspaceServiceForTest(t.TempDir(), bus.NewEventBus(context.Background(), true))
	t.Cleanup(closeWorkspace)

	return ws
}

func writeTypFile(t *testing.T, dir string, name string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("= Test\n"), 0644); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestSetEntryFile(t *testing.T) {
	projectDir := t.TempDir()
	entryFile := writeTypFile(t, projectDir, "main.typ")

	ws := newTestWorkspace(t)
	ws.SwitchWorkspace(projectDir)

	if got := ws.EntryFile(); got != "" {
		t.Fatalf("expected no entry file initially, got %q", got)
	}

	if err := ws.SetEntryFile("main.typ"); err != nil {
		t.Fatalf("SetEntryFile failed: %v", err)
	}

	if got := ws.EntryFile(); got != entryFile {
		t.Fatalf("expected entry file %q, got %q", entryFile, got)
	}

	// The pin must be persisted in the workspace settings file.
	if got := ws.LoadWorkspaceSettings().EntryFile; got != "main.typ" {
		t.Fatalf("expected persisted entry file %q, got %q", "main.typ", got)
	}

	if err := ws.SetEntryFile(""); err != nil {
		t.Fatalf("unpinning the entry file failed: %v", err)
	}

	if got := ws.EntryFile(); got != "" {
		t.Fatalf("expected no entry file after unpinning, got %q", got)
	}
}

func TestSetEntryFileValidation(t *testing.T) {
	projectDir := t.TempDir()
	writeTypFile(t, projectDir, "chapters/chapter1.typ")

	ws := newTestWorkspace(t)
	ws.SwitchWorkspace(projectDir)

	for _, relPath := range []string{
		"missing.typ",    // does not exist
		"..",             // not a file
		"../outside.typ", // escapes the project root
		filepath.Join(projectDir, "chapters/chapter1.typ"), // not a local path
	} {
		if err := ws.SetEntryFile(relPath); err == nil {
			t.Fatalf("expected an error when pinning %q", relPath)
		}
	}

	// Nested files are fine.
	if err := ws.SetEntryFile("chapters/chapter1.typ"); err != nil {
		t.Fatalf("SetEntryFile failed: %v", err)
	}
}

func TestEntryFileIsPerWorkspace(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	entryA := writeTypFile(t, dirA, "main.typ")
	entryB := writeTypFile(t, dirB, "thesis.typ")

	ws := newTestWorkspace(t)

	ws.SwitchWorkspace(dirA)
	if err := ws.SetEntryFile("main.typ"); err != nil {
		t.Fatalf("SetEntryFile failed: %v", err)
	}

	ws.SwitchWorkspace(dirB)
	if got := ws.EntryFile(); got != "" {
		t.Fatalf("expected workspace B to have no entry file, got %q", got)
	}
	if err := ws.SetEntryFile("thesis.typ"); err != nil {
		t.Fatalf("SetEntryFile failed: %v", err)
	}

	ws.SwitchWorkspace(dirA)
	if got := ws.EntryFile(); got != entryA {
		t.Fatalf("expected entry file %q, got %q", entryA, got)
	}

	ws.SwitchWorkspace(dirB)
	if got := ws.EntryFile(); got != entryB {
		t.Fatalf("expected entry file %q, got %q", entryB, got)
	}
}

func TestEntryFileRemovedFromDisk(t *testing.T) {
	projectDir := t.TempDir()
	entryFile := writeTypFile(t, projectDir, "main.typ")

	ws := newTestWorkspace(t)
	ws.SwitchWorkspace(projectDir)
	if err := ws.SetEntryFile("main.typ"); err != nil {
		t.Fatalf("SetEntryFile failed: %v", err)
	}

	// Unpinning clears the entry file.
	if err := ws.SetEntryFile(""); err != nil {
		t.Fatalf("SetEntryFile failed: %v", err)
	}
	if got := ws.EntryFile(); got != "" {
		t.Fatalf("expected no entry file, got %q", got)
	}

	// A pin pointing to a file that disappeared is resolved to nothing the next
	// time the workspace is opened.
	if err := ws.SetEntryFile("main.typ"); err != nil {
		t.Fatalf("SetEntryFile failed: %v", err)
	}
	if err := os.Remove(entryFile); err != nil {
		t.Fatal(err)
	}

	ws.SwitchWorkspace(projectDir)
	if got := ws.EntryFile(); got != "" {
		t.Fatalf("expected a deleted entry file to be ignored, got %q", got)
	}
}

func TestLegacyProjectDataIsCopied(t *testing.T) {
	projectDir := t.TempDir()
	entryFile := writeTypFile(t, projectDir, "main.typ")
	other := writeTypFile(t, projectDir, "other.typ")
	legacyFile := filepath.Join(projectDir, ".typstify", "settings.json")
	legacy := `{"preview_mode":"slide","entry_file":"main.typ"}`
	if err := os.MkdirAll(filepath.Dir(legacyFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyFile, []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}

	ws := newTestWorkspace(t)
	ws.SwitchWorkspace(projectDir)
	if got := ws.EntryFile(); got != entryFile {
		t.Fatalf("expected entry file %q, got %q", entryFile, got)
	}
	if got := ws.LoadWorkspaceSettings().PreviewMode; got != "slide" {
		t.Fatalf("unexpected preview mode %q", got)
	}

	// Changes are stored in the new directory only, and are not overwritten by the old data.
	if err := ws.SetEntryFile("other.typ"); err != nil {
		t.Fatal(err)
	}
	ws = newTestWorkspace(t)
	ws.SwitchWorkspace(projectDir)
	if got := ws.EntryFile(); got != other {
		t.Fatalf("expected entry file %q, got %q", other, got)
	}
	if data, err := os.ReadFile(legacyFile); err != nil || string(data) != legacy {
		t.Fatalf("the old settings were changed: %s, %v", data, err)
	}
	if dirs, _ := filepath.Glob(filepath.Join(projectDir, ".acribo-*")); len(dirs) > 0 {
		t.Fatalf("temporary directories are left: %v", dirs)
	}
}

func TestWordGoals(t *testing.T) {
	projectDir := t.TempDir()
	first, second := filepath.Join(projectDir, "parts", "1.typ"), filepath.Join(projectDir, "parts2.typ")
	ws := newTestWorkspace(t)
	ws.SetWordGoal(first, 100) // without a project
	ws.SwitchWorkspace(projectDir)
	if err := os.WriteFile(filepath.Join(projectDir, "main.typ"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := ws.SetEntryFile("main.typ"); err != nil {
		t.Fatal(err)
	}

	ws.SetWordGoal(first, 5000)
	ws.SetWordGoal(second, 200)
	ws.SetWordGoal(filepath.Join(filepath.Dir(projectDir), "outside.typ"), 7)
	settings := ws.LoadWorkspaceSettings()
	if len(settings.WordGoals) != 2 || settings.WordGoals["parts/1.typ"] != 5000 || settings.EntryFile != "main.typ" {
		t.Fatalf("got the settings %+v", settings)
	}

	ws.RenameWordGoals(filepath.Join(projectDir, "parts"), filepath.Join(projectDir, "chapters"))
	if ws.WordGoal(filepath.Join(projectDir, "chapters", "1.typ")) != 5000 || ws.WordGoal(first) != 0 || ws.WordGoal(second) != 200 {
		t.Errorf("got the goals %v after the folder was renamed", ws.LoadWorkspaceSettings().WordGoals)
	}
	ws.SetWordGoal(second, 0)
	if goals := ws.LoadWorkspaceSettings().WordGoals; len(goals) != 1 {
		t.Errorf("got the goals %v after one was removed", goals)
	}
}
