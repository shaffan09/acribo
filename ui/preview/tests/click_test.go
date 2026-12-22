package tests

import (
	"os/exec"
	"strings"
	"testing"

	"looz.ws/typstify/ui/preview"
)

// The caret is expected at the | in want. The position reported by Tinymist is the ^.
func TestResolveClick(t *testing.T) {
	tests := []struct {
		name  string
		click preview.ClickMessageForTest
		from  string
		want  string
	}{
		{"click", preview.ClickMessageForTest{Type: preview.MessageClickForTest, Shift: 1}, "é ^abc", "é a|bc"},
		{"string", preview.ClickMessageForTest{Type: preview.MessageTextForTest, Text: "Some words", Char: 5}, "one #text(\"Some words\") ^two", "one #text(\"Some |words\") two"},
		{"closest text", preview.ClickMessageForTest{Type: preview.MessageTextForTest, Text: "word"}, "word\n\n\n\n ^x word", "word\n\n\n\n x |word"},
		{"text not found", preview.ClickMessageForTest{Type: preview.MessageTextForTest, Text: "42"}, "a ^b", "a |b"},
		{"link text", preview.ClickMessageForTest{Type: preview.MessageLinkForTest, Href: "https://a.b", Text: "the site", Char: 4}, "visi^t #link(\"https://a.b\")[the site]", "visit #link(\"https://a.b\")[the |site]"},
		{"link before", preview.ClickMessageForTest{Type: preview.MessageLinkForTest, Href: "https://a.b", Text: "site", Char: 1, Backward: true}, "#link(\"https://a.b\")[site] ^end", "#link(\"https://a.b\")[s|ite] end"},
		{"styled link", preview.ClickMessageForTest{Type: preview.MessageLinkForTest, Href: "https://a.b", Text: "x y"}, "visi^t #link(\"https://a.b\")[x *y*]", "visit #link(\"|https://a.b\")[x *y*]"},
		{"plain url", preview.ClickMessageForTest{Type: preview.MessageLinkForTest, Href: "https://a.b", Text: "https://a.b", Char: 8}, "é o^r https://a.b", "é or https://|a.b"},
		{"reference", preview.ClickMessageForTest{Type: preview.MessageLinkForTest, Text: "Section 1", Char: 3}, "mail a@b.c, se^e a@b.c and @intro. Section 1", "mail a@b.c, see a@b.c and |@intro. Section 1"},
		{"internal link", preview.ClickMessageForTest{Type: preview.MessageLinkForTest, Text: "here", Char: 1}, "se^e #link(<intro>)[here]", "see #link(<intro>)[h|ere]"},
		{"footnote", preview.ClickMessageForTest{Type: preview.MessageLinkForTest, Text: "1", Backward: true}, "text#footnote[^Body 1]", "text|#footnote[Body 1]"},
	}

	split := func(s, sep string) (string, int, int) {
		off := strings.Index(s, sep)
		line, col := preview.LinePositionForTest(s, off)
		return s[:off] + s[off+len(sep):], line, col
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source, line, col := split(tt.from, "^")
			_, wantLine, wantCol := split(tt.want, "|")
			gotLine, gotCol := tt.click.ResolveForTest(source, line, col)
			if gotLine != wantLine || gotCol != wantCol {
				t.Fatalf("got %d:%d, want %d:%d", gotLine, gotCol, wantLine, wantCol)
			}
		})
	}
}

func TestResolveOutOfRange(t *testing.T) {
	for _, m := range []preview.ClickMessageForTest{
		{Type: preview.MessageTextForTest, Text: "a", Char: 9},
		{Type: preview.MessageLinkForTest, Backward: true},
		{Type: preview.MessageLinkForTest, Href: "x", Text: "a"},
	} {
		for _, source := range []string{"", "a", "a\nb"} {
			m.ResolveForTest(source, 7, 7)
		}
	}
}

func TestSyncScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	out, err := exec.Command(node, "testdata/sync_test.cjs").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
