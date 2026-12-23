package symbols

import "strings"

// CategoryNamesForTest returns the names of all symbols in the categories and aliases.
func CategoryNamesForTest() []string {
	var names []string
	for _, c := range categories {
		names = append(names, strings.Fields(c.names)...)
	}
	for _, alias := range aliases {
		names = append(names, alias...)
	}
	return names
}
