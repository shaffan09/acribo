package lsp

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
	"runtime"
	"strings"
	"time"

	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/utils"
)

const (
	// HarperVersion is the version of Harper installed by InstallHarper.
	// Update the checksums of harperAssets when changing it.
	HarperVersion = "3.4.0"

	harperReleaseURL = "https://github.com/Automattic/harper/releases/download/v" + HarperVersion + "/"

	// Limits to guard against broken or malicious downloads. The archives are about
	// 16MB, and the executables about 65MB.
	maxHarperArchiveSize = 64 << 20
	maxHarperBinarySize  = 256 << 20
)

// ErrHarperUnsupported is returned if there is no prebuilt executable for the platform.
var ErrHarperUnsupported = errors.New("Harper is not available for this platform")

type harperAsset struct {
	name   string
	sha256 string
}

// harperAssets are the release assets by GOOS/GOARCH. The Linux ones are statically linked.
var harperAssets = map[string]harperAsset{
	"darwin/arm64":  {"harper-ls-aarch64-apple-darwin.tar.gz", "6ea895b1841801ef93a6fa9bef29c91c287decdd1d5c6b3a073698b2d8d255c1"},
	"darwin/amd64":  {"harper-ls-x86_64-apple-darwin.tar.gz", "68096a477c85ab4e9ce25b00fcc9b52ed4209d81ca1687e631742e4739421dbc"},
	"linux/arm64":   {"harper-ls-aarch64-unknown-linux-musl.tar.gz", "923c5b46fa915e6497b3f2d80a7b69cd601b174d0cdb6b62b60e464b4a1f7db0"},
	"linux/amd64":   {"harper-ls-x86_64-unknown-linux-musl.tar.gz", "0f816851a907ba30ad62af25cc4b262d6a8f3e38a85fa54c371d36b1e895dba9"},
	"windows/amd64": {"harper-ls-x86_64-pc-windows-msvc.zip", "07b1eed553827cc98483b7fc15da018ee76bd357b977ab04f3c07d9de820ede9"},
}

func harperExeName() string {
	if runtime.GOOS == "windows" {
		return "harper-ls.exe"
	}
	return "harper-ls"
}

// installedHarperPath is where InstallHarper puts the executable.
func installedHarperPath() string {
	return filepath.Join(settings.ConfigRoot(), "bin", "harper", HarperVersion, harperExeName())
}

func isRegularFile(path string) bool {
	exists, isDir := utils.CheckFileExists(path)
	return exists && !isDir
}

// FindHarper returns the path of the Harper executable, or an empty string if it is not
// found. It prefers the custom path, then the installed one, and then falls back to the
// same places that are searched for Tinymist.
func FindHarper(customPath string) string {
	if customPath != "" && isRegularFile(customPath) {
		return customPath
	}
	if installed := installedHarperPath(); isRegularFile(installed) {
		return installed
	}

	builder := utils.CmdBuilder{Path: harperExeName()}
	found, err := builder.Check()
	if err != nil {
		return ""
	}
	return found
}

func harperCmdBuilder(customPath string) *utils.CmdBuilder {
	found := FindHarper(customPath)
	if found == "" {
		return nil
	}
	return &utils.CmdBuilder{Path: found}
}

// HarperInfo returns the path and the version of the Harper executable in use.
func HarperInfo(ctx context.Context, customPath string) (path string, version string) {
	builder := harperCmdBuilder(customPath)
	if builder == nil {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := builder.Build(ctx, "--version")
	if cmd == nil {
		return "", ""
	}
	out, _ := cmd.Output()
	return builder.Path, strings.TrimSpace(string(out))
}

// CanInstallHarper reports whether InstallHarper supports the platform.
func CanInstallHarper() bool {
	_, ok := harperAssets[runtime.GOOS+"/"+runtime.GOARCH]
	return ok
}

// InstallHarper downloads Harper, verifies it, and installs it to the config directory.
// Nothing is left behind if it fails. onProgress is called with the ratio of the
// downloaded bytes.
func InstallHarper(ctx context.Context, onProgress func(ratio float32)) error {
	asset, ok := harperAssets[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return ErrHarperUnsupported
	}
	return installHarper(ctx, http.DefaultClient, harperReleaseURL+asset.name, asset, installedHarperPath(), onProgress)
}

func installHarper(ctx context.Context, client *http.Client, url string, asset harperAsset, dest string, onProgress func(float32)) error {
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
	if err := downloadVerified(ctx, client, url, asset.sha256, archive, onProgress); err != nil {
		return err
	}

	exe := filepath.Join(tmpDir, "exe")
	exeName := filepath.Base(dest)
	if strings.HasSuffix(asset.name, ".zip") {
		err = extractFromZip(archive, exeName, exe)
	} else {
		err = extractFromTarGz(archive, exeName, exe)
	}
	if err != nil {
		return fmt.Errorf("extract Harper: %w", err)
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
		return fmt.Errorf("download Harper: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download Harper: unexpected status %s", resp.Status)
	}

	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()

	hash := sha256.New()
	progress := &progressWriter{total: resp.ContentLength, onProgress: onProgress}
	written, err := io.Copy(io.MultiWriter(file, hash, progress), io.LimitReader(resp.Body, maxHarperArchiveSize+1))
	if err != nil {
		return fmt.Errorf("download Harper: %w", err)
	}
	if written > maxHarperArchiveSize {
		return errors.New("download Harper: the file is too large")
	}
	if hex.EncodeToString(hash.Sum(nil)) != checksum {
		return errors.New("download Harper: checksum mismatch, the file is corrupted or has been modified")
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

// extractFromTarGz extracts the single file with the name to dest. All other entries,
// and the directories in the archive are ignored.
func extractFromTarGz(archive, name, dest string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()

	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()

	reader := tar.NewReader(gz)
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

	written, err := io.Copy(file, io.LimitReader(src, maxHarperBinarySize+1))
	if err != nil {
		return err
	}
	if written > maxHarperBinarySize {
		return errors.New("the executable is too large")
	}
	return file.Close()
}
