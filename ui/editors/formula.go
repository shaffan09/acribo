package editors

import (
	"errors"
	"slices"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/typst/markup"
	"looz.ws/typstify/ui/formula"
)

// editFormula opens the dialog for the formula at the offset. If there is none, a new one is
// inserted there, or replaces the selection.
func (te *TypstEditor) editFormula(offset int) {
	src := []rune(te.srcEditor.Text())
	eq, ok := markup.EquationAt(src, offset)
	var initial formula.Result
	if ok {
		initial = formula.Result{Source: eq.Source(src), Display: eq.Display}
	} else {
		eq = markup.Equation{Start: offset, End: offset}
		if start, end := te.srcEditor.Selection(); start != end && min(start, end) <= offset && offset <= max(start, end) {
			eq.Start, eq.End = min(start, end), max(start, end)
			initial.Source = string(src[eq.Start:eq.End])
		}
	}
	old := slices.Clone(src[eq.Start:eq.End])

	intent := formula.Intent(initial, func(result formula.Result) error {
		// The file may have been reloaded in the meantime.
		current := []rune(te.srcEditor.Text())
		if eq.End > len(current) || !slices.Equal(current[eq.Start:eq.End], old) {
			return errors.New(i18n.Translate("The document was changed by another program."))
		}
		text := ""
		if ok {
			text = eq.Replacement(current, result.Source, result.Display)
		} else {
			text = markup.Equation{}.Replacement(nil, result.Source, result.Display)
		}
		if text == string(old) {
			return nil
		}
		if !ok && te.visualMode {
			if !te.visual.InsertFormula(eq.Start, eq.End, text, result.Display) {
				return errors.New(i18n.Translate("The document is read-only."))
			}
			return nil
		}
		if !te.srcEditor.ApplyEdit(eq.Start, eq.End, text, eq.Start+len([]rune(text))) {
			return errors.New(i18n.Translate("The document is read-only."))
		}
		return nil
	})
	te.srv.RequestSwitch(intent)
}
