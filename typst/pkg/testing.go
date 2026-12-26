package pkg

// This file exposes internals to the tests. The names end with ForTest, and must not be used by
// other code.

func ParseTemplatesForTest(data []byte, compiler string) ([]TypstPkg, error) {
	return parseTemplates(data, compiler)
}
