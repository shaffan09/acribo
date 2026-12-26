// Package toolchain finds and installs the executables Acribo depends on.
package toolchain

import (
	"path/filepath"
	"runtime"

	"acribo/service/settings"
	"acribo/utils"
)

// ID identifies a component.
type ID string

const (
	Typst    ID = "typst"
	Tinymist ID = "tinymist"
	Harper   ID = "harper"
	Pandoc   ID = "pandoc"
)

// Asset is a file of a release, which contains the executable for a platform.
type Asset struct {
	Name   string
	SHA256 string
	Size   int64 // in bytes
}

// Component is an executable which can be downloaded.
type Component struct {
	ID      ID
	Name    string
	Version string
	// Required components are needed to edit Typst documents.
	Required bool
	// OnDemand components are only offered when they are needed the first time.
	OnDemand bool

	exe     string // name without extension
	baseURL string
	assets  map[string]Asset // by GOOS/GOARCH
}

// The versions which are installed. Update the assets when changing them. Typst has to be the
// version Tinymist is built with. The Linux executables are statically linked.
var components = []Component{
	{
		ID: Typst, Name: "Typst", Version: "0.15.1", Required: true,
		exe: "typst", baseURL: "https://github.com/typst/typst/releases/download/v0.15.1/",
		assets: map[string]Asset{
			"darwin/arm64":  {"typst-aarch64-apple-darwin.tar.xz", "48f62ed034aa3a7978309579ac6ca00045e2ef0da73114e8af27cfd8e74dc05a", 14438168},
			"darwin/amd64":  {"typst-x86_64-apple-darwin.tar.xz", "7f9fdd9584866245de9a79e0add8f9236fae6f40a8a45e2c4771ccc14db4e0fa", 15635600},
			"linux/arm64":   {"typst-aarch64-unknown-linux-musl.tar.xz", "5aa8d74a3d906e60ea12a66ac2f37f8eef1b14cbad7182a745e393a10c23dcee", 16216812},
			"linux/amd64":   {"typst-x86_64-unknown-linux-musl.tar.xz", "a6d077d0a95eed5a2eba715b2dae06be954f624ccbf85758a03f389ded33118c", 17462992},
			"windows/arm64": {"typst-aarch64-pc-windows-msvc.zip", "4ab28e1b71ec3184d38d580ab797f499b6770d952b6b19167be5cea5c2662e14", 21246627},
			"windows/amd64": {"typst-x86_64-pc-windows-msvc.zip", "19ce3551153c2fe7ee9fa2f95208310c8f4d3209fedb699e0333faf8913f6736", 22463684},
		},
	},
	{
		ID: Tinymist, Name: "Tinymist", Version: "0.15.14", Required: true,
		exe: "tinymist", baseURL: "https://github.com/Myriad-Dreamin/tinymist/releases/download/v0.15.14/",
		assets: map[string]Asset{
			"darwin/arm64":  {"tinymist-aarch64-apple-darwin.tar.gz", "2fb28a4d3e31e0e5502cb9243561a94f594bfbd6a3caeed0ead71d2fbbc41669", 30843356},
			"darwin/amd64":  {"tinymist-x86_64-apple-darwin.tar.gz", "d95aa2621b6b4f5493a22cbfa901a4d3cc1ca225d80e511fe263fa184f57e68d", 32358609},
			"linux/arm64":   {"tinymist-aarch64-unknown-linux-musl.tar.gz", "4d0b806547def476391d5a67c0db7ffb52ed1e02e3078ff957981886f3f0e1d9", 32220960},
			"linux/amd64":   {"tinymist-x86_64-unknown-linux-musl.tar.gz", "425ec02e3371a0f5d8368fb27d50e7db17d0c7d7f5f9f98821cc55fd5440c4ea", 33551714},
			"windows/arm64": {"tinymist-aarch64-pc-windows-msvc.zip", "eea7e49a9f1fbfd2026b4da87a097e9d605afa49adf68b694553e15a92f87c41", 28756778},
			"windows/amd64": {"tinymist-x86_64-pc-windows-msvc.zip", "be57e4a5776ebebc231e9562f67454bf65f77633f5c29951e9c4dba9a83a99d1", 30080018},
		},
	},
	{
		ID: Harper, Name: "Harper", Version: "3.4.0",
		exe: "harper-ls", baseURL: "https://github.com/Automattic/harper/releases/download/v3.4.0/",
		assets: map[string]Asset{
			"darwin/arm64":  {"harper-ls-aarch64-apple-darwin.tar.gz", "6ea895b1841801ef93a6fa9bef29c91c287decdd1d5c6b3a073698b2d8d255c1", 16050055},
			"darwin/amd64":  {"harper-ls-x86_64-apple-darwin.tar.gz", "68096a477c85ab4e9ce25b00fcc9b52ed4209d81ca1687e631742e4739421dbc", 16128887},
			"linux/arm64":   {"harper-ls-aarch64-unknown-linux-musl.tar.gz", "923c5b46fa915e6497b3f2d80a7b69cd601b174d0cdb6b62b60e464b4a1f7db0", 16306429},
			"linux/amd64":   {"harper-ls-x86_64-unknown-linux-musl.tar.gz", "0f816851a907ba30ad62af25cc4b262d6a8f3e38a85fa54c371d36b1e895dba9", 16852258},
			"windows/amd64": {"harper-ls-x86_64-pc-windows-msvc.zip", "07b1eed553827cc98483b7fc15da018ee76bd357b977ab04f3c07d9de820ede9", 15837976},
		},
	},
	{
		ID: Pandoc, Name: "Pandoc", Version: "3.15", OnDemand: true,
		exe: "pandoc", baseURL: "https://github.com/jgm/pandoc/releases/download/3.15/",
		assets: map[string]Asset{
			"darwin/arm64":  {"pandoc-3.15-arm64-macOS.zip", "71b87dae3a842e217588afcc2a263562eed7e97c262b15793721d7a687f17903", 46507246},
			"darwin/amd64":  {"pandoc-3.15-x86_64-macOS.zip", "90e0c66d00fb4dd2333c11d26498f57093548a68e58a1d0f5ffe874dd8624ca8", 30539068},
			"linux/arm64":   {"pandoc-3.15-linux-arm64.tar.gz", "715e5137b7594c243c4f5462ebae6d62d9d3f5bfa826f4ae833ade5e40a07052", 41672664},
			"linux/amd64":   {"pandoc-3.15-linux-amd64.tar.gz", "b1b952cf00581713d9141f571b1855bc40fc766061ea97e51bba6f48efa0ddac", 38867415},
			"windows/amd64": {"pandoc-3.15-windows-x86_64.zip", "e2a4ef90759932b574f4e4afcf624b7f8b9b14cbba8744e86266a9096d351247", 46261717},
		},
	},
}

// Components returns all components, the required ones first.
func Components() []Component { return components }

// Get returns a component. The ID has to be one of the constants.
func Get(id ID) Component {
	for _, c := range components {
		if c.ID == id {
			return c
		}
	}
	panic("unknown component: " + string(id))
}

// Asset returns the download for this computer, or false if there is none.
func (c Component) Asset() (Asset, bool) {
	asset, ok := c.assets[runtime.GOOS+"/"+runtime.GOARCH]
	return asset, ok
}

// ExeName returns the file name of the executable.
func (c Component) ExeName() string {
	if runtime.GOOS == "windows" {
		return c.exe + ".exe"
	}
	return c.exe
}

// InstalledPath is where Install puts the executable.
func (c Component) InstalledPath() string {
	return filepath.Join(settings.ConfigRoot(), "bin", string(c.ID), c.Version, c.ExeName())
}

// Find returns the path of the executable, or an empty string if it is not found. It prefers
// the custom path, then the installed one, and then falls back to the folder of the
// application, the working directory and PATH.
func (c Component) Find(customPath string) string {
	return find(customPath, c.InstalledPath(), c.ExeName())
}

func find(customPath, installed, exeName string) string {
	for _, path := range []string{customPath, installed} {
		if path != "" && isRegularFile(path) {
			return path
		}
	}
	builder := utils.CmdBuilder{Path: exeName}
	found, err := builder.Check()
	if err != nil {
		return ""
	}
	return found
}

func isRegularFile(path string) bool {
	exists, isDir := utils.CheckFileExists(path)
	return exists && !isDir
}
