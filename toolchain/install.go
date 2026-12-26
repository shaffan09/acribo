package toolchain

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/xi2/xz"
)

// Limits to guard against broken or malicious downloads. The archives are up to 47MB, and the
// executables up to 251MB, which is Pandoc for Windows.
const (
	maxArchiveSize = 64 << 20
	maxBinarySize  = 256 << 20
)

// ErrUnsupported is returned if there is no prebuilt executable for the platform.
var ErrUnsupported = errors.New("not available for this platform")

// Install downloads the component, verifies it, and installs it to the config directory.
// Nothing is left behind if it fails. onProgress is called with the ratio of the downloaded
// bytes.
func (c Component) Install(ctx context.Context, onProgress func(ratio float32)) error {
	asset, ok := c.Asset()
	if !ok {
		return fmt.Errorf("%s: %w", c.Name, ErrUnsupported)
	}
	if err := install(ctx, http.DefaultClient, c.baseURL+asset.Name, asset, c.InstalledPath(), onProgress); err != nil {
		return fmt.Errorf("install %s: %w", c.Name, err)
	}
	return nil
}

func install(ctx context.Context, client *http.Client, url string, asset Asset, dest string, onProgress func(float32)) error {
	destDir := filepath.Dir(dest)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	// Use the same file system as the destination, so the result can be moved atomically.
	tmpDir, err := os.MkdirTemp(filepath.Dir(destDir), ".install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	archive := filepath.Join(tmpDir, "archive")
	if err := downloadVerified(ctx, client, url, asset.SHA256, archive, onProgress); err != nil {
		return err
	}

	exe := filepath.Join(tmpDir, "exe")
	exeName := filepath.Base(dest)
	if strings.HasSuffix(asset.Name, ".zip") {
		err = extractFromZip(archive, exeName, exe)
	} else {
		err = extractFromTar(archive, exeName, exe, decompressor(asset.Name))
	}
	if err != nil {
		return fmt.Errorf("extract: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(exe, dest)
}

func downloadVerified(ctx context.Context, client *http.Client, url, checksum, dest string, onProgress func(float32)) error {
	// The timeout is for the whole download, slow connections need some time.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: unexpected status %s", resp.Status)
	}

	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()

	hash := sha256.New()
	progress := &progressWriter{total: resp.ContentLength, onProgress: onProgress}
	written, err := io.Copy(io.MultiWriter(file, hash, progress), io.LimitReader(resp.Body, maxArchiveSize+1))
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	if written > maxArchiveSize {
		return errors.New("download: the file is too large")
	}
	if hex.EncodeToString(hash.Sum(nil)) != checksum {
		return errors.New("download: checksum mismatch, the file is corrupted or has been modified")
	}
	return file.Close()
}

type progressWriter struct {
	total, written int64
	onProgress     func(float32)
	lastPercent    int64
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.written += int64(len(b))
	if p.onProgress != nil && p.total > 0 {
		if percent := p.written * 100 / p.total; percent != p.lastPercent {
			p.lastPercent = percent
			p.onProgress(min(float32(p.written)/float32(p.total), 1))
		}
	}
	return len(b), nil
}

func decompressor(name string) func(io.Reader) (io.Reader, error) {
	if strings.HasSuffix(name, ".xz") {
		return func(r io.Reader) (io.Reader, error) { return xz.NewReader(r, 0) }
	}
	return func(r io.Reader) (io.Reader, error) { return gzip.NewReader(r) }
}

// extractFromTar extracts the single file with the name to dest. All other entries,
// and the directories in the archive are ignored.
func extractFromTar(archive, name, dest string, decompress func(io.Reader) (io.Reader, error)) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()

	content, err := decompress(file)
	if err != nil {
		return err
	}
	reader := tar.NewReader(content)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return fmt.Errorf("%s not found in the archive", name)
		}
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeReg && path.Base(header.Name) == name {
			return writeExecutable(dest, reader)
		}
	}
}

func extractFromZip(archive, name, dest string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()

	for _, entry := range reader.File {
		if !entry.Mode().IsRegular() || path.Base(entry.Name) != name {
			continue
		}
		content, err := entry.Open()
		if err != nil {
			return err
		}
		defer content.Close()
		return writeExecutable(dest, content)
	}
	return fmt.Errorf("%s not found in the archive", name)
}

func writeExecutable(dest string, src io.Reader) error {
	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer file.Close()

	written, err := io.Copy(file, io.LimitReader(src, maxBinarySize+1))
	if err != nil {
		return err
	}
	if written > maxBinarySize {
		return errors.New("the executable is too large")
	}
	return file.Close()
}
