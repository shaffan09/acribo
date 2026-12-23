package toolchain

import (
	"context"
	"net/http"
)

// This file exposes internals to the tests in other directories. It must not be used by other
// code.

func InstallForTest(ctx context.Context, client *http.Client, url string, asset Asset, dest string, onProgress func(float32)) error {
	return install(ctx, client, url, asset, dest, onProgress)
}

func FindForTest(customPath, installed, exeName string) string {
	return find(customPath, installed, exeName)
}

// AssetsForTest returns the downloads by GOOS/GOARCH.
func (c Component) AssetsForTest() map[string]Asset { return c.assets }

// SetInstallForTest replaces the function which installs a component.
func (in *Installer) SetInstallForTest(install func(ctx context.Context, id ID, onProgress func(float32)) error) {
	in.install = install
}
