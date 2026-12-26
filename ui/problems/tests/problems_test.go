package tests

import (
	"path/filepath"
	"testing"

	"acribo/lsp/protocol"
	"acribo/ui/problems"
)

func TestCollect(t *testing.T) {
	project := t.TempDir()
	at := func(line uint32, severity protocol.DiagnosticSeverity, message string) protocol.Diagnostic {
		p := protocol.Position{Line: line}
		return protocol.Diagnostic{Range: protocol.Range{Start: p, End: p}, Severity: severity, Message: message}
	}
	file := func(name string, diagnostics ...protocol.Diagnostic) protocol.PublishDiagnosticsParams {
		return protocol.PublishDiagnosticsParams{URI: protocol.URIFromPath(filepath.Join(project, name)), Diagnostics: diagnostics}
	}
	outside := protocol.PublishDiagnosticsParams{URI: protocol.URIFromPath(filepath.Join(filepath.Dir(project), "lib.typ")), Diagnostics: []protocol.Diagnostic{at(0, 0, "no severity")}}

	list := problems.CollectForTest(project, []protocol.PublishDiagnosticsParams{
		file("a.typ", at(1, protocol.SeverityWarning, "warning")),
		file("b.typ", at(9, protocol.SeverityError, "second"), at(0, protocol.SeverityWarning, "third"), at(2, protocol.SeverityError, "first"), at(2, protocol.SeverityError, "first")),
		file("c.typ"),
		outside,
	})
	want := []string{filepath.Join(filepath.Dir(project), "lib.typ") + ":no severity", "b.typ:first", "b.typ:second", "b.typ:third", "a.typ:warning"}
	if len(list) != len(want) {
		t.Fatalf("got %d problems, want %d", len(list), len(want))
	}
	for i, p := range list {
		if got := p.Name + ":" + p.Message; got != want[i] {
			t.Errorf("problem %d is %q, want %q", i, got, want[i])
		}
	}
}
