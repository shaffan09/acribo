package service

import (
	"errors"
	"os"
	"path/filepath"
	"unicode/utf8"

	"acribo/i18n"
	"acribo/service/history"
	"acribo/typst/markup"
)

// Document returns the editor of a file, or nil if it is not open.
func (s *ServiceFacade) Document(path string) OpenDocument {
	if s.vm == nil {
		return nil
	}
	for _, v := range s.vm.OpenedViews() {
		if doc, ok := v.(OpenDocument); ok && doc.IsReady() && filepath.Clean(doc.File()) == filepath.Clean(path) {
			return doc
		}
	}
	return nil
}

// OpenTexts returns the texts of all open files by their paths. They may not be saved yet.
func (s *ServiceFacade) OpenTexts() map[string]string {
	texts := map[string]string{}
	if s.vm == nil {
		return texts
	}
	for _, v := range s.vm.OpenedViews() {
		if doc, ok := v.(OpenDocument); ok && doc.IsReady() {
			texts[filepath.Clean(doc.File())] = doc.Text()
		}
	}
	return texts
}

// SaveDocuments returns a function which saves the changes of all open files. It can be called by
// another goroutine.
func (s *ServiceFacade) SaveDocuments() func() error {
	var saves []func() error
	if s.vm != nil {
		for _, v := range s.vm.OpenedViews() {
			if doc, ok := v.(interface{ Save() error }); ok {
				saves = append(saves, doc.Save)
			}
		}
	}
	return func() error {
		var errs []error
		for _, save := range saves {
			errs = append(errs, save())
		}
		return errors.Join(errs...)
	}
}

// ChangeFile changes a file. If it is open in an editor, the change can be undone there.
// Otherwise the old content is kept in the history. With a reason, that is always done. It has
// to be called by the UI goroutine.
func (s *ServiceFacade) ChangeFile(path string, reason history.Reason, change func(src []rune) (markup.Change, bool)) error {
	if doc := s.Document(path); doc != nil {
		text := doc.Text()
		c, ok := change([]rune(text))
		if !ok {
			return errors.New(i18n.Translate("The document can't be changed."))
		}
		if c.Start == c.End && c.Text == "" {
			return nil
		}
		if !doc.CanEdit() {
			return errors.New(i18n.Translate("The document is read-only."))
		}
		if reason != history.Edited {
			if err := s.History().Add(path, []byte(text), reason); err != nil {
				return err
			}
		}
		if !doc.ApplyChange(c) {
			return errors.New(i18n.Translate("The document is read-only."))
		}
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !utf8.Valid(data) {
		return errors.New(i18n.Translate("The document can't be changed."))
	}
	src := []rune(string(data))
	c, ok := change(src)
	if !ok {
		return errors.New(i18n.Translate("The document can't be changed."))
	}
	if c.Start == c.End && c.Text == "" {
		return nil
	}
	if err := s.History().Add(path, data, reason); err != nil {
		return err
	}
	return writeFile(path, []byte(string(c.Apply(src))))
}

// writeFile replaces the content of a file in one step, so that it is never incomplete.
func writeFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Chmod(info.Mode().Perm()), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
