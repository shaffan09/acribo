package tests

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"acribo/service/settings"
)

func writeFile(t *testing.T, name, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func settingsJSON(t *testing.T, rootDir string) string {
	t.Helper()
	root, err := json.Marshal(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	return `{"version":1,"general":{"rootDir":` + string(root) + `,"theme":"Nord Dark","language":"de-DE","deviceId":"x","checkUpdate":"true"},"tpix":{"apiKey":"secret"}}`
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		rel, _ := filepath.Rel(dir, path)
		files[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestMigrateAppData(t *testing.T) {
	base := t.TempDir()
	legacy, dir := filepath.Join(base, "typstify"), filepath.Join(base, "acribo")
	writeFile(t, filepath.Join(legacy, "settings.json"), settingsJSON(t, legacy), 0o600)
	writeFile(t, filepath.Join(legacy, "recent.db"), "projects", 0o600)
	writeFile(t, filepath.Join(legacy, "application.log"), "log", 0o644)
	writeFile(t, filepath.Join(legacy, "bin", "harper", "harper-ls"), "tool", 0o755)
	before := readTree(t, legacy)

	if err := settings.MigrateAppDataForTest(legacy, dir); err != nil {
		t.Fatal(err)
	}

	st := settings.NewSettingsForTest(dir, nil)
	general := st.General()
	if general.RootDir != dir || general.Theme != "Nord Dark" || general.Language != "de-DE" {
		t.Errorf("unexpected settings: %+v", general)
	}
	if key := st.Tpix().ApiKey; key != "secret" {
		t.Errorf("unexpected API key %q", key)
	}
	// Settings with the removed fields can still be saved.
	if err := general.Save(); err != nil {
		t.Error(err)
	}

	files := readTree(t, dir)
	if files["recent.db"] != "projects" || files["bin/harper/harper-ls"] != "tool" {
		t.Errorf("files are missing: %v", files)
	}
	if _, ok := files["application.log"]; ok {
		t.Error("the log was copied")
	}
	if runtime.GOOS != "windows" {
		for name, mode := range map[string]os.FileMode{"settings.json": 0o600, "recent.db": 0o600} {
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != mode {
				t.Errorf("unexpected mode %v of %s", info.Mode(), name)
			}
		}
		// The other bits depend on the umask.
		info, err := os.Stat(filepath.Join(dir, "bin", "harper", "harper-ls"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o100 == 0 {
			t.Errorf("harper-ls is not executable: %v", info.Mode())
		}
	}

	after := readTree(t, legacy)
	if len(after) != len(before) {
		t.Errorf("the old directory was changed: %v", after)
	}
	for name, content := range before {
		if after[name] != content {
			t.Errorf("%s was changed", name)
		}
	}
	if entries, _ := os.ReadDir(base); len(entries) != 2 {
		t.Errorf("temporary files are left: %v", entries)
	}
}

func TestMigrateAppDataKeepsCustomRoot(t *testing.T) {
	base := t.TempDir()
	legacy, dir, custom := filepath.Join(base, "typstify"), filepath.Join(base, "acribo"), t.TempDir()
	writeFile(t, filepath.Join(legacy, "settings.json"), settingsJSON(t, custom), 0o600)
	if err := settings.MigrateAppDataForTest(legacy, dir); err != nil {
		t.Fatal(err)
	}
	if root := settings.NewSettingsForTest(dir, nil).General().RootDir; root != custom {
		t.Errorf("unexpected root %s", root)
	}
}

func TestMigrateAppDataSkipped(t *testing.T) {
	base := t.TempDir()
	legacy, dir := filepath.Join(base, "typstify"), filepath.Join(base, "acribo")

	// There is nothing to copy.
	if err := settings.MigrateAppDataForTest(legacy, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("unexpected directory: %v", err)
	}

	// Existing data is not overwritten.
	writeFile(t, filepath.Join(legacy, "settings.json"), settingsJSON(t, legacy), 0o600)
	writeFile(t, filepath.Join(dir, "settings.json"), "{}", 0o600)
	if err := settings.MigrateAppDataForTest(legacy, dir); err != nil {
		t.Fatal(err)
	}
	if files := readTree(t, dir); len(files) != 1 || files["settings.json"] != "{}" {
		t.Errorf("existing data was changed: %v", files)
	}
}

func TestMigrateAppDataInvalidSettings(t *testing.T) {
	base := t.TempDir()
	legacy, dir := filepath.Join(base, "typstify"), filepath.Join(base, "acribo")
	writeFile(t, filepath.Join(legacy, "settings.json"), "{", 0o600)
	if err := settings.MigrateAppDataForTest(legacy, dir); err == nil {
		t.Error("expected an error")
	}
	if entries, _ := os.ReadDir(base); len(entries) != 1 {
		t.Errorf("an incomplete copy is left: %v", entries)
	}
}

func TestTourIsPendingAtFirstStart(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "typstify")
	writeFile(t, filepath.Join(legacy, "settings.json"), settingsJSON(t, legacy), 0o600)
	used := filepath.Join(base, "used")
	writeFile(t, filepath.Join(used, "settings.json"), settingsJSON(t, used), 0o600)

	for _, tt := range []struct{ name, legacy, dir, want string }{
		{"new", filepath.Join(base, "missing"), filepath.Join(base, "new"), settings.TourPending},
		{"from Typstify", legacy, filepath.Join(base, "migrated"), settings.TourPending},
		{"used before", legacy, used, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			st, err := settings.OpenSettingsForTest(tt.legacy, tt.dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := st.Onboarding().Tour; got != tt.want {
				t.Fatalf("got tour %q, want %q", got, tt.want)
			}
			if tt.legacy == legacy && st.General().Theme != "Nord Dark" {
				t.Errorf("the settings are lost: %+v", st.General())
			}

			// It stays pending until it is finished.
			st, err = settings.OpenSettingsForTest(tt.legacy, tt.dir)
			if err != nil {
				t.Fatal(err)
			}
			onboarding := st.Onboarding()
			if onboarding.Tour != tt.want {
				t.Fatalf("got tour %q at the second start, want %q", onboarding.Tour, tt.want)
			}
			onboarding.Tour = settings.TourDone
			if err := onboarding.Save(); err != nil {
				t.Fatal(err)
			}
			st, err = settings.OpenSettingsForTest(tt.legacy, tt.dir)
			if err != nil || st.Onboarding().Tour != settings.TourDone {
				t.Fatalf("got tour %q, %v after it is finished", st.Onboarding().Tour, err)
			}
		})
	}
}
