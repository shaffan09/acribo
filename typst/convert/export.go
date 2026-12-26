package convert

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"acribo/typst"
)

// The formats which are written with Pandoc.
const (
	Word     typst.OutFormat = "docx"
	Markdown typst.OutFormat = "md"
)

// IsFormat reports whether Pandoc is needed to write the format.
func IsFormat(format typst.OutFormat) bool { return format == Word || format == Markdown }

// exportRules make Typst write the content of elements which it leaves out of HTML otherwise.
const exportRules = `#let unwrap(it) = if it.has("body") and it.body != none { it.body }
#let part(it) = html.elem("div", unwrap(it))
#show align: part
#show rect: part
#show square: part
#show circle: part
#show ellipse: part
#show columns: part
#show place: part
#show pad: unwrap
#show move: unwrap
#show rotate: unwrap
#show scale: unwrap
#show skew: unwrap
#show stack: it => it.children.filter(c => type(c) == content).map(c => html.elem("div", c)).join()
#show grid: it => it.children.map(c => if c.has("body") { html.elem("div", c.body) } else if c.has("children") { c.children.map(c => html.elem("div", c.body)).join() }).join()
#show math.equation.where(block: true): it => { it; if it.numbering != none { html.elem("p", context counter(math.equation).display(it.numbering)) } }
`

// Exported is the result of Export.
type Exported struct {
	Path string
	// LeftOut are the names of the Typst functions whose content is missing.
	LeftOut []string
}

// Export writes a document as a Word or a Markdown file, with the options of params. Typst
// evaluates it, so that templates, references and citations are included.
func (p Pandoc) Export(ctx context.Context, root string, params *typst.CompileParams, format typst.OutFormat) (Exported, error) {
	if !IsFormat(format) {
		return Exported{}, fmt.Errorf("unknown format %q", format)
	}
	file, err := filepath.Rel(root, params.InputFile)
	if err != nil || !filepath.IsLocal(file) {
		return Exported{}, errors.New("the file is not in the project")
	}
	options := params.Options
	options.RootDir = root
	// Pages don't exist in these formats.
	options.Pages, options.PdfStandards, options.NoPdfTags, options.PPI = "", nil, false, 0
	source := exportRules + "#include " + quote("/"+filepath.ToSlash(file)) + "\n"
	page, messages, err := typst.CompileHTML(ctx, source, options)
	if p.Log != nil && messages != "" {
		p.Log.Write([]byte(messages))
	}
	if err != nil {
		return Exported{}, err
	}

	out := Exported{Path: filepath.Join(params.OutDir, params.OutFilename+"."+string(format)), LeftOut: leftOut(messages)}
	page = prepareHTML(page)
	// The title of a document is the first level, and its headings the second one.
	shift := []string{"--shift-heading-level-by=-1"}
	if format == Markdown && strings.Contains(string(page), "<h1") {
		shift = nil
	}
	doc, err := p.read(ctx, page, "html-native_divs", shift...)
	if err != nil {
		return out, err
	}
	if err := os.MkdirAll(params.OutDir, 0o755); err != nil {
		return out, err
	}

	var result []byte
	if format == Word {
		cleanForWord(doc, func(typ string, data []byte) (string, []byte) { return wordImage(ctx, typ, data) })
		result, _, err = p.write(ctx, doc, "docx")
	} else {
		images := map[string][]byte{}
		folder := params.OutFilename + "-images"
		cleanForMarkdown(doc, func(typ string, data []byte) string {
			// The name depends on the content, so that no other image is overwritten.
			sum := sha256.Sum256(data)
			name := hex.EncodeToString(sum[:8]) + extension(typ)
			images[name] = data
			return url.PathEscape(folder) + "/" + name
		})
		if result, _, err = p.write(ctx, doc, "gfm+tex_math_dollars-tex_math_gfm"); err == nil {
			err = writeImages(filepath.Join(params.OutDir, folder), images)
		}
	}
	if err != nil {
		return out, err
	}
	return out, writeFile(out.Path, result)
}

// quote returns a string literal of Typst.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

var ignoredPattern = regexp.MustCompile(`(?m)^warning: (.+?) (?:was|were) ignored during HTML export`)

// leftOut returns the functions whose content Typst did not export. Those which only change the
// layout are not included.
func leftOut(messages string) (names []string) {
	for _, match := range ignoredPattern.FindAllStringSubmatch(messages, -1) {
		switch name := strings.Trim(match[1], "`"); name {
		case "h", "v", "pagebreak", "colbreak", "line", "page set rule":
		default:
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

var (
	headPattern     = regexp.MustCompile(`(?s)<head>.*?</head>`)
	noteRefPattern  = regexp.MustCompile(`<sup id="([^"]*)" role="doc-noteref"><a href="([^"]*)">(.*?)</a></sup>`)
	backlinkPattern = regexp.MustCompile(`(<li id="[^"]*">)<sup role="doc-backlink">.*?</sup>`)
	languagePattern = regexp.MustCompile(`<code data-lang="`)
)

// prepareHTML changes the HTML of Typst so that Pandoc finds the footnotes and the languages of
// code. The head is removed, as the title in it may not be displayed in the document.
func prepareHTML(page []byte) []byte {
	page = headPattern.ReplaceAll(page, nil)
	page = noteRefPattern.ReplaceAll(page, []byte(`<a id="$1" role="doc-noteref" href="$2">$3</a>`))
	page = backlinkPattern.ReplaceAll(page, []byte(`$1`))
	return languagePattern.ReplaceAll(page, []byte(`<code class="`))
}

// cleanForWord changes the tree so that it is a good Word document. The function converts
// images to a format which Word can display.
func cleanForWord(doc element, convert func(typ string, data []byte) (string, []byte)) {
	cleanMeta(doc)
	ids := map[string]bool{}
	walk(doc["blocks"], func(e element) { ids[id(e)] = true })

	doc["blocks"] = transform(doc["blocks"], func(e element) []any {
		switch kind(e) {
		case "Span":
			return cleanSpan(e, true)
		case "Link":
			if anchor, ok := strings.CutPrefix(target(e), "#"); ok && (anchor == "" || !ids[anchor]) {
				return inlines(e)
			}
			content(e)[0] = []any{id(e), []any{}, []any{}}
		case "Image":
			if typ, data, ok := parseData(target(e)); ok {
				typ, data = convert(typ, data)
				setTarget(e, "data:"+typ+";base64,"+base64.StdEncoding.EncodeToString(data))
				content(e)[0] = []any{"", []any{}, imageSize(e)}
				return keep(e)
			}
			return imageLink(e)
		case "Figure":
			// Word has no figures, a table would become a table in another one.
			if table := onlyTable(e); table != nil {
				c := content(table)
				c[0], c[1] = content(e)[0], content(e)[1]
				return keep(table)
			}
		}
		return keep(e)
	})
}

// cleanForMarkdown changes the tree so that the Markdown has no HTML, if possible. The function
// returns the path for an image.
func cleanForMarkdown(doc element, save func(typ string, data []byte) string) {
	doc["meta"] = element{}
	doc["blocks"] = transform(doc["blocks"], func(e element) []any {
		switch kind(e) {
		case "Span":
			out := cleanSpan(e, false)
			if len(out) == 1 && kind(out[0]) == "SmallCaps" {
				return content(out[0].(element)) // Markdown has none
			}
			return out
		case "Link":
			if strings.HasPrefix(target(e), "#") {
				return inlines(e)
			}
			content(e)[0] = emptyAttr()
		case "Image":
			typ, data, ok := parseData(target(e))
			if !ok {
				return imageLink(e)
			}
			setTarget(e, save(typ, data))
			content(e)[0] = emptyAttr()
		case "Header":
			content(e)[1] = emptyAttr()
		case "Figure":
			blocks, _ := content(e)[2].([]any)
			return append(paragraphs(blocks), paragraphs(caption(e))...)
		case "Table":
			text := paragraphs(caption(e))
			content(e)[0], content(e)[1] = emptyAttr(), []any{nil, []any{}}
			return append(keep(e), text...)
		}
		return keep(e)
	})
}

// cleanMeta keeps only what belongs into the document.
func cleanMeta(doc element) {
	meta, _ := doc["meta"].(element)
	clean := element{}
	for _, name := range []string{"lang", "title"} {
		if v, ok := meta[name]; ok {
			clean[name] = v
		}
	}
	doc["meta"] = clean
}

// cleanSpan replaces the styles which other formats know too, and removes the rest.
func cleanSpan(e element, keepIDs bool) []any {
	style, out := value(e, "style"), inlines(e)
	for _, s := range []struct{ css, kind string }{{"underline", "Underline"}, {"line-through", "Strikeout"}, {"small-caps", "SmallCaps"}} {
		if strings.Contains(style, s.css) {
			out = keep(newElement(s.kind, out))
		}
	}
	name := id(e)
	if !keepIDs {
		name = ""
	}
	classes := []any{}
	if hasClass(e, "mark") {
		classes = append(classes, "mark")
	}
	if name == "" && len(classes) == 0 {
		return out
	}
	return keep(newElement("Span", []any{[]any{name, classes, []any{}}, out}))
}

// imageLink replaces an image which is not a part of the document, as Pandoc must not load it.
func imageLink(e element) []any {
	text := inlines(e)
	if address := target(e); isWebAddress(address) {
		return webLink(address, text)
	}
	return text
}

func webLink(address string, label []any) []any {
	if len(label) == 0 {
		label = keep(text(address))
	}
	return keep(newElement("Link", []any{emptyAttr(), label, []any{address, ""}}))
}

func isWebAddress(s string) bool {
	s = strings.ToLower(s)
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// onlyTable returns the table of a figure without other content.
func onlyTable(e element) element {
	if c := content(e); len(c) == 3 {
		if blocks, _ := c[2].([]any); len(blocks) == 1 && kind(blocks[0]) == "Table" {
			return blocks[0].(element)
		}
	}
	return nil
}

var lengthPattern = regexp.MustCompile(`(?:^|[;\s])(width|height):\s*([\d.]+)(%|pt|px|cm|mm|in)`)

// imageSize returns the attributes with the size of an image. The size in the document is in its
// style, otherwise the image has its natural size.
func imageSize(e element) []any {
	size := []any{}
	for _, match := range lengthPattern.FindAllStringSubmatch(value(e, "style"), -1) {
		number, unit := match[2], match[3]
		if unit == "%" && match[1] == "height" {
			continue // of the page
		}
		if unit == "pt" {
			points, err := strconv.ParseFloat(number, 64)
			if err != nil {
				continue
			}
			number, unit = strconv.FormatFloat(points/72, 'f', 4, 64), "in"
		}
		size = append(size, []any{match[1], number + unit})
	}
	if len(size) > 0 {
		return size
	}
	for _, name := range []string{"width", "height"} {
		if v := value(e, name); v != "" {
			size = append(size, []any{name, v})
		}
	}
	return size
}

// parseData decodes an image which is embedded in its address.
func parseData(address string) (typ string, data []byte, ok bool) {
	rest, ok := strings.CutPrefix(address, "data:")
	if !ok {
		return "", nil, false
	}
	head, encoded, ok := strings.Cut(rest, ",")
	if !ok {
		return "", nil, false
	}
	head, isBase64 := strings.CutSuffix(head, ";base64")
	typ, _, err := mime.ParseMediaType(head)
	if err != nil || !strings.HasPrefix(typ, "image/") {
		return "", nil, false
	}
	if isBase64 {
		data, err = base64.StdEncoding.DecodeString(encoded)
	} else {
		var plain string
		plain, err = url.PathUnescape(encoded)
		data = []byte(plain)
	}
	return typ, data, err == nil
}

func extension(typ string) string {
	switch typ {
	case "image/jpeg":
		return ".jpg"
	case "image/svg+xml":
		return ".svg"
	}
	_, name, _ := strings.Cut(typ, "/")
	return "." + regexp.MustCompile(`[^a-z0-9]`).ReplaceAllString(name, "")
}

// wordImage converts images which Word can't display. If that fails they are kept.
func wordImage(ctx context.Context, typ string, data []byte) (string, []byte) {
	switch typ {
	case "image/png", "image/jpeg", "image/gif":
		return typ, data
	}
	dir, err := os.MkdirTemp("", "acribo-export")
	if err != nil {
		return typ, data
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "image"+extension(typ))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return typ, data
	}
	if png, err := typst.RenderImage(ctx, path); err == nil {
		return "image/png", png
	}
	return typ, data
}

func writeImages(dir string, images map[string][]byte) error {
	if len(images) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, data := range images {
		if err := writeFile(filepath.Join(dir, name), data); err != nil {
			return err
		}
	}
	return nil
}

// writeFile replaces a file in one step.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".acribo-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
