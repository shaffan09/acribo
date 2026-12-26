package problems

import "acribo/lsp/protocol"

// CollectForTest returns the sorted problems. It must not be used by other code than tests.
func CollectForTest(project string, files []protocol.PublishDiagnosticsParams) []*Problem {
	return collect(project, files)
}
