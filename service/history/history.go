// Package history keeps older versions of the edited files. They are stored outside of the
// projects, so that they are not part of a Git repository or a synchronized folder.
package history

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	// saveInterval is the time between two versions which are taken while a file is edited.
	saveInterval = 5 * time.Minute
	// maxLoss is the number of bytes which can be removed from a file by one save, before the
	// old content is kept as a version.
	maxLoss = 200
	// maxFileSize limits the size of the files which have versions.
	maxFileSize = 10 << 20
	// maxTotalSize limits the size of all versions which have no name.
	maxTotalSize = 300 << 20

	indexName  = "index.json"
	blobSuffix = ".gz"
)

// ErrNotFound is returned for a version which does not exist, or not anymore.
var ErrNotFound = errors.New("the version does not exist")

// Reason is the occasion for a version.
type Reason string

const (
	Edited  Reason = ""
	Opened  Reason = "opened"
	Closed  Reason = "closed"
	Shrunk  Reason = "shrunk"  // before a large part was removed
	Changed Reason = "changed" // by another program
	Restore Reason = "restore" // before another version was restored
	Replace Reason = "replace" // before text was replaced in the whole project
	Named   Reason = "named"
)

// Version is the content of a file at some time.
type Version struct {
	ID     string    `json:"id"`
	Time   time.Time `json:"time"`
	Hash   string    `json:"hash"`
	Size   int       `json:"size"`
	Reason Reason    `json:"reason,omitempty"`
	// Name is given by the user. Versions with a name are never removed.
	Name string `json:"name,omitempty"`
}

// index is the list of the versions of a file, the oldest one first.
type index struct {
	Path     string    `json:"path"`
	Versions []Version `json:"versions"`
}

// Store keeps the versions in a directory. It can be used by several goroutines.
type Store struct {
	dir string
	now func() time.Time

	mu sync.Mutex
	// revision is raised with every change of a list.
	revision int

	// tasks run one after another in the background.
	taskMu  sync.Mutex
	tasks   []func()
	running bool
	closed  bool
	pending sync.WaitGroup
}

// NewStore returns a store which creates its directory when it is needed.
func NewStore(dir string) *Store { return &Store{dir: dir, now: time.Now} }

// Close waits until all versions are written. Later ones are ignored.
func (s *Store) Close() {
	s.taskMu.Lock()
	s.closed = true
	s.taskMu.Unlock()
	s.pending.Wait()
}

// Revision changes when a version is added, renamed or removed.
func (s *Store) Revision() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revision
}

// Go runs a function in the background, after the ones which were passed before. It is finished
// before the store is closed.
func (s *Store) Go(f func()) {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	if s.closed {
		return
	}
	s.pending.Add(1)
	s.tasks = append(s.tasks, f)
	if !s.running {
		s.running = true
		go s.runTasks()
	}
}

func (s *Store) runTasks() {
	for {
		s.taskMu.Lock()
		if len(s.tasks) == 0 {
			s.running = false
			s.taskMu.Unlock()
			return
		}
		task := s.tasks[0]
		s.tasks = s.tasks[1:]
		s.taskMu.Unlock()
		task()
		s.pending.Done()
	}
}

// AddLater is like Add, but writes the version in the background and logs an error.
func (s *Store) AddLater(path string, content []byte, reason Reason) {
	s.Go(func() {
		if err := s.Add(path, content, reason); err != nil {
			log.Printf("keep a version of %s failed: %v", path, err)
		}
	})
}

// Add keeps the content of a file, unless it is the same as in the last version.
func (s *Store) Add(path string, content []byte, reason Reason) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.add(path, content, reason, "")
	return err
}

// AddNamed keeps the content of a file until its version is removed by RemoveName.
func (s *Store) AddNamed(path string, content []byte, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	added, err := s.add(path, content, Named, name)
	if err == nil && !added {
		return fmt.Errorf("%s is too large", filepath.Base(path))
	}
	return err
}

// Save is called after each save with the content before and after it. It only adds a version
// from time to time, or if a large part of the text was removed.
func (s *Store) Save(path string, old, content []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(old)-len(content) > maxLoss {
		if _, err := s.add(path, old, Shrunk, ""); err != nil {
			return err
		}
	}
	idx, err := s.read(path)
	if err != nil {
		return err
	}
	if n := len(idx.Versions); n > 0 && s.now().Sub(idx.Versions[n-1].Time) < saveInterval {
		return nil
	}
	_, err = s.add(path, content, Edited, "")
	return err
}

func (s *Store) add(path string, content []byte, reason Reason, name string) (bool, error) {
	if len(content) > maxFileSize {
		return false, nil
	}
	idx, err := s.read(path)
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	now := s.now()
	if n := len(idx.Versions); n > 0 && idx.Versions[n-1].Hash == hash {
		last := &idx.Versions[n-1]
		if name == "" || last.Name == name {
			return true, nil
		}
		if last.Name == "" {
			last.Name = name
			return true, s.write(path, idx)
		}
	}

	if err := s.writeBlob(path, hash, content); err != nil {
		return false, err
	}
	id := strconv.FormatInt(now.UnixNano(), 36)
	for slices.ContainsFunc(idx.Versions, func(v Version) bool { return v.ID == id }) {
		id += "_"
	}
	idx.Versions = append(idx.Versions, Version{ID: id, Time: now, Hash: hash, Size: len(content), Reason: reason, Name: name})
	idx.Versions = thin(idx.Versions, now)
	return true, s.write(path, idx)
}

// List returns the versions of a file, the newest one first.
func (s *Store) List(path string) ([]Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.read(path)
	if err != nil {
		return nil, err
	}
	slices.Reverse(idx.Versions)
	return idx.Versions, nil
}

// Content returns the content of a version.
func (s *Store) Content(path, id string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.read(path)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(idx.Versions, func(v Version) bool { return v.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	hash := idx.Versions[i].Hash
	file, err := os.Open(filepath.Join(s.fileDir(path), hash+blobSuffix))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	content, err := io.ReadAll(io.LimitReader(reader, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(content); hex.EncodeToString(sum[:]) != hash {
		return nil, errors.New("the version is damaged")
	}
	return content, nil
}

// SetName changes the name of a version. Without a name it can be removed after some time.
func (s *Store) SetName(path, id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.read(path)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(idx.Versions, func(v Version) bool { return v.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	idx.Versions[i].Name = name
	return s.write(path, idx)
}

// Rename keeps the versions of a file or a folder which was renamed or moved. Versions of an
// older file with the new name are kept too.
func (s *Store) Rename(from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	from, to = cleanPath(from), cleanPath(to)
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var failed error
	for _, entry := range entries {
		idx, err := readIndex(filepath.Join(s.dir, entry.Name(), indexName))
		if err != nil || filepath.Base(s.fileDir(idx.Path)) != entry.Name() {
			continue
		}
		if rel, err := filepath.Rel(from, idx.Path); err == nil && filepath.IsLocal(rel) {
			failed = errors.Join(failed, s.rename(idx.Path, filepath.Join(to, rel)))
		}
	}
	return failed
}

func (s *Store) rename(from, to string) error {
	source, err := s.read(from)
	if err != nil || len(source.Versions) == 0 {
		return err
	}
	target, err := s.read(to)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.fileDir(to), 0o700); err != nil {
		return err
	}
	for _, v := range source.Versions {
		name := v.Hash + blobSuffix
		err := os.Rename(filepath.Join(s.fileDir(from), name), filepath.Join(s.fileDir(to), name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	target.Versions = append(target.Versions, source.Versions...)
	slices.SortStableFunc(target.Versions, func(a, b Version) int { return a.Time.Compare(b.Time) })
	if err := s.write(to, target); err != nil {
		return err
	}
	return os.RemoveAll(s.fileDir(from))
}

// thin removes versions without a name: after a day only the last one of each hour is kept,
// and after a week only the last one of each day.
func thin(versions []Version, now time.Time) []Version {
	bucket := func(v Version) string {
		switch age := now.Sub(v.Time); {
		case age < 24*time.Hour:
			return ""
		case age < 7*24*time.Hour:
			return v.Time.UTC().Format("2006-01-02 15")
		default:
			return v.Time.UTC().Format("2006-01-02")
		}
	}
	kept := make([]Version, 0, len(versions))
	last := ""
	for _, v := range slices.Backward(versions) {
		if v.Name != "" {
			kept = append(kept, v)
			continue
		}
		b := bucket(v)
		if b != "" && b == last {
			continue
		}
		last = b
		kept = append(kept, v)
	}
	slices.Reverse(kept)
	return kept
}

// Clean removes old versions of all files, and the oldest ones without a name if all of them
// together are too large.
func (s *Store) Clean() error { return s.clean(maxTotalSize) }

func (s *Store) clean(limit int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}

	type blob struct {
		path, hash string
		time       time.Time
		size       int64
	}
	var blobs []blob
	total := int64(0)
	var failed error
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		idx, err := readIndex(filepath.Join(s.dir, entry.Name(), indexName))
		if err != nil || idx.Path == "" || filepath.Base(s.fileDir(idx.Path)) != entry.Name() {
			continue // It is not touched, as its content is not known.
		}
		if kept := thin(idx.Versions, s.now()); len(kept) != len(idx.Versions) {
			idx.Versions = kept
			failed = errors.Join(failed, s.write(idx.Path, idx))
		}
		// A blob can be shared by several versions, and is as old as the last one.
		byHash := map[string]blob{}
		named := map[string]bool{}
		for _, v := range idx.Versions {
			info, err := os.Stat(filepath.Join(s.dir, entry.Name(), v.Hash+blobSuffix))
			if err != nil {
				continue
			}
			named[v.Hash] = named[v.Hash] || v.Name != ""
			byHash[v.Hash] = blob{path: idx.Path, hash: v.Hash, time: v.Time, size: info.Size()}
		}
		for hash, b := range byHash {
			if !named[hash] {
				blobs = append(blobs, b)
				total += b.size
			}
		}
	}

	slices.SortFunc(blobs, func(a, b blob) int { return a.time.Compare(b.time) })
	for _, b := range blobs {
		if total <= limit {
			break
		}
		idx, err := s.read(b.path)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		idx.Versions = slices.DeleteFunc(idx.Versions, func(v Version) bool { return v.Hash == b.hash })
		if err := s.write(b.path, idx); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		total -= b.size
	}
	return failed
}

// fileDir returns the directory with the versions of a file.
func (s *Store) fileDir(path string) string {
	sum := sha256.Sum256([]byte(cleanPath(path)))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:16]))
}

func cleanPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

func readIndex(file string) (index, error) {
	var idx index
	data, err := os.ReadFile(file)
	if err != nil {
		return idx, err
	}
	return idx, json.Unmarshal(data, &idx)
}

func (s *Store) read(path string) (index, error) {
	file := filepath.Join(s.fileDir(path), indexName)
	idx, err := readIndex(file)
	switch {
	case err == nil:
		return idx, nil
	case errors.Is(err, fs.ErrNotExist):
		return index{Path: cleanPath(path)}, nil
	}
	var syntax *json.SyntaxError
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &syntax) || errors.As(err, &wrongType) {
		// Start again, but keep the damaged file and its versions.
		dir := filepath.Dir(file)
		log.Printf("the versions of %s can't be read: %v", path, err)
		if err := os.Rename(dir, dir+".damaged-"+strconv.FormatInt(s.now().UnixNano(), 36)); err != nil {
			return index{}, err
		}
		return index{Path: cleanPath(path)}, nil
	}
	return index{}, err
}

// write saves the list, and removes the contents which are not used anymore.
func (s *Store) write(path string, idx index) error {
	dir := s.fileDir(path)
	idx.Path = cleanPath(path)
	data, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, indexName), func(w io.Writer) error { _, err := w.Write(data); return err }); err != nil {
		return err
	}
	s.revision++

	used := map[string]bool{}
	for _, v := range idx.Versions {
		used[v.Hash+blobSuffix] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if name := entry.Name(); filepath.Ext(name) == blobSuffix && !used[name] {
			err = errors.Join(err, os.Remove(filepath.Join(dir, name)))
		}
	}
	return err
}

func (s *Store) writeBlob(path, hash string, content []byte) error {
	file := filepath.Join(s.fileDir(path), hash+blobSuffix)
	if _, err := os.Stat(file); err == nil {
		return nil
	}
	return writeFile(file, func(w io.Writer) error {
		zw := gzip.NewWriter(w)
		_, err := zw.Write(content)
		return errors.Join(err, zw.Close())
	})
}

// writeFile replaces a file in one step, so that it is never incomplete.
func writeFile(path string, write func(w io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := errors.Join(write(tmp), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
