package tests

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"acribo/typst/markup"
)

func TestNotes(t *testing.T) {
	src := []rune(`= Title /* @note(Ada B., 2026-12-26): Too *long* */
Text/* @note(2026-01-02): only a date */ and/* @note: nothing */ more. /* no note */
// TODO: a line
#let f(x) = { /* FIXME later */ x } // todo is no keyword
#figure(caption: [A/* @note(A, B, 2026-01-02): in code */])
"` + "`/* TODO: raw */` " + `https://a.b/*TODO https://a.b // TODO
/* TODO: many
lines */
$x$ /* @note(C D): no date */`)
	want := []string{
		"Ada B.|2026-12-26||Too *long*", "|2026-01-02||only a date", "|||nothing", "||TODO|a line", "||FIXME|later",
		"A, B|2026-01-02||in code", "||TODO|", "||TODO|many\nlines", "C D|||no date",
	}
	var got []string
	for _, n := range markup.Notes(src) {
		got = append(got, strings.Join([]string{n.Author, n.Date, n.Keyword, n.Text}, "|"))
		if found, ok := markup.NoteAt(src, n.Start+1); !ok || found != n {
			t.Errorf("the note at %d is %v", n.Start, found)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
	if n := markup.Notes(src)[0]; n.Context != "= Title" {
		t.Errorf("the context is %q", n.Context)
	}
}

// TestNoteSource checks that every text can be read again.
func TestNoteSource(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 6))
	for range 20000 {
		var text strings.Builder
		for range random.IntN(10) {
			text.WriteByte(`*/\ a:(@`[random.IntN(8)])
		}
		note := markup.Note{Author: "A */ (B)", Date: "2026-12-26", Text: strings.Join(strings.Fields(text.String()), " ")}
		source := "x" + note.Source() + "y"
		notes := markup.Notes([]rune(source))
		if len(notes) != 1 || notes[0].Text != note.Text || notes[0].End != len(source)-1 || notes[0].Author != "A B" {
			t.Fatalf("%q is written as %q and read as %+v", note.Text, source, notes)
		}
	}
}

func TestInsertNote(t *testing.T) {
	const n = "/* @note: n */"
	for _, tc := range []struct{ text, want string }{
		{"some «words» here", "some words" + n + " here"},
		{"some «words » here", "some words" + n + "  here"},
		{"some wo|rds here", "some words" + n + " here"},
		{"some |words", "some " + n + "words"},
		{"|= Title\n\nText", "= Title" + n + "\n\nText"},
		{"a\n\n|\n\nb", "a" + n + "\n\n\n\nb"},
		{"*«bold»* text", "*bold" + n + "* text"},
		{"see «https://a.b/c» now", "see " + n + "https://a.b/c now"},
		{"1/|2", "1" + n + "/2"},
		{"«*bold*», text", "*bold" + n + "*, text"},
		{"- «item»\n- b", "- item" + n + "\n- b"},
		{"#figure(table([a«b»]))", "#figure(table([ab" + n + "]))"},
		{"#set text(red)|", "#set text(red)" + n},
		{"a `ra|w` b", ""},
		{"```\nx|\n```", ""},
		{"#image(\"a|b.png\")", ""},
		{"$ x|y $", ""},
		{"$ x $|", ""},
		{"a // com|ment", ""},
		{"|", ""},
		{"/* a| */", ""},
	} {
		start := strings.IndexAny(tc.text, "|«")
		text := strings.NewReplacer("|", "", "«", "").Replace(tc.text)
		end := strings.Index(text, "»")
		if end < 0 {
			end = start
		}
		src := []rune(strings.Replace(text, "»", "", 1))
		c, ok := markup.InsertNote(src, start, end, markup.Note{Text: "n"})
		if !ok {
			if tc.want != "" {
				t.Errorf("%q: it can't be inserted", tc.text)
			}
			continue
		}
		next := c.Apply(src)
		if string(next) != tc.want {
			t.Errorf("%q:\n got %q\nwant %q", tc.text, string(next), tc.want)
		}
		// The text is the same after it is removed.
		added, _ := markup.FindNote(next, n, c.Start)
		if got := string(added.Remove(next).Apply(next)); got != string(src) {
			t.Errorf("%q: it is %q after the note was removed", tc.text, got)
		}
	}
}

func TestRemoveNote(t *testing.T) {
	for src, want := range map[string]string{
		"a // TODO: b\nc":           "a\nc",
		"a\n// TODO: b\nc":          "a\nc",
		"a\n  /* TODO: b */  \n\nc": "a\n\nc",
		"a /* TODO: b */ c":         "a  c",
		"a\n// TODO: b":             "a",
		"// TODO: b":                "",
	} {
		if got := string(markup.Notes([]rune(src))[0].Remove([]rune(src)).Apply([]rune(src))); got != want {
			t.Errorf("%q: got %q, want %q", src, got, want)
		}
	}
}
