package formula

import "looz.ws/typstify/i18n"

// PaletteTexts returns the translated names of the structures and the categories of symbols.
// They are translated by variables elsewhere, so gotext finds them only here.
func PaletteTexts() []string {
	return []string{
		i18n.Translate("Fraction"),
		i18n.Translate("Superscript"),
		i18n.Translate("Subscript"),
		i18n.Translate("Subscript and Superscript"),
		i18n.Translate("Square Root"),
		i18n.Translate("Root"),
		i18n.Translate("Parentheses"),
		i18n.Translate("Brackets"),
		i18n.Translate("Braces"),
		i18n.Translate("Absolute Value"),
		i18n.Translate("Norm"),
		i18n.Translate("Sum"),
		i18n.Translate("Product"),
		i18n.Translate("Integral"),
		i18n.Translate("Limit"),
		i18n.Translate("Matrix"),
		i18n.Translate("Vector"),
		i18n.Translate("Cases"),
		i18n.Translate("Binomial"),
		i18n.Translate("Hat"),
		i18n.Translate("Vector Arrow"),
		i18n.Translate("Bar"),
		i18n.Translate("Dot Accent"),
		i18n.Translate("Brace Below"),
		i18n.Translate("Brace Above"),
		i18n.Translate("Blackboard Bold"),
		i18n.Translate("Calligraphic"),
		i18n.Translate("Bold"),
		i18n.Translate("Text"),
		i18n.Translate("Greek"),
		i18n.Translate("Operators"),
		i18n.Translate("Relations"),
		i18n.Translate("Arrows"),
		i18n.Translate("Sets and Logic"),
		i18n.Translate("Big Operators"),
		i18n.Translate("Miscellaneous"),
	}
}
