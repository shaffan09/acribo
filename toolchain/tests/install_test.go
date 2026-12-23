package tests

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"acribo/toolchain"
)

// exe is the name of the executable in the archives.
const exe = "tool"

// xzArchive contains tool-1.0/README and tool-1.0/tool, there is no encoder in Go.
const xzArchive = "/Td6WFoAAATm1rRGAgAhARYAAAB0L+Wj4A3/AI1dADob7NgtDUV6GXua/L4ae3TSoq3YKr2Wf6U1/ZT+IT5cKt8UzUFg3gHHBIo0rNgp4lOQvuARoHV6YSRqegSJJhE98sGRirl8/hNfVfN3vUNg9yM1R0SHXv0bDHL7WZz6B2+a7ZB4rYDOICa7H0pxfzYxObfNV2mQSkGjfggGXJRXfKLCjBL2J25b51I5AAAAAABdVRYGFUcB9wABqQGAHAAAZFFDOLHEZ/sCAAAAAARZWg=="

type archiveEntry struct{ name, content string }

func newTarGz(t *testing.T, entries ...archiveEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	// A link with the expected name must be skipped.
	if err := tw.WriteHeader(&tar.Header{Name: exe, Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}); err != nil {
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

func TestInstall(t *testing.T) {
	good := newTarGz(t, archiveEntry{"README", "docs"}, archiveEntry{"../../" + exe, "binary"})
	withoutExe := newTarGz(t, archiveEntry{"README", "docs"})
	zipped := newZip(t, archiveEntry{"docs/README", "docs"}, archiveEntry{exe, "binary"})

	xzipped, err := base64.StdEncoding.DecodeString(xzArchive)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mux := http.NewServeMux()
	serve := func(name string, content []byte) {
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) { w.Write(content) })
	}
	serve("good.tar.gz", good)
	serve("empty.tar.gz", withoutExe)
	serve("good.zip", zipped)
	serve("good.tar.xz", xzipped)
	serve("truncated.tar.xz", xzipped[:len(xzipped)/2])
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
		{"good.tar.xz", checksum(xzipped), context.Background(), true},
		{"truncated.tar.xz", checksum(xzipped[:len(xzipped)/2]), context.Background(), false},
		{"good.tar.gz", checksum(zipped), context.Background(), false},
		{"empty.tar.gz", checksum(withoutExe), context.Background(), false},
		{"truncated.tar.gz", checksum(good), context.Background(), false},
		{"missing.tar.gz", checksum(good), context.Background(), false},
		{"cancel.tar.gz", checksum(good), ctx, false},
	} {
		t.Run(tt.file, func(t *testing.T) {
			root := t.TempDir()
			dest := filepath.Join(root, "bin", "tool", "1.0", exe)
			var progress float32
			err := toolchain.InstallForTest(tt.ctx, server.Client(), server.URL+"/"+tt.file, toolchain.Asset{Name: tt.file, SHA256: tt.sha256}, dest,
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
