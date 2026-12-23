package formula

import (
	"slices"
	"strings"
	"unicode"

	"gioui.org/font"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"
)

// mathFont prefers the fonts which look like the output of Typst. The last one is bundled.
var mathFont = font.Font{Typeface: "New Computer Modern Math, STIX Two Math, Noto Sans Math"}

// codeFont is for source code, which can't be displayed as a formula.
var codeFont = font.Font{Typeface: "Hack, monospace"}

// run is a shaped text. Its size is given by the outlines of the glyphs.
type run struct {
	glyphs                 []text.Glyph
	width, ascent, descent float32
	// left and right are the horizontal ends of the outline.
	left, right float32
}

type runKey struct {
	text string
	size int
	code bool
}

const maxCachedRuns = 4000

// Fonts shapes and caches texts.
type Fonts struct {
	shaper *text.Shaper
	runs   map[runKey]run
}

func (f *Fonts) shape(shaper *text.Shaper, s string, size float32, code bool) run {
	if f.shaper != shaper || len(f.runs) > maxCachedRuns {
		f.shaper, f.runs = shaper, make(map[runKey]run)
	}
	key := runKey{s, int(size * 8), code}
	if r, ok := f.runs[key]; ok {
		return r
	}

	params := text.Parameters{Font: mathFont, PxPerEm: fixed.Int26_6(size * 64), MaxWidth: 1e6, DisableSpaceTrim: true}
	if code {
		params.Font = codeFont
	}
	shaper.LayoutString(params, s)
	var r run
	first := true
	for {
		g, ok := shaper.NextGlyph()
		if !ok {
			break
		}
		if g.Flags&text.FlagParagraphBreak != 0 {
			continue
		}
		r.glyphs = append(r.glyphs, g)
		r.width = max(r.width, px(g.X+g.Advance))
		if g.Bounds.Max.X <= g.Bounds.Min.X {
			continue // a space
		}
		left, right := px(g.X+g.Bounds.Min.X), px(g.X+g.Bounds.Max.X)
		ascent, descent := -px(g.Bounds.Min.Y), px(g.Bounds.Max.Y)
		if first {
			r.left, r.right, r.ascent, r.descent = left, right, ascent, descent
			first = false
			continue
		}
		r.left, r.right = min(r.left, left), max(r.right, right)
		r.ascent, r.descent = max(r.ascent, ascent), max(r.descent, descent)
	}
	f.runs[key] = r
	return r
}

func px(v fixed.Int26_6) float32 { return float32(v) / 64 }

// variant is the alphabet used for letters.
type variant struct {
	alphabet string // the name of a function like bb, or empty for the default
	bold     bool
	upright  bool
}

type alphabet struct {
	upper, lower, digit, greekUpper, greekLower rune
	holes                                       map[rune]rune
}

var alphabets = map[string]alphabet{
	"italic":      {upper: 0x1D434, lower: 0x1D44E, greekUpper: 0x1D6E2, greekLower: 0x1D6FC, holes: map[rune]rune{'h': 'ℎ'}},
	"bold":        {upper: 0x1D400, lower: 0x1D41A, digit: 0x1D7CE, greekUpper: 0x1D6A8, greekLower: 0x1D6C2},
	"bold italic": {upper: 0x1D468, lower: 0x1D482, digit: 0x1D7CE, greekUpper: 0x1D71C, greekLower: 0x1D736},
	"cal": {upper: 0x1D49C, lower: 0x1D4B6, holes: map[rune]rune{
		'B': 'ℬ', 'E': 'ℰ', 'F': 'ℱ', 'H': 'ℋ', 'I': 'ℐ', 'L': 'ℒ', 'M': 'ℳ', 'R': 'ℛ', 'e': 'ℯ', 'g': 'ℊ', 'o': 'ℴ',
	}},
	"bold cal":  {upper: 0x1D4D0, lower: 0x1D4EA},
	"frak":      {upper: 0x1D504, lower: 0x1D51E, holes: map[rune]rune{'C': 'ℭ', 'H': 'ℌ', 'I': 'ℑ', 'R': 'ℜ', 'Z': 'ℨ'}},
	"bold frak": {upper: 0x1D56C, lower: 0x1D586},
	"bb": {upper: 0x1D538, lower: 0x1D552, digit: 0x1D7D8, holes: map[rune]rune{
		'C': 'ℂ', 'H': 'ℍ', 'N': 'ℕ', 'P': 'ℙ', 'Q': 'ℚ', 'R': 'ℝ', 'Z': 'ℤ',
	}},
	"sans":      {upper: 0x1D5A0, lower: 0x1D5BA, digit: 0x1D7E2},
	"bold sans": {upper: 0x1D5D4, lower: 0x1D5EE, digit: 0x1D7EC},
	"mono":      {upper: 0x1D670, lower: 0x1D68A, digit: 0x1D7F6},
}

// greekVariants follow the lowercase letters in all alphabets.
var greekVariants = []rune{'∂', 'ϵ', 'ϑ', 'ϰ', 'ϕ', 'ϱ', 'ϖ'}

// styled returns the character of the alphabet for a letter or a digit.
func (v variant) styled(char string) string {
	runes := []rune(char)
	if len(runes) != 1 {
		return char
	}
	r := runes[0]

	name := v.alphabet
	if name == "scr" {
		name = "cal"
	}
	if name == "" && !v.upright && !unicode.IsDigit(r) && !(r >= 'Α' && r <= 'Ω') && r != '∇' {
		name = "italic"
	}
	if v.bold {
		if _, ok := alphabets["bold "+name]; ok {
			name = "bold " + name
		} else if name == "" {
			name = "bold"
		}
	}
	a, ok := alphabets[name]
	if !ok {
		return char
	}
	if hole, ok := a.holes[r]; ok {
		return string(hole)
	}

	offset := func(start, first rune) string {
		if start == 0 {
			return char
		}
		return string(start + r - first)
	}
	switch {
	case r >= 'A' && r <= 'Z':
		return offset(a.upper, 'A')
	case r >= 'a' && r <= 'z':
		return offset(a.lower, 'a')
	case r >= '0' && r <= '9':
		return offset(a.digit, '0')
	case r >= 'Α' && r <= 'Ω':
		return offset(a.greekUpper, 'Α')
	case r >= 'α' && r <= 'ω':
		return offset(a.greekLower, 'α')
	}
	if i := slices.Index(greekVariants, r); i >= 0 && a.greekLower != 0 {
		return string(a.greekLower + 25 + rune(i))
	}
	return char
}

// class determines the space around a symbol.
type class uint8

const (
	ordinary class = iota
	largeOperator
	binary
	relation
	opening
	closing
	punctuation
)

const (
	binaries = "+−±∓×÷⋅·∗⋆∘∙•∪∩∖∧∨⊕⊖⊗⊘⊙⊚⊛⊎⊓⊔≀⨯⋇†‡∔⨳"
	// relations which are not in one of the blocks of arrows.
	relations = "=<>:≔≕⩴≤≥≠≡≢≈≉≃≅∼∽≁∝≪≫⋘⋙∈∉∋∌⊂⊃⊄⊅⊆⊇⊈⊉⊊⊋≺≻≼≽∣∤∥∦⊥⊢⊣⊨⊧≐≜≝≮≯≰≱≍⟂"
	bigOps    = "∑∏∐∫∬∭∮∯∰⋃⋂⋁⋀⨁⨂⨀⨆⨅⨄⨋⨿⨌"
	integrals = "∫∬∭∮∯∰⨋⨌"
)

func classOf(char string) class {
	r := []rune(char)
	if len(r) == 0 {
		return ordinary
	}
	switch c := r[0]; {
	case strings.ContainsRune(binaries, c):
		return binary
	case strings.ContainsRune(relations, c),
		c >= 0x2190 && c <= 0x21FF, c >= 0x27F0 && c <= 0x27FF, c >= 0x2900 && c <= 0x297F, c >= 0x2B00 && c <= 0x2B4F:
		return relation
	case strings.ContainsRune(bigOps, c):
		return largeOperator
	case strings.ContainsRune("([{⌈⌊⟦⟨", c):
		return opening
	case strings.ContainsRune(")]}⌉⌋⟧⟩", c):
		return closing
	case c == ',' || c == ';':
		return punctuation
	}
	return ordinary
}

// spaceBetween returns the space between two classes in em, for normal and script size.
func spaceBetween(left, right class, script bool) float32 {
	const thin, medium, thick = 3. / 18, 4. / 18, 5. / 18
	switch {
	case left == opening || right == closing || right == punctuation:
		return 0
	case left == punctuation:
		if script {
			return 0
		}
		return thin
	case left == relation && right == relation:
		return 0
	case left == relation || right == relation:
		if script {
			return 0
		}
		return thick
	case left == binary || right == binary:
		if script {
			return 0
		}
		return medium
	case left == largeOperator && right != opening, right == largeOperator:
		return thin
	}
	return 0
}
