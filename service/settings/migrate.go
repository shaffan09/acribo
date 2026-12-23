package settings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// migrateAppData copies the settings, the recent projects and the installed tools from
// legacyDir to dir, if dir does not exist yet. legacyDir is left unchanged.
func migrateAppData(legacyDir, dir string) error {
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if st, err := os.Stat(legacyDir); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	} else if !st.IsDir() {
		return nil
	}

	// An interrupted copy must not be mistaken for a complete one.
	tmp, err := os.MkdirTemp(filepath.Dir(dir), filepath.Base(dir)+"-migration-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	if err := os.CopyFS(tmp, os.DirFS(legacyDir)); err != nil {
		return err
	}
	logs, err := filepath.Glob(filepath.Join(tmp, "*.log"))
	if err != nil {
		return err
	}
	for _, name := range logs {
		if err := os.Remove(name); err != nil {
			return err
		}
	}
	// The copies are readable by everyone, but the settings contain API keys.
	for _, pattern := range []string{"*.json", "*.db"} {
		files, err := filepath.Glob(filepath.Join(tmp, pattern))
		if err != nil {
			return err
		}
		for _, name := range files {
			if err := os.Chmod(name, 0600); err != nil {
				return err
			}
		}
	}
	if err := moveRootDir(filepath.Join(tmp, settingsFileName), legacyDir, dir); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}

// moveRootDir replaces the root directory in a settings file, which is an absolute path.
// All other settings are kept as they are.
func moveRootDir(file, oldRoot, newRoot string) error {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) || err == nil && strings.TrimSpace(string(data)) == "" {
		return nil
	} else if err != nil {
		return err
	}

	var doc, general map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	if doc["general"] == nil {
		return nil
	}
	if err := json.Unmarshal(doc["general"], &general); err != nil {
		return err
	}
	var root string
	if raw := general["rootDir"]; raw != nil {
		if err := json.Unmarshal(raw, &root); err != nil {
			return err
		}
	}
	if filepath.Clean(root) != filepath.Clean(oldRoot) {
		return nil
	}

	if general["rootDir"], err = json.Marshal(newRoot); err != nil {
		return err
	}
	if doc["general"], err = json.Marshal(general); err != nil {
		return err
	}
	if data, err = json.MarshalIndent(doc, "", "  "); err != nil {
		return err
	}
	return os.WriteFile(file, data, 0600)
}
