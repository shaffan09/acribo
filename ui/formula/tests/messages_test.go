package tests

import (
	"slices"
	"testing"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/ui/formula"
)

// The names in the palette are variables, so gotext can not find missing ones.
func TestPaletteIsTranslated(t *testing.T) {
	texts := formula.PaletteTexts()
	zh, _ := i18n.Get("zh-cn")
	for _, name := range formula.PaletteNamesForTest() {
		if !slices.Contains(texts, name) {
			t.Errorf("%q is missing in PaletteTexts", name)
		}
		if zh.Translate(name) == name {
			t.Errorf("%q is not translated", name)
		}
	}
}
