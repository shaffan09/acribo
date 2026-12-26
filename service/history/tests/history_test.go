package tests

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"acribo/service/history"
)

type clock struct{ time.Time }

func newStore(t *testing.T) (*history.Store, *clock) {
	t.Helper()
	s := history.NewStore(filepath.Join(t.TempDir(), "history"))
	c := &clock{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	s.SetNowForTest(func() time.Time { return c.Time })
	return s, c
}

func (c *clock) wait(d time.Duration) { c.Time = c.Add(d) }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func contents(t *testing.T, s *history.Store, path string) []string {
	t.Helper()
	versions, err := s.List(path)
	must(t, err)
	var list []string
	for _, v := range versions {
		content, err := s.Content(path, v.ID)
		must(t, err)
		list = append(list, string(content))
	}
	return list
}

func expect(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestVersionsAreKept(t *testing.T) {
	s, c := newStore(t)
	expect(t, contents(t, s, "/a.typ"))
	must(t, s.Add("/a.typ", []byte("one\r\n"), history.Opened))
	must(t, s.Add("/a.typ", []byte("one\r\n"), history.Closed)) // the same
	c.wait(time.Second)
	must(t, s.Add("/a.typ", []byte("two"), history.Closed))
	must(t, s.Add("/b.typ", []byte("other"), history.Opened))
	c.wait(time.Second)
	must(t, s.Add("/a.typ", []byte("one\r\n"), history.Closed)) // an older content again
	expect(t, contents(t, s, "/a.typ"), "one\r\n", "two", "one\r\n")
	expect(t, contents(t, s, "/b.typ"), "other")
	if _, err := s.Content("/a.typ", "missing"); !errors.Is(err, history.ErrNotFound) {
		t.Fatalf("got error %v", err)
	}
}

func TestSaveAddsVersionsFromTimeToTime(t *testing.T) {
	s, c := newStore(t)
	must(t, s.Save("/a.typ", nil, []byte("1")))
	c.wait(history.SaveIntervalForTest / 2)
	must(t, s.Save("/a.typ", []byte("1"), []byte("2")))
	expect(t, contents(t, s, "/a.typ"), "1")
	c.wait(history.SaveIntervalForTest / 2)
	must(t, s.Save("/a.typ", []byte("2"), []byte("3")))
	expect(t, contents(t, s, "/a.typ"), "3", "1")

	// Text which is deleted by mistake can be restored, however short it existed.
	long := strings.Repeat("text ", 100)
	c.wait(time.Second)
	must(t, s.Save("/a.typ", []byte("3"), []byte(long)))
	c.wait(time.Second)
	must(t, s.Save("/a.typ", []byte(long), []byte("")))
	expect(t, contents(t, s, "/a.typ"), long, "3", "1")
}

func TestOldVersionsAreThinnedOut(t *testing.T) {
	s, c := newStore(t)
	for i := range 6 { // every 20 minutes from 12:00 to 13:40
		must(t, s.Add("/a.typ", []byte(strconv.Itoa(i)), history.Edited))
		c.wait(20 * time.Minute)
	}
	versions, _ := s.List("/a.typ")
	must(t, s.SetName("/a.typ", versions[5].ID, "first draft"))
	expect(t, contents(t, s, "/a.typ"), "5", "4", "3", "2", "1", "0")

	c.wait(2 * 24 * time.Hour)
	must(t, s.Clean())
	expect(t, contents(t, s, "/a.typ"), "5", "2", "0") // the last one of each hour, and the named one
	c.wait(7 * 24 * time.Hour)
	must(t, s.Add("/a.typ", []byte("new"), history.Opened))
	expect(t, contents(t, s, "/a.typ"), "new", "5", "0")

	files, err := os.ReadDir(s.FileDirForTest("/a.typ"))
	must(t, err)
	if len(files) != 4 { // the versions and the index
		t.Fatalf("unused contents are not removed: %v", files)
	}
	must(t, s.SetName("/a.typ", versions[5].ID, ""))
	must(t, s.Clean())
	expect(t, contents(t, s, "/a.typ"), "new", "5")
}

func TestSizeIsLimited(t *testing.T) {
	s, c := newStore(t)
	random := rand.New(rand.NewPCG(1, 2))
	noise := func() []byte {
		b := make([]byte, 1000)
		for i := range b {
			b[i] = byte(random.Uint32())
		}
		return b
	}
	must(t, s.AddNamed("/a.typ", noise(), "keep"))
	for range 4 {
		c.wait(time.Minute)
		must(t, s.Add("/a.typ", noise(), history.Edited))
		must(t, s.Add("/b.typ", noise(), history.Edited))
	}
	must(t, s.CleanForTest(4500))
	a, _ := s.List("/a.typ")
	b, _ := s.List("/b.typ")
	if len(a) != 3 || len(b) != 2 || a[2].Name != "keep" {
		t.Fatalf("wrong versions are left: %v, %v", a, b)
	}

	must(t, s.Add("/large.typ", make([]byte, history.MaxFileSizeForTest+1), history.Edited))
	if v, _ := s.List("/large.typ"); len(v) != 0 {
		t.Fatal("a very large file has a version")
	}
	if err := s.AddNamed("/large.typ", make([]byte, history.MaxFileSizeForTest+1), "x"); err == nil {
		t.Fatal("the missing version is not reported")
	}
}

func TestNames(t *testing.T) {
	s, c := newStore(t)
	must(t, s.Add("/a.typ", []byte("one"), history.Edited))
	must(t, s.AddNamed("/a.typ", []byte("one"), "draft")) // names the last one
	c.wait(time.Second)
	must(t, s.AddNamed("/a.typ", []byte("one"), "sent")) // both names are kept
	v, _ := s.List("/a.typ")
	if len(v) != 2 || v[0].Name != "sent" || v[1].Name != "draft" {
		t.Fatalf("got %v", v)
	}
	if err := s.SetName("/a.typ", "missing", "x"); !errors.Is(err, history.ErrNotFound) {
		t.Fatalf("got error %v", err)
	}
}

func TestRename(t *testing.T) {
	s, c := newStore(t)
	must(t, s.Add("/new.typ", []byte("older file"), history.Opened))
	c.wait(time.Second)
	must(t, s.Add("/a.typ", []byte("one"), history.Opened))
	c.wait(time.Second)
	must(t, s.Add("/a.typ", []byte("two"), history.Closed))
	must(t, s.Rename("/a.typ", "/new.typ"))
	must(t, s.Rename("/unknown.typ", "/new.typ"))
	expect(t, contents(t, s, "/new.typ"), "two", "one", "older file")
	expect(t, contents(t, s, "/a.typ"))

	must(t, s.Add("/book/one/1.typ", []byte("1"), history.Opened))
	must(t, s.Add("/book/2.typ", []byte("2"), history.Opened))
	must(t, s.Add("/book2/3.typ", []byte("3"), history.Opened))
	must(t, s.Rename("/book", "/thesis"))
	expect(t, contents(t, s, "/thesis/one/1.typ"), "1")
	expect(t, contents(t, s, "/thesis/2.typ"), "2")
	expect(t, contents(t, s, "/book2/3.typ"), "3")
}

func TestTasksRunInOrder(t *testing.T) {
	s, c := newStore(t)
	for i := range 50 {
		s.Go(func() { c.wait(time.Second) })
		s.AddLater("/a.typ", []byte(strconv.Itoa(i)), history.Edited)
	}
	s.Go(func() { _ = s.Rename("/a.typ", "/b.typ") })
	s.Close()
	if got := contents(t, s, "/b.typ"); len(got) != 50 || got[0] != "49" || got[49] != "0" {
		t.Fatalf("got %q", got)
	}
}

func TestDamagedFiles(t *testing.T) {
	s, _ := newStore(t)
	must(t, s.Add("/a.typ", []byte("one"), history.Opened))
	v, _ := s.List("/a.typ")
	dir := s.FileDirForTest("/a.typ")
	blob := filepath.Join(dir, v[0].Hash+".gz")
	data, err := os.ReadFile(blob)
	must(t, err)
	must(t, os.WriteFile(blob, bytes.Repeat([]byte{1}, len(data)), 0o600))
	if _, err := s.Content("/a.typ", v[0].ID); err == nil {
		t.Fatal("a damaged version is returned")
	}

	must(t, os.WriteFile(filepath.Join(dir, "index.json"), []byte("{"), 0o600))
	must(t, s.Add("/a.typ", []byte("two"), history.Opened))
	expect(t, contents(t, s, "/a.typ"), "two")
	if old, _ := filepath.Glob(dir + ".damaged-*"); len(old) != 1 {
		t.Fatal("the damaged files are not kept")
	}
	must(t, s.Clean())
}

func TestClose(t *testing.T) {
	s, _ := newStore(t)
	s.AddLater("/a.typ", []byte("one"), history.Closed)
	s.Close()
	s.AddLater("/a.typ", []byte("two"), history.Closed)
	expect(t, contents(t, s, "/a.typ"), "one")
}
