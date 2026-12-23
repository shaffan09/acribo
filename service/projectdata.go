package service

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

const (
	projectDataDir = ".acribo"
	// legacyProjectDataDir is the directory of Typstify, the application Acribo is based on.
	legacyProjectDataDir = ".typstify"
)

// projectDataFile returns the path of a file in $projectDir/.acribo, and creates the
// directory if it is missing. The first time, the files of a project which was edited with
// Typstify are copied.
func projectDataFile(projectDir, name string) (string, error) {
	dir := filepath.Join(projectDir, projectDataDir)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := copyLegacyProjectData(projectDir, dir); err != nil {
			log.Printf("copy the project data of Typstify failed: %v", err)
		}
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

func copyLegacyProjectData(projectDir, dir string) error {
	legacyDir := filepath.Join(projectDir, legacyProjectDataDir)
	if st, err := os.Stat(legacyDir); err != nil || !st.IsDir() {
		return nil
	}

	// The workspace and the bibliography service can get here at the same time, and must not
	// see a part of the files.
	tmp, err := os.MkdirTemp(projectDir, projectDataDir+"-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.CopyFS(tmp, os.DirFS(legacyDir)); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0755); err != nil {
		return err
	}
	if err := os.Rename(tmp, dir); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}
