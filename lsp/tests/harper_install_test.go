package tests

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"looz.ws/typstify/lsp"
)

type archiveEntry struct{ name, content string }

func newTarGz(t *testing.T, entries ...archiveEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	// A link with the expected name must be skipped.
	if err := tw.WriteHeader(&tar.Header{Name: lsp.HarperExeNameForTest(), Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(e.content))}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(e.content))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func newZip(t *testing.T, entries ...archiveEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(e.content))
	}
	zw.Close()
	return buf.Bytes()
}

func checksum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestInstallHarper(t *testing.T) {
	exe := lsp.HarperExeNameForTest()
	good := newTarGz(t, archiveEntry{"README", "docs"}, archiveEntry{"../../" + exe, "binary"})
	withoutExe := newTarGz(t, archiveEntry{"README", "docs"})
	zipped := newZip(t, archiveEntry{"docs/README", "docs"}, archiveEntry{exe, "binary"})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mux := http.NewServeMux()
	serve := func(name string, content []byte) {
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) { w.Write(content) })
	}
	serve("good.tar.gz", good)
	serve("empty.tar.gz", withoutExe)
	serve("good.zip", zipped)
	mux.HandleFunc("/truncated.tar.gz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(good)))
		w.Write(good[:len(good)/2])
	})
	mux.HandleFunc("/cancel.tar.gz", func(w http.ResponseWriter, r *http.Request) {
		w.Write(good[:10])
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	for _, tt := range []struct {
		file, sha256 string
		ctx          context.Context
		ok           bool
	}{
		{"good.tar.gz", checksum(good), context.Background(), true},
		{"good.zip", checksum(zipped), context.Background(), true},
		{"good.tar.gz", checksum(zipped), context.Background(), false},
		{"empty.tar.gz", checksum(withoutExe), context.Background(), false},
		{"truncated.tar.gz", checksum(good), context.Background(), false},
		{"missing.tar.gz", checksum(good), context.Background(), false},
		{"cancel.tar.gz", checksum(good), ctx, false},
	} {
		t.Run(tt.file, func(t *testing.T) {
			root := t.TempDir()
			dest := filepath.Join(root, "bin", "harper", "1.0", exe)
			var progress float32
			err := lsp.InstallHarperForTest(tt.ctx, server.Client(), server.URL+"/"+tt.file, tt.file, tt.sha256, dest,
				func(ratio float32) { progress = ratio })
			if (err == nil) != tt.ok {
				t.Fatalf("unexpected error: %v", err)
			}
			t.Log(err)

			if tt.ok {
				content, err := os.ReadFile(dest)
				if err != nil || string(content) != "binary" {
					t.Fatalf("got %q, %v", content, err)
				}
				if info, _ := os.Stat(dest); info.Mode().Perm()&0o100 == 0 {
					t.Fatalf("not executable: %v", info.Mode())
				}
				if progress != 1 {
					t.Fatalf("progress = %v, want 1", progress)
				}
			}

			// Only the executable is left.
			filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() && !(tt.ok && path == dest) {
					t.Errorf("unexpected file: %s", path)
				}
				return nil
			})
		})
	}
}
