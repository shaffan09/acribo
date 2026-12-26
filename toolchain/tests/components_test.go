package tests

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"acribo/toolchain"
)

func TestAssets(t *testing.T) {
	seen := map[string]string{}
	for _, c := range toolchain.Components() {
		for _, platform := range []string{"darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64", "windows/arm64", "windows/amd64"} {
			asset, ok := c.AssetsForTest()[platform]
			if !ok {
				if c.Required {
					t.Errorf("%s has no download for %s", c.Name, platform)
				}
				continue
			}
			if sum, err := hex.DecodeString(asset.SHA256); err != nil || len(sum) != 32 {
				t.Errorf("%s: invalid checksum %q", asset.Name, asset.SHA256)
			}
			if other := seen[asset.SHA256]; other != "" {
				t.Errorf("%s and %s have the same checksum", asset.Name, other)
			}
			seen[asset.SHA256] = asset.Name
			if asset.Size < 1e6 || asset.Size > 64<<20 {
				t.Errorf("%s: unexpected size %d", asset.Name, asset.Size)
			}

			system, arch, _ := strings.Cut(platform, "/")
			parts := map[string]string{"darwin": "apple-darwin.tar", "linux": "linux-musl.tar", "windows": "windows-msvc.zip", "arm64": "aarch64", "amd64": "x86_64"}
			if c.ID == toolchain.Pandoc {
				parts = map[string]string{"darwin": "macOS.zip", "linux": "linux-", "windows": "windows-", "arm64": "arm64", "amd64": "64"}
				if arch == "amd64" && strings.Contains(asset.Name, "arm64") {
					t.Errorf("%s is not for %s", asset.Name, platform)
				}
			}
			if !strings.Contains(asset.Name, parts[system]) || !strings.Contains(asset.Name, parts[arch]) {
				t.Errorf("%s is not for %s", asset.Name, platform)
			}
		}
	}
}

func TestFindPrefersCustomAndInstalled(t *testing.T) {
	dir := t.TempDir()
	newExe := func(name string) string {
		path := filepath.Join(dir, name, "acribo-test-tool.exe")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	custom, installed, inPath := newExe("custom"), newExe("installed"), newExe("path")
	t.Setenv("PATH", filepath.Dir(inPath))
	missing := filepath.Join(dir, "missing")

	for _, tt := range []struct{ name, custom, installed, exe, want string }{
		{"custom", custom, installed, "acribo-test-tool.exe", custom},
		{"installed", "", installed, "acribo-test-tool.exe", installed},
		{"custom is missing", missing, installed, "acribo-test-tool.exe", installed},
		{"custom is a folder", dir, installed, "acribo-test-tool.exe", installed},
		{"PATH", "", missing, "acribo-test-tool.exe", inPath},
		{"nothing", "", missing, "acribo-missing-tool.exe", ""},
	} {
		if got := toolchain.FindForTest(tt.custom, tt.installed, tt.exe); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestInstaller(t *testing.T) {
	type result struct {
		id  toolchain.ID
		err error
	}
	finished := make(chan result, 10)
	calls := make(chan toolchain.ID, 10)
	release := make(chan error)

	in := toolchain.NewInstaller()
	in.OnFinished = func(id toolchain.ID, err error) { finished <- result{id, err} }
	in.SetInstallForTest(func(ctx context.Context, id toolchain.ID, onProgress func(float32)) error {
		onProgress(0.5)
		calls <- id
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-release:
			return err
		}
	})
	wait := func() result {
		t.Helper()
		select {
		case r := <-finished:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("the installation is not finished")
			return result{}
		}
	}

	// It runs only once at a time.
	in.Install(toolchain.Typst)
	in.Install(toolchain.Typst)
	<-calls
	if state := in.State(toolchain.Typst); !state.Running || state.Progress != 0.5 {
		t.Fatalf("got state %+v", state)
	}
	if in.State(toolchain.Tinymist).Running {
		t.Fatal("another component is installed")
	}
	offline := errors.New("offline")
	release <- offline
	if r := wait(); r.id != toolchain.Typst || r.err != offline || len(calls) != 0 {
		t.Fatalf("got %+v, %d more calls", r, len(calls))
	}
	if state := in.State(toolchain.Typst); state.Running || state.Err != offline {
		t.Fatalf("got state %+v", state)
	}

	// The error is gone when it is tried again.
	in.Install(toolchain.Typst)
	<-calls
	if err := in.State(toolchain.Typst).Err; err != nil {
		t.Fatalf("got error %v while running", err)
	}
	release <- nil
	if r := wait(); r.err != nil {
		t.Fatal(r.err)
	}

	// Closing cancels the running ones, which is not reported as an error.
	in.Install(toolchain.Tinymist)
	<-calls
	in.Close()
	if state := in.State(toolchain.Tinymist); state != (toolchain.State{}) || len(finished) != 0 {
		t.Fatalf("got state %+v, %d results", state, len(finished))
	}
}
