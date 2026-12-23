package tests

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/typst/pkg"
)

// The application must start if the folder of the package cache is missing.
func TestMissingCacheDir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(t.TempDir(), "custom", "packages")

	for _, test := range []struct {
		name, configured string
		wantDefault      bool
	}{
		{"default", "", true},
		{"custom", custom, false},
		{"not available", filepath.Join(file, "packages"), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
			t.Setenv("LocalAppData", home)

			pkg.NewTypstPkgService(&settings.TypstSettings{PackageCacheDir: test.configured}, &settings.TpixSettings{}, io.Discard)

			want := test.configured
			if test.wantDefault {
				want = pkg.DefaultCacheDir()
			}
			if stat, err := os.Stat(want); err != nil || !stat.IsDir() {
				t.Errorf("%s was not created: %v", want, err)
			}
			if _, err := os.Stat(pkg.DefaultCacheDir()); !test.wantDefault && err == nil {
				t.Error("the default folder was created too")
			}
		})
	}
}
