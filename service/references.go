package service

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"acribo/i18n"
	"acribo/service/bus"
	"acribo/typst/bibtex"
	"acribo/typst/markup"
)

// OpenDocument is a file which is open in an editor.
type OpenDocument interface {
	File() string
	Text() string
	// Revision changes with the text.
	Revision() int
	// IsReady reports whether the text can be changed. Tabs which were not shown yet have the
	// text of the file, which is changed instead.
	IsReady() bool
	CanEdit() bool
	// ApplyChange changes the text. It returns false if it is read-only.
	ApplyChange(c markup.Change) bool
}

// References are the references which can be cited in the current document.
type References struct {
	// Document is the file with the list of references, or empty if there is none. Then Files
	// are all bibliographies of the project.
	Document string
	// Style is the value in the document. It is empty for the default style.
	Style string
	Files []ReferenceFile
	// Uses are the citations in the project by their key. They include references to labels.
	Uses map[string][]Use

	labels map[string]bool
	index  map[string][2]int
}

// ReferenceFile is a bibliography.
type ReferenceFile struct {
	Path       string
	References []bibtex.Reference
	// Broken are the offsets of entries which can't be read.
	Broken []int
	Err    error
	// ReadOnly is set for files which are synchronized with a server.
	ReadOnly bool
}

// IsBibTeX reports whether the entries can be edited.
func (f *ReferenceFile) IsBibTeX() bool { return isBibTeX(f.Path) }

// Use is a place with a citation.
type Use struct {
	File       string
	Start, End int
}

// Find returns the reference with a key and its file.
func (r *References) Find(key string) (*bibtex.Reference, *ReferenceFile) {
	at, ok := r.index[key]
	if !ok {
		return nil, nil
	}
	file := &r.Files[at[0]]
	return &file.References[at[1]], file
}

// IsUnknown reports whether a key is neither a reference nor a label.
func (r *References) IsUnknown(key string) bool {
	_, ok := r.index[key]
	return !ok && !r.labels[key]
}

// Unknown returns the keys which are cited, but are missing in the bibliography.
func (r *References) Unknown() []string {
	if r.Document == "" {
		return nil
	}
	var keys []string
	for key := range r.Uses {
		if r.IsUnknown(key) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// IsDuplicate reports whether another entry has the same key, which is an error in Typst.
func (r *References) IsDuplicate(file, entry int) bool {
	return r.index[r.Files[file].References[entry].Key] != [2]int{file, entry}
}

// IsEmpty reports whether there are no references at all.
func (r *References) IsEmpty() bool { return len(r.index) == 0 }

// IsUsed reports whether an entry has the key.
func (r *References) IsUsed(key string) bool {
	_, ok := r.index[key]
	return ok
}

// WritableFile returns the bibliography for new entries, or an empty string.
func (r *References) WritableFile() string {
	for _, f := range r.Files {
		if f.IsBibTeX() && !f.ReadOnly && (f.Err == nil || errors.Is(f.Err, fs.ErrNotExist)) {
			return f.Path
		}
	}
	return ""
}

func isBibTeX(path string) bool { return strings.EqualFold(filepath.Ext(path), ".bib") }

func isTypst(path string) bool { return strings.EqualFold(filepath.Ext(path), ".typ") }

// isRelevant reports whether a file can have references or citations.
func isRelevant(path string) bool {
	return slices.Contains([]string{".typ", ".bib", ".yml", ".yaml"}, strings.ToLower(filepath.Ext(path)))
}

const (
	maxReferenceFile = 16 << 20
	maxProjectFiles  = 20000
	referenceDelay   = 250 * time.Millisecond
)

var labelPattern = regexp.MustCompile(`<([\p{L}\p{N}_][\p{L}\p{N}_:.-]*)>`)

// typstFile is what is needed from a document.
type typstFile struct {
	bibliography    markup.Bibliography
	hasBibliography bool
	citations       []markup.Citation
	labels          []string
}

type cachedFile struct {
	modified time.Time
	size     int64
	typst    *typstFile
	bib      *ReferenceFile
}

// scanRequest is the state of the window which the references depend on.
type scanRequest struct {
	project, active, entry string
	// texts are the unsaved texts of the open files.
	texts   map[string]string
	managed []string
}

// ReferenceService knows the references of the project and their citations. All methods have
// to be called by the UI goroutine.
type ReferenceService struct {
	srv     *ServiceFacade
	current atomic.Pointer[References]
	dirty   atomic.Bool
	running atomic.Bool

	// seen is the state of the last scan.
	project, active, entry string
	revisions              map[string]int
	changedAt              time.Time
	// watched are the files whose changes are reported.
	watched []string
	// lastActive is the last document which was edited.
	lastActive string

	// cache is only used by the running scan.
	cache map[string]cachedFile
}

func newReferenceService(srv *ServiceFacade) *ReferenceService {
	r := &ReferenceService{srv: srv, cache: map[string]cachedFile{}}
	r.current.Store(&References{})
	srv.eventbus.Subscribe(r, "references.onFileChanged", bus.TopicWorkspaceFileChanged, func(topic string, data any) {
		if evt, ok := data.(bus.FileChangedEvent); ok && isRelevant(evt.Path) {
			r.Refresh()
		}
	})
	return r
}

// Get returns the current references. The result is never changed.
func (r *ReferenceService) Get() *References { return r.current.Load() }

// Refresh reads the files again.
func (r *ReferenceService) Refresh() {
	r.dirty.Store(true)
	if r.srv.vm != nil {
		r.srv.RefreshWindow()
	}
}

func (r *ReferenceService) documents() []OpenDocument {
	if r.srv.vm == nil {
		return nil
	}
	var list []OpenDocument
	for _, v := range r.srv.vm.OpenedViews() {
		if doc, ok := v.(OpenDocument); ok && isRelevant(doc.File()) && doc.IsReady() {
			list = append(list, doc)
		}
	}
	return list
}

func (r *ReferenceService) document(file string) OpenDocument {
	for _, doc := range r.documents() {
		if filepath.Clean(doc.File()) == filepath.Clean(file) {
			return doc
		}
	}
	return nil
}

// ActiveDocument returns the Typst document which is edited, or was edited last.
func (r *ReferenceService) ActiveDocument() string {
	if r.srv.vm == nil {
		return ""
	}
	if doc, ok := r.srv.vm.CurrentView().(OpenDocument); ok && isTypst(doc.File()) {
		r.lastActive = filepath.Clean(doc.File())
	} else if r.lastActive != "" && r.document(r.lastActive) == nil {
		r.lastActive = ""
	}
	return r.lastActive
}

// Update starts to read the references in the background if something has changed. It is called
// in every frame, and returns the time of the next call which is needed, or zero.
func (r *ReferenceService) Update(now time.Time) time.Time {
	project, active, entry := r.srv.CurrentProjectDir(), r.ActiveDocument(), r.srv.EntryFile()
	revisions := map[string]int{}
	documents := r.documents()
	for _, doc := range documents {
		revisions[filepath.Clean(doc.File())] = doc.Revision()
	}
	switched := project != r.project || active != r.active || entry != r.entry || len(revisions) != len(r.revisions)
	if !switched && !r.dirty.Load() && maps.Equal(revisions, r.revisions) {
		r.changedAt = time.Time{}
		return time.Time{}
	}
	if !switched {
		// Wait until there is a pause while typing.
		if r.changedAt.IsZero() {
			r.changedAt = now
		}
		if next := r.changedAt.Add(referenceDelay); now.Before(next) {
			return next
		}
	}
	if r.running.Swap(true) {
		return time.Time{} // There is another frame when it is finished.
	}
	r.dirty.Store(false)
	if project != r.project {
		r.current.Store(&References{})
	}
	r.project, r.active, r.entry, r.revisions, r.changedAt = project, active, entry, revisions, time.Time{}

	request := scanRequest{project: project, active: active, entry: entry, texts: map[string]string{}}
	for _, doc := range documents {
		request.texts[filepath.Clean(doc.File())] = doc.Text()
	}
	request.managed = r.synced()
	go func() {
		result := r.scan(request)
		r.current.Store(result)
		r.running.Store(false)
		r.srv.RefreshWindow()
	}()
	return time.Time{}
}

// synced returns the files which are synchronized with a server.
func (r *ReferenceService) synced() []string {
	bibliography := r.srv.Bibliography()
	if bibliography == nil {
		return nil
	}
	var files []string
	for _, m := range bibliography.LoadBibliographies() {
		files = append(files, filepath.Join(r.project, m.File))
	}
	return files
}

// IsSynced reports whether a file is synchronized with a server, which replaces all changes.
func (r *ReferenceService) IsSynced(path string) bool {
	return slices.Contains(r.synced(), filepath.Clean(path))
}

// Watch reloads the references if one of their files is changed by another program. It has to
// be called after Update.
func (r *ReferenceService) Watch() {
	workspace := r.srv.Workspace()
	isUsed := func(path string) bool {
		return slices.ContainsFunc(r.Get().Files, func(f ReferenceFile) bool { return f.Path == path })
	}
	r.watched = slices.DeleteFunc(r.watched, func(path string) bool {
		if isUsed(path) {
			return false
		}
		_ = workspace.UnwatchFile(path)
		return true
	})
	for _, f := range r.Get().Files {
		if !slices.Contains(r.watched, f.Path) && workspace.WatchFile(f.Path) == nil {
			r.watched = append(r.watched, f.Path)
		}
	}
}

// projectFiles returns the documents and the bibliographies of a project.
func projectFiles(ctx context.Context, root string) (typ, bib []string) {
	count := 0
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if count++; count > maxProjectFiles || ctx.Err() != nil {
			return filepath.SkipAll
		}
		name := entry.Name()
		if path != root && strings.HasPrefix(name, ".") || entry.IsDir() && slices.Contains([]string{"node_modules", "target", "vendor", "__pycache__"}, name) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case entry.IsDir():
		case isTypst(name):
			typ = append(typ, path)
		case isBibTeX(name):
			bib = append(bib, path)
		}
		return nil
	})
	depth := func(path string) int { return strings.Count(path, string(filepath.Separator)) }
	slices.SortStableFunc(typ, func(a, b string) int { return depth(a) - depth(b) })
	return typ, bib
}

// ResolvePath returns the location of a file which is used in a document. A path with a slash
// at its start is relative to the project.
func ResolvePath(project, document, path string) string {
	if rooted, ok := strings.CutPrefix(path, "/"); ok {
		return filepath.Join(project, filepath.FromSlash(rooted))
	}
	return filepath.Join(filepath.Dir(document), filepath.FromSlash(path))
}

// scan reads all files. Unchanged ones are taken from the cache.
func (r *ReferenceService) scan(request scanRequest) *References {
	var typ, bib []string
	if request.project != "" {
		typ, bib = projectFiles(context.Background(), request.project)
	}
	if request.active != "" && !slices.Contains(typ, request.active) {
		typ = append(typ, request.active)
	}

	result := &References{Uses: map[string][]Use{}, labels: map[string]bool{}, index: map[string][2]int{}}
	cache := map[string]cachedFile{}
	documents := map[string]*typstFile{}
	for _, path := range typ {
		c, err := r.read(path, request.texts, func(src []rune) cachedFile { return cachedFile{typst: parseTypst(src)} })
		if err != nil {
			continue
		}
		cache[path] = c
		documents[path] = c.typst
		for _, citation := range c.typst.citations {
			result.Uses[citation.Key] = append(result.Uses[citation.Key], Use{path, citation.Start, citation.End})
		}
		for _, label := range c.typst.labels {
			result.labels[label] = true
		}
	}

	for _, path := range slices.Concat([]string{request.active, request.entry}, typ) {
		if doc := documents[path]; doc != nil && doc.hasBibliography {
			result.Document, result.Style = path, doc.bibliography.Style
			bib = nil
			for _, name := range doc.bibliography.Paths {
				bib = append(bib, ResolvePath(request.project, path, name))
			}
			break
		}
	}
	for _, path := range bib {
		c, err := r.read(path, request.texts, func(src []rune) cachedFile { return cachedFile{bib: parseBibliography(path, src)} })
		file := ReferenceFile{Path: path, Err: err}
		if err == nil {
			cache[path] = c
			file = *c.bib
		}
		file.ReadOnly = slices.Contains(request.managed, path)
		for i, reference := range file.References {
			if _, ok := result.index[reference.Key]; !ok {
				result.index[reference.Key] = [2]int{len(result.Files), i}
			}
		}
		result.Files = append(result.Files, file)
	}
	r.cache = cache
	return result
}

func (r *ReferenceService) read(path string, texts map[string]string, parse func(src []rune) cachedFile) (cachedFile, error) {
	if text, ok := texts[path]; ok {
		return parse([]rune(text)), nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return cachedFile{}, err
	}
	if info.Size() > maxReferenceFile || !info.Mode().IsRegular() {
		return cachedFile{}, errors.New(i18n.Translate("The file is too large."))
	}
	if c, ok := r.cache[path]; ok && c.size == info.Size() && c.modified.Equal(info.ModTime()) {
		return c, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cachedFile{}, err
	}
	c := parse([]rune(string(data)))
	c.modified, c.size = info.ModTime(), info.Size()
	return c, nil
}

func parseTypst(src []rune) *typstFile {
	f := &typstFile{citations: markup.Citations(src)}
	f.bibliography, f.hasBibliography = markup.FindBibliography(src)
	text := string(src)
	for _, m := range labelPattern.FindAllStringSubmatchIndex(text, -1) {
		// Uses like #cite(<name>) don't define it.
		if m[0] == 0 || text[m[0]-1] != '(' {
			f.labels = append(f.labels, text[m[2]:m[3]])
		}
	}
	return f
}

func parseBibliography(path string, src []rune) *ReferenceFile {
	f := &ReferenceFile{Path: path}
	if isBibTeX(path) {
		file := bibtex.Parse(src)
		f.References, f.Broken = file.References(), file.Broken
		return f
	}
	f.References, f.Err = bibtex.ParseHayagriva(src)
	return f
}

// Change changes a file. If it is open in an editor, the change can be undone there.
func (r *ReferenceService) Change(path string, change func(src []rune) (markup.Change, bool)) error {
	defer r.Refresh()
	if doc := r.document(path); doc != nil {
		c, ok := change([]rune(doc.Text()))
		if !ok {
			return errors.New(i18n.Translate("The document can't be changed."))
		}
		if c.Start == c.End && c.Text == "" {
			return nil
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

// SetStyle changes the style of the citations.
func (r *ReferenceService) SetStyle(style string) error {
	document := r.Get().Document
	if document == "" {
		return r.ensureBibliography(r.Get().WritableFile(), style)
	}
	return r.Change(document, func(src []rune) (markup.Change, bool) { return markup.SetBibliographyStyle(src, style) })
}

// StylePath returns the path of a file with a style, relative to the document. A file from
// another folder is copied into the project, as Typst can't read it there.
func (r *ReferenceService) StylePath(file string) (string, error) {
	document := cmp.Or(r.Get().Document, r.target())
	if document == "" {
		return "", errors.New(i18n.Translate("Open a Typst document first."))
	}
	if path, err := r.relative(document, file); err == nil && r.srv.CurrentProjectDir() != "" {
		return path, nil
	}
	info, err := os.Stat(file)
	if err != nil {
		return "", err
	}
	if info.Size() > maxReferenceFile || !info.Mode().IsRegular() {
		return "", errors.New(i18n.Translate("The file is too large."))
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	target := filepath.Join(filepath.Dir(document), filepath.Base(file))
	if old, err := os.ReadFile(target); err == nil {
		if !bytes.Equal(old, data) {
			return "", errors.New(i18n.Translate("The project has another file with the name %s.", filepath.Base(file)))
		}
	} else if err := os.WriteFile(target, data, 0o644); err != nil {
		return "", err
	}
	return r.relative(document, target)
}

// StyleArgument returns the style for an example which is rendered in the folder root. This is
// only needed for files.
func (r *ReferenceService) StyleArgument() (style, root string) {
	refs, project := r.Get(), r.srv.CurrentProjectDir()
	if !strings.EqualFold(filepath.Ext(refs.Style), ".csl") {
		return refs.Style, ""
	}
	root = cmp.Or(project, filepath.Dir(refs.Document))
	path, err := filepath.Rel(root, ResolvePath(project, refs.Document, refs.Style))
	if err != nil || !filepath.IsLocal(path) {
		return "", ""
	}
	return "/" + filepath.ToSlash(path), root
}

func (r *ReferenceService) relative(document, file string) (string, error) {
	if project := r.srv.CurrentProjectDir(); project != "" {
		if inProject, err := filepath.Rel(project, file); err != nil || !filepath.IsLocal(inProject) {
			return "", errors.New(i18n.Translate("The file has to be in the folder of the project."))
		}
	}
	path, err := filepath.Rel(filepath.Dir(document), file)
	return filepath.ToSlash(path), err
}

// target returns the document for a new list of references.
func (r *ReferenceService) target() string {
	if entry := r.srv.EntryFile(); entry != "" {
		return filepath.Clean(entry)
	}
	return r.ActiveDocument()
}

// EnsureBibliography adds the list of references to the document if it is missing.
func (r *ReferenceService) EnsureBibliography() error {
	if r.Get().Document != "" {
		return nil
	}
	return r.ensureBibliography(r.Get().WritableFile(), "")
}

func (r *ReferenceService) ensureBibliography(file, style string) error {
	target := r.target()
	if target == "" {
		return errors.New(i18n.Translate("Open a Typst document first."))
	}
	if file == "" {
		if files := r.Get().Files; len(files) > 0 {
			file = files[0].Path
		} else {
			var err error
			if file, err = createBibliography(filepath.Dir(target)); err != nil {
				return err
			}
		}
	}
	path, err := r.relative(target, file)
	if err != nil {
		return err
	}
	return r.Change(target, func(src []rune) (markup.Change, bool) {
		if _, ok := markup.FindBibliography(src); ok {
			return markup.Change{}, true // It was added in the meantime.
		}
		return markup.InsertBibliography(src, path, style), true
	})
}

// createBibliography creates references.bib, unless it exists.
func createBibliography(dir string) (string, error) {
	path := filepath.Join(dir, "references.bib")
	return path, createFile(path)
}

func createFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

// Add adds the source code of entries to the bibliography of the document, which is created if
// it is missing. It returns the file.
func (r *ReferenceService) Add(source string) (string, error) {
	refs := r.Get()
	file := refs.WritableFile()
	if file != "" {
		if err := createFile(file); err != nil {
			return "", err
		}
	} else {
		dir := r.srv.CurrentProjectDir()
		if document := cmp.Or(refs.Document, r.target()); document != "" {
			dir = filepath.Dir(document)
		}
		if dir == "" {
			return "", errors.New(i18n.Translate("Open a project first."))
		}
		var err error
		if file, err = createBibliography(dir); err != nil {
			return "", err
		}
		if refs.Document != "" {
			if err := r.addFile(refs.Document, file); err != nil {
				return "", err
			}
		}
	}
	return file, r.Change(file, func(src []rune) (markup.Change, bool) {
		return markup.Change(bibtex.Parse(src).Add(source)), true
	})
}

// addFile adds a bibliography to the list of references of a document.
func (r *ReferenceService) addFile(document, file string) error {
	path, err := r.relative(document, file)
	if err != nil {
		return err
	}
	return r.Change(document, func(src []rune) (markup.Change, bool) {
		c, _ := markup.AddBibliographyFile(src, path)
		return c, true
	})
}

// Rename changes the key of an entry, and of all its citations in the project.
func (r *ReferenceService) Rename(file, old, key string) error {
	if !bibtex.IsValidKey(key) {
		return errors.New(i18n.Translate("The key must not contain spaces or special characters."))
	}
	refs := r.Get()
	if refs.IsUsed(key) {
		return errors.New(i18n.Translate("Another reference has this key."))
	}
	var files []string
	for _, use := range refs.Uses[old] {
		if !slices.Contains(files, use.File) {
			files = append(files, use.File)
		}
	}
	// Nothing is changed if this is not possible everywhere.
	for _, path := range append([]string{file}, files...) {
		if doc := r.document(path); doc != nil && !doc.CanEdit() {
			return errors.New(i18n.Translate("%s is read-only.", filepath.Base(path)))
		}
	}
	err := r.Change(file, func(src []rune) (markup.Change, bool) {
		f := bibtex.Parse(src)
		entry := f.Find(old)
		if entry < 0 {
			return markup.Change{}, false
		}
		edit, ok := f.SetKey(entry, key)
		return markup.Change(edit), ok
	})
	if err != nil {
		return err
	}
	for _, path := range files {
		err = errors.Join(err, r.Change(path, func(src []rune) (markup.Change, bool) {
			c, _ := markup.RenameCitations(src, old, key)
			return c, true
		}))
	}
	return err
}
