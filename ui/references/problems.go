package references

import (
	"strings"

	"acribo/i18n"
	"acribo/typst/bibtex"
)

// Problem explains what is wrong with a reference, or returns an empty string.
func Problem(r bibtex.Reference, duplicate bool) string {
	titles := func(names []string) string {
		list := make([]string, len(names))
		for i, name := range names {
			list[i] = FieldTitle(name)
		}
		return strings.Join(list, ", ")
	}
	switch {
	case duplicate:
		return i18n.Translate("The key is used more than once")
	case len(r.Invalid) > 0:
		return i18n.Translate("Not readable: %s", titles(r.Invalid))
	case len(r.Missing) > 0:
		return i18n.Translate("Missing: %s", titles(r.Missing))
	}
	return ""
}
