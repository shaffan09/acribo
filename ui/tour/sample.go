package tour

import (
	_ "embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed sample/welcome.typ
var sampleText []byte

// CreateSample writes the document which is shown in the tour to a folder in dataDir, and
// returns its path. It is kept if it exists, as the user may have changed it.
func CreateSample(dataDir string) (string, error) {
	path := filepath.Join(dataDir, "tour", "Welcome to Acribo", "welcome.typ")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return path, nil
	} else if err != nil {
		return "", err
	}
	_, err = file.Write(sampleText)
	return path, errors.Join(err, file.Close())
}
