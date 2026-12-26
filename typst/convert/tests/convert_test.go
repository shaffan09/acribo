package tests

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/bmp"

	"acribo/toolchain"
	"acribo/typst"
	"acribo/typst/convert"
)

func TestArguments(t *testing.T) {
	got := convert.ArgumentsForTest("docx", "json", "--extract-media=a b")
	want := []string{"--sandbox", "--from=docx", "--to=json", "--wrap=none", "--extract-media=a b"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLeftOut(t *testing.T) {
	messages := `warning: html export is under active development and incomplete
warning: page set rule was ignored during HTML export
warning: layout was ignored during HTML export
  ┌─ a.typ:1:1
warning: v was ignored during HTML export
warning: layout was ignored during HTML export
warning: curve was ignored during HTML export
`
	if got := convert.LeftOutForTest(messages); !slices.Equal(got, []string{"layout", "curve"}) {
		t.Errorf("got %q", got)
	}
}

func TestBrokenLinks(t *testing.T) {
	got := convert.BrokenLinksForTest("= A\n<a:b.c>\n#link(<a:b.c>)[x] #link(<gone>)[y] #link(label(\"b c\"))[z] #link(label(\"d e\"))[z] #figure[] #label(\"d e\")")
	if len(got) != 2 || !got["gone"] || !got["b c"] {
		t.Errorf("got %v", got)
	}
}

func TestCaptionNumber(t *testing.T) {
	for _, tt := range []struct {
		words []string
		want  string
	}{
		{[]string{"Figure", "1:", "A", "plot"}, "A plot"},
		{[]string{"Abbildung\u00a02.1:", "Ein", "Bild"}, "Ein Bild"},
		{[]string{"Table", "3", "Results"}, "Results"},
		{[]string{"Figure", "skating"}, "Figure skating"},
		{[]string{"Tables", "1"}, "Tables 1"},
		{[]string{"2", "plots"}, "2 plots"},
	} {
		if got := convert.CaptionWithoutNumberForTest(tt.words...); got != tt.want {
			t.Errorf("%q: got %q, want %q", tt.words, got, tt.want)
		}
	}
}

// tools returns Pandoc, and skips the test if it or Typst is missing.
func tools(t *testing.T) convert.Pandoc {
	t.Helper()
	path := toolchain.Get(toolchain.Pandoc).Find("")
	if path == "" {
		t.Skip("Pandoc is not installed")
	}
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("Typst is not installed")
	}
	typst.SetupCmdBuilder("")
	return convert.Pandoc{Path: path}
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func picture(t *testing.T, encode func(io.Writer, image.Image) error) string {
	t.Helper()
	var b bytes.Buffer
	if err := encode(&b, image.NewRGBA(image.Rect(0, 0, 60, 40))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func containsAll(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%q is missing in:\n%s", part, text)
		}
	}
}

func containsNone(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(text, part) {
			t.Errorf("%q is in:\n%s", part, text)
		}
	}
}

// compile checks that Typst accepts a document.
func compile(t *testing.T, root, file string) {
	t.Helper()
	out, err := exec.Command("typst", "compile", "--root", root, file, filepath.Join(t.TempDir(), "out.pdf")).CombinedOutput()
	if err != nil {
		t.Errorf("%s is not valid: %s\n%s", filepath.Base(file), out, read(t, file))
	}
}

const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="20" height="10"><rect width="20" height="10"/></svg>`

const document = `#set heading(numbering: "1.1")
#set math.equation(numbering: "(1)")
#set document(title: "Hidden title")
#title[My Work]
= Introduction <intro>
Some *bold*, _italic_, #underline[underlined] and #strike[struck] text. /* @note(Ada): secret */
See @newton, @fig, @tab, @eq and @intro.#footnote[A footnote.]
$ integral_0^1 x^2 dif x = 1/3 $ <eq>
#align(center)[Centered text]
#grid(columns: 2, [left cell], [right cell])
#rect[In a box] #place(top)[Placed text]
#figure(image("bilder/plot 1.png", width: 50%), caption: [A plot]) <fig>
#figure(table(columns: 2, table.header[A][B], [1], [2]), caption: [A table]) <tab>
#image("bilder/a.svg")
` + "```python\nprint(\"hi\")\n```" + `
#layout(size => [Lost])
#bibliography("refs.bib")
`

func project(t *testing.T) (root string, params *typst.CompileParams) {
	root = filepath.Join(t.TempDir(), "Meine Arbeit")
	write(t, root, map[string]string{
		"kapitel/main ü.typ":        document,
		"kapitel/refs.bib":          "@article{newton, author={Newton, Isaac}, title={On Light}, journal={Phil. Trans.}, year={1672}}\n",
		"kapitel/bilder/plot 1.png": picture(t, png.Encode),
		"kapitel/bilder/a.svg":      svg,
	})
	return root, &typst.CompileParams{InputFile: filepath.Join(root, "kapitel", "main ü.typ"), OutDir: filepath.Join(root, "output"), OutFilename: "main ü"}
}

func TestExportMarkdown(t *testing.T) {
	pandoc := tools(t)
	root, params := project(t)
	out, err := pandoc.Export(context.Background(), root, params, convert.Markdown)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "output", "main ü.md"); out.Path != want || !slices.Equal(out.LeftOut, []string{"layout"}) {
		t.Errorf("got %+v", out)
	}
	text := strings.ReplaceAll(read(t, out.Path), "\u00a0", " ")
	containsAll(t, text, "# My Work\n", "## 1 Introduction\n", "**bold**", "*italic*", "<u>underlined</u>", "~~struck~~",
		`See \[1\], Figure 1, Table 1, Equation 1 and Section 1.[^1]`, "[^1]: A footnote.", "$$\\int_{0}^{1}", "Centered text", "left cell", "right cell",
		"In a box", "Placed text", "Figure 1: A plot", "Table 1: A table", "| 1   | 2   |", "``` python", "On Light")
	containsNone(t, text, "secret", "Hidden title", "<span", "<figure", "data:", "](#")

	images, err := filepath.Glob(filepath.Join(root, "output", "main ü-images", "*"))
	if err != nil || len(images) != 2 {
		t.Fatalf("got the images %q, %v", images, err)
	}
	for _, path := range images {
		containsAll(t, text, "-images/"+filepath.Base(path))
	}
}

func TestExportWord(t *testing.T) {
	pandoc := tools(t)
	root, params := project(t)
	before := read(t, params.InputFile)
	out, err := pandoc.Export(context.Background(), root, params, convert.Word)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	parts, media := map[string]string{}, []string{}
	for _, file := range archive.File {
		if strings.HasPrefix(file.Name, "word/media/") {
			media = append(media, filepath.Ext(file.Name))
		}
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[file.Name] = string(data)
	}
	if !slices.Equal(media, []string{".png", ".png"}) {
		t.Errorf("got the images %q", media)
	}
	body := parts["word/document.xml"]
	containsAll(t, body, "My Work", `w:val="Heading1"`, "Introduction", "Centered text", "right cell", "Placed text", "A plot", "A table", "On Light", "<m:oMath", "<w:u ", "<w:strike", "w:anchor=\"_intro\"")
	containsNone(t, body, "secret", "Hidden title")
	containsAll(t, parts["word/footnotes.xml"], "A footnote.")
	if strings.Count(body, "<w:tbl>") != 1 {
		t.Errorf("got %d tables", strings.Count(body, "<w:tbl>"))
	}
	if read(t, params.InputFile) != before {
		t.Error("the document was changed")
	}

	// What was exported can be imported again.
	in, err := pandoc.Import(context.Background(), out.Path, filepath.Join(root, "kapitel"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if in.Images != 0 || in.Formulas != 0 {
		t.Errorf("got %+v", in)
	}
	text := read(t, in.Path)
	containsAll(t, text, "#title[My Work]", "#footnote[A footnote.]", "integral_0^1", "main ü 2-images/", "A plot", "table(")
	containsNone(t, text, "Figure~1: A plot", "Table~1: A table")
	compile(t, root, in.Path)
}

func TestExportError(t *testing.T) {
	pandoc := tools(t)
	root := t.TempDir()
	write(t, root, map[string]string{"a.typ": "#unknown"})
	params := &typst.CompileParams{InputFile: filepath.Join(root, "a.typ"), OutDir: filepath.Join(root, "output"), OutFilename: "a"}
	if _, err := pandoc.Export(context.Background(), root, params, convert.Word); err == nil || !strings.Contains(err.Error(), "unknown variable") {
		t.Errorf("got the error %v", err)
	}
	if _, err := os.Stat(params.OutDir); err == nil {
		t.Error("the output folder was created")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pandoc.Export(ctx, root, params, convert.Word); err != context.Canceled {
		t.Errorf("got the error %v", err)
	}
}

const markdown = `---
title: My *Notes* [draft]
author: [Ada, Ben]
---
# One

Text with [@newton, p. 3], "quotes", $x^2$, ~~old~~, H~2~O and #hash @mention.[^1] See [Two](#two) and [gone](#nowhere).

![A plot](my%20images/plot.png){width=50%}

![Remote](https://example.com/x.png) and ![missing](nope.png) and ![outside](../secret.png)

![Old format](old.bmp)

![Lost figure](lost.png)

---

| A | B |
|---|--:|
| 1 | 2 |

- [ ] task

## Two

$\foo{x}$

[^1]: Note *text*.
`

func TestImportMarkdown(t *testing.T) {
	pandoc := tools(t)
	dir := t.TempDir()
	plot := picture(t, png.Encode)
	write(t, dir, map[string]string{
		"source/Meine Notizen.md":   markdown,
		"source/my images/plot.png": plot,
		"source/old.bmp":            picture(t, bmp.Encode),
		"secret.png":                plot,
		"project/refs.bib":          "@article{newton, author={Newton, Isaac}, title={On Light}, year={1672}}\n",
		"project/Meine Notizen.typ": "Existing text",
	})
	source, target := filepath.Join(dir, "source", "Meine Notizen.md"), filepath.Join(dir, "project")

	out, err := pandoc.Import(context.Background(), source, target, map[string]string{"newton": filepath.Join(target, "refs.bib")})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(target, "Meine Notizen 2.typ"); out.Path != want || out.Images != 3 || out.Formulas != 1 {
		t.Errorf("got %+v", out)
	}
	text := read(t, out.Path)
	containsAll(t, text, "#title[My #emph[Notes]", "Ada", "Ben", "= One", "@newton[", "#footnote[Note #emph[text].]", "#link(<two>)[Two]", "Meine Notizen 2-images/plot.png",
		"Meine Notizen 2-images/old.png", `#link("https://example.com/x.png")[Remote]`, "missing", "outside", "Lost figure", "#line(length: 100%)", "table(", `#bibliography("refs.bib")`)
	containsNone(t, text, "nope.png", "secret.png", "nowhere", "<one>", "lost.png")
	compile(t, target, out.Path)
	if got := read(t, filepath.Join(target, "Meine Notizen 2-images", "plot.png")); got != plot {
		t.Error("the image was changed")
	}
	if read(t, filepath.Join(target, "Meine Notizen.typ")) != "Existing text" || read(t, source) != markdown {
		t.Error("a file was changed")
	}

	// Without the reference a citation is text.
	out, err = pandoc.Import(context.Background(), source, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(target, "Meine Notizen 3.typ"); out.Path != want {
		t.Errorf("got the path %s", out.Path)
	}
	containsNone(t, read(t, out.Path), "#bibliography", "#cite")
	compile(t, target, out.Path)
}

func TestImportUnknownFormat(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.odt": ""})
	if _, err := (convert.Pandoc{}).Import(context.Background(), filepath.Join(dir, "a.odt"), dir, nil); err == nil {
		t.Error("an unknown format was imported")
	}
	if !convert.CanImport("A.DOCX") || !convert.CanImport("a.md") || convert.CanImport("a.typ") {
		t.Error("the wrong formats can be imported")
	}
}
