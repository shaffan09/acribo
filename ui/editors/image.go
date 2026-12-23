package editors

import (
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"looz.ws/typstify/ui/dialog"
)

var imageExtensions = []string{".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".pdf"}

// resolvePath returns the location of a file which is used in the document. A path with a
// slash at its start is relative to the project.
func (te *TypstEditor) resolvePath(name string) string {
	if rooted, ok := strings.CutPrefix(name, "/"); ok {
		return filepath.Join(te.srv.CurrentProjectDir(), filepath.FromSlash(rooted))
	}
	return filepath.Join(filepath.Dir(te.targetFile), filepath.FromSlash(name))
}

// chooseImage lets the user select an image. Typst can only use files in the project, so
// others are copied next to the document.
func (te *TypstEditor) chooseImage(insert func(path string)) {
	dir := filepath.Dir(te.targetFile)
	go func() {
		file, err := dialog.ChooseOpenPath(te.srv, dir)
		if err != nil || file == "" {
			return
		}
		name, err := ImportImage(te.srv.CurrentProjectDir(), dir, file)
		if err != nil {
			log.Println("insert image failed: ", err)
			return
		}
		insert(name)
	}()
}

// ImportImage returns the path of an image relative to the folder dir of a document. It is
// copied to the folder if it is outside of the project.
func ImportImage(project, dir, file string) (string, error) {
	if !slices.Contains(imageExtensions, strings.ToLower(filepath.Ext(file))) {
		return "", &os.PathError{Op: "insert image", Path: file, Err: os.ErrInvalid}
	}
	if inProject, err := filepath.Rel(project, file); err == nil && filepath.IsLocal(inProject) {
		relative, err := filepath.Rel(dir, file)
		return filepath.ToSlash(relative), err
	}

	src, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer src.Close()
	ext := filepath.Ext(file)
	base := strings.TrimSuffix(filepath.Base(file), ext)
	name := base + ext
	var dst *os.File
	for i := 2; ; i++ {
		// An existing file is never replaced.
		if dst, err = os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644); err == nil {
			break
		}
		if !os.IsExist(err) {
			return "", err
		}
		name = base + "-" + strconv.Itoa(i) + ext
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(dst.Name())
		return "", err
	}
	return path.Clean(name), dst.Close()
}
