//go:build !darwin

package dialog

import (
	"os"

	"looz.ws/typstify/service"
)

// ChooseOpenPath lets the user select a file or a folder. It blocks, so it must be called in
// a goroutine.
func ChooseOpenPath(srv *service.ServiceFacade, _ string) (string, error) {
	// The chooser opens the selected path, which can be a folder too.
	reader, err := srv.FileChooser().ChooseFile()
	if err != nil {
		return "", err
	}
	defer reader.Close()
	if file, ok := reader.(*os.File); ok {
		return file.Name(), nil
	}
	return "", nil
}
