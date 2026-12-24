package utils

// LineAt returns the line and the column of an offset. All values start at 0 and are in runes.
func LineAt(text []rune, offset int) (line, col int) {
	for _, r := range text[:min(max(offset, 0), len(text))] {
		if col++; r == '\n' {
			line, col = line+1, 0
		}
	}
	return line, col
}

// OffsetAt returns the offset of a line and a column.
func OffsetAt(text []rune, line, col int) int {
	at := 0
	for ; line > 0 && at < len(text); at++ {
		if text[at] == '\n' {
			line--
		}
	}
	for ; col > 0 && at < len(text) && text[at] != '\n'; col-- {
		at++
	}
	return at
}
