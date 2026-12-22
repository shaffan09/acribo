package preview

// This file exposes internals to the tests in the tests directory, which can access only
// exported names. The names end with ForTest, and must not be used by other code.

const (
	MessageClickForTest = messageClick
	MessageTextForTest  = messageText
	MessageLinkForTest  = messageLink
)

type ClickMessageForTest = clickMessage

func (m *clickMessage) ResolveForTest(source string, line, col int) (int, int) {
	return m.resolve(source, line, col)
}

func LinePositionForTest(source string, off int) (line, col int) { return linePosition(source, off) }
