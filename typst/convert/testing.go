package convert

// The functions in this file must not be used by other code than tests.

func ArgumentsForTest(from, to string, more ...string) []string { return arguments(from, to, more...) }

func LeftOutForTest(messages string) []string { return leftOut(messages) }

func BrokenLinksForTest(text string) map[string]bool { return brokenLinks([]byte(text)) }

// CaptionWithoutNumberForTest returns the text of a caption without the number at its start.
func CaptionWithoutNumberForTest(words ...string) string {
	list := []any{}
	for i, word := range words {
		if i > 0 {
			list = append(list, newElement("Space", nil))
		}
		list = append(list, text(word))
	}
	blocks := []any{newElement("Plain", list)}
	removeNumber(blocks)
	return plainText(blocks)
}
