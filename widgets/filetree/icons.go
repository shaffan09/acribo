package filetree

import (
	"image/color"
	"path/filepath"
	"strings"

	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/widgets"
	"looz.ws/typstify/widgets/icons"
)

var (
	TextFileIcon        = icons.NewSvgIcon(icons.FileText)
	TypeSettingFileIcon = icons.NewSvgIcon(icons.FileType)
	CodeFileIcon        = icons.NewSvgIcon(icons.FileCode)
	ImageFileIcon       = icons.NewSvgIcon(icons.FileImage)
	BinaryFileIcon      = icons.NewSvgIcon(icons.FileBinary)
	FolderIcon          = icons.NewSvgIcon(icons.Folder)
	FolderOpenIcon      = icons.NewSvgIcon(icons.FolderOpen)
	collapsedIcon       = icons.NewSvgIcon(icons.ChevronRight)
	expandedIcon        = icons.NewSvgIcon(icons.ChevronDown)
)

func ChooseFileIcon(name string) *icons.SvgIcon {
	ext := filepath.Ext(name)
	switch ext {
	case ".typ":
		return TypeSettingFileIcon
	case ".png", ".jpg", ".jpeg", ".gif", ".PNG", ".JPG", ".JPEG", ".GIF", ".webp":
		return ImageFileIcon
	case ".js", ".ts", ".py", ".go", ".java", ".rs", ".html", ".css", ".c", ".cpp", ".bib", ".json", ".yaml", ".yml", ".toml", ".csv":
		return CodeFileIcon
	case ".wasm", ".exe", ".bin":
		return BinaryFileIcon
	default:
		return TextFileIcon
	}
}

// FileIconColor returns the color of the icon of a file. The colors have a medium
// brightness, so they are readable on light and dark backgrounds.
func FileIconColor(th *theme.Theme, name string) color.NRGBA {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".typ":
		return color.NRGBA{R: 0x23, G: 0x9d, B: 0xad, A: 0xff} // the color of the Typst logo
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return color.NRGBA{R: 0xc4, G: 0x6b, B: 0xb5, A: 0xff}
	case ".bib":
		return color.NRGBA{R: 0xc9, G: 0x8a, B: 0x2b, A: 0xff}
	case ".pdf":
		return color.NRGBA{R: 0xd9, G: 0x5c, B: 0x4a, A: 0xff}
	default:
		return widgets.MutedColor(th)
	}
}
