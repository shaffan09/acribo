package palette

import (
	"fmt"
	"slices"

	"github.com/oligo/gioview/misc"
	th "github.com/oligo/gioview/theme"
)

type UIPalette struct {
	th.Palette
	// chroma style name, see https://xyproto.github.io/splash/docs/ for the full list
	CodeColorScheme string
}

var themeMap = map[string]UIPalette{
	"Default Light": {
		Palette: th.Palette{
			Fg:            misc.HexColor(0x2B2D37),
			Bg:            misc.HexColor(0xFFFFFF),
			ContrastFg:    misc.HexColor(0xFFFFFF),
			ContrastBg:    misc.HexColor(0x1D4ED8), // ink blue of the app icon
			Bg2:           misc.HexColor(0xF5F5F8),
			HoverAlpha:    24,
			SelectedAlpha: 44,
		},
		CodeColorScheme: "emacs",
	},

	"Default Dark": {
		Palette: th.Palette{
			Fg:            misc.HexColor(0xC9CCD6),
			Bg:            misc.HexColor(0x1E1F26),
			ContrastFg:    misc.HexColor(0x17181D),
			ContrastBg:    misc.HexColor(0x7FA8FF), // ink blue of the app icon, brightened
			Bg2:           misc.HexColor(0x17181D),
			HoverAlpha:    36,
			SelectedAlpha: 60,
		},
		CodeColorScheme: "doom-one",
	},

	"Solarized Light": {
		Palette: th.Palette{
			Fg:            misc.HexColor(0x657b83),
			Bg:            misc.HexColor(0xfdf6e3),
			ContrastFg:    misc.HexColor(0xfdf6e3),
			ContrastBg:    misc.HexColor(0xCB4B16),
			Bg2:           misc.HexColor(0xeee8d5),
			HoverAlpha:    30,
			SelectedAlpha: 40,
		},
		CodeColorScheme: "solarized-light",
	},

	"Solarized Dark": {
		Palette: th.Palette{
			Fg:            misc.HexColor(0x839496), // Softer foreground
			Bg:            misc.HexColor(0x002b36), // Deep navy
			ContrastFg:    misc.HexColor(0x073642), // Slightly lighter
			ContrastBg:    misc.HexColor(0x268BD2), // Solarized blue for accent
			Bg2:           misc.HexColor(0x073642), // Lighter navy for surfaces
			HoverAlpha:    25,
			SelectedAlpha: 40,
		},
		CodeColorScheme: "solarized-dark",
	},

	// Nord - Nordic frost palette
	"Nord Light": {
		Palette: th.Palette{
			Fg:            misc.HexColor(0x2E3440),
			Bg:            misc.HexColor(0xECEFF4),
			ContrastFg:    misc.HexColor(0xD8DEE9),
			ContrastBg:    misc.HexColor(0x5E81AC),
			Bg2:           misc.HexColor(0xE5E9F0),
			HoverAlpha:    30,
			SelectedAlpha: 50,
		},
		CodeColorScheme: "monokailight",
	},

	"Nord Dark": {
		Palette: th.Palette{
			Fg:            misc.HexColor(0xD8DEE9),
			Bg:            misc.HexColor(0x2E3440),
			ContrastFg:    misc.HexColor(0xECEFF4),
			ContrastBg:    misc.HexColor(0x88C0D0), // Aurora cyan
			Bg2:           misc.HexColor(0x3B4252),
			HoverAlpha:    25,
			SelectedAlpha: 60,
		},
		CodeColorScheme: "nord",
	},

	// Dracula - Vibrant purple/pink
	"Dracula": {
		Palette: th.Palette{
			Fg:            misc.HexColor(0xF8F8F2),
			Bg:            misc.HexColor(0x282A36),
			ContrastFg:    misc.HexColor(0x282A36),
			ContrastBg:    misc.HexColor(0xBD93F9),
			Bg2:           misc.HexColor(0x343746),
			HoverAlpha:    35,
			SelectedAlpha: 55,
		},
		CodeColorScheme: "dracula",
	},

	// Gruvbox - Retro warm palette
	"Gruvbox Light": {
		Palette: th.Palette{
			Fg:            misc.HexColor(0x3C3C3C),
			Bg:            misc.HexColor(0xFBF1C7),
			ContrastFg:    misc.HexColor(0xF9F5D7),
			ContrastBg:    misc.HexColor(0x9D0000),
			Bg2:           misc.HexColor(0xEBDBB2),
			HoverAlpha:    35,
			SelectedAlpha: 55,
		},
		CodeColorScheme: "gruvbox-light",
	},

	"Gruvbox Dark": {
		Palette: th.Palette{
			Fg:            misc.HexColor(0xEBDBB2),
			Bg:            misc.HexColor(0x282828),
			ContrastFg:    misc.HexColor(0x1D2021),
			ContrastBg:    misc.HexColor(0xCC241D),
			Bg2:           misc.HexColor(0x32302F),
			HoverAlpha:    30,
			SelectedAlpha: 45,
		},
		CodeColorScheme: "gruvbox-dark",
	},
}

func ThemeNames() []string {
	var names []string
	for k := range themeMap {
		names = append(names, k)
	}

	slices.SortFunc(names, func(a, b string) int {
		if a == "Default Light" {
			return -1
		}
		if b == "Default Light" {
			return 1
		}

		if a >= b {
			return 1
		} else {
			return -1
		}
	})

	return names
}

func ThemeConfig(themeName string) (UIPalette, error) {
	p, ok := themeMap[themeName]
	if !ok {
		return UIPalette{}, fmt.Errorf("no theme found for name: %s", themeName)
	}

	return p, nil
}
