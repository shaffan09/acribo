package convert

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// importFormats are the formats of Pandoc by the extension of the file.
var importFormats = map[string]string{".docx": "docx", ".md": "markdown", ".markdown": "markdown"}

// CanImport reports whether the file has a format which can be imported.
func CanImport(path string) bool { return importFormats[strings.ToLower(filepath.Ext(path))] != "" }

// Imported is the result of Import.
type Imported struct {
	Path string
	// Images and Formulas are the numbers of those which could not be converted. The text of them
	// is kept.
	Images, Formulas int
}

// Import converts a Word or Markdown file to a new Typst file in dir, and puts its images into
// a new folder next to it. No files are overwritten. Citations are only kept if all keys are in
// bibliographies, which contains the bibliography file for a key.
func (p Pandoc) Import(ctx context.Context, source, dir string, bibliographies map[string]string) (result Imported, err error) {
	from := importFormats[strings.ToLower(filepath.Ext(source))]
	if from == "" {
		return result, errors.New("the format of the file is unknown")
	}
	input, err := os.ReadFile(source)
	if err != nil {
		return result, err
	}
	im := importer{dir: dir, bibliographies: bibliographies, names: map[string]string{}, base: strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))}
	im.name = freeName(dir, im.base)

	var more []string
	im.source = filepath.Dir(source)
	if from == "docx" {
		media, err := os.MkdirTemp("", "acribo-import")
		if err != nil {
			return result, err
		}
		defer os.RemoveAll(media)
		im.source, im.isWord = media, true
		more = append(more, "--extract-media="+media)
	}
	doc, err := p.read(ctx, input, from, more...)
	if err != nil {
		return result, err
	}
	im.clean(doc)

	text, warnings, err := p.write(ctx, doc, "typst")
	if err != nil {
		return result, err
	}
	// Typst reports an error for links to missing labels.
	if broken := brokenLinks(text); len(broken) > 0 {
		doc["blocks"] = transform(doc["blocks"], func(e element) []any {
			if kind(e) == "Link" && broken[strings.TrimPrefix(target(e), "#")] && strings.HasPrefix(target(e), "#") {
				return inlines(e)
			}
			return keep(e)
		})
		if text, warnings, err = p.write(ctx, doc, "typst"); err != nil {
			return result, err
		}
	}
	result = Imported{Path: filepath.Join(dir, im.name+".typ"), Images: im.skipped, Formulas: strings.Count(warnings, "Could not convert TeX math")}
	return result, im.create(result.Path, append(text, im.bibliography()...))
}

// freeName returns a name for which neither a file nor a folder with images exists.
func freeName(dir, base string) string {
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s %d", base, n)
		}
		_, fileErr := os.Lstat(filepath.Join(dir, name+".typ"))
		_, folderErr := os.Lstat(filepath.Join(dir, imageFolder(name)))
		if fileErr != nil && folderErr != nil {
			return name
		}
	}
}

func imageFolder(name string) string { return name + "-images" }

type importedImage struct {
	name string
	data []byte
}

type importer struct {
	// source is the folder to which the paths of images are relative.
	source, dir, base, name string
	isWord                  bool
	bibliographies          map[string]string

	images []importedImage
	// names are the names of the images by their path in the document.
	names    map[string]string
	skipped  int
	bibFiles []string
}

// skippedImage is the class of the text for an image which could not be converted.
const skippedImage = "acribo-skipped"

func (im *importer) clean(doc element) {
	targets := map[string]bool{}
	walk(doc["blocks"], func(e element) {
		if anchor, ok := strings.CutPrefix(target(e), "#"); ok && kind(e) == "Link" {
			targets[anchor] = true
		}
	})

	blocks := transform(doc["blocks"], func(e element) []any {
		switch kind(e) {
		case "Span":
			if !targets[id(e)] {
				return cleanSpan(e, false)
			}
		case "Header":
			// Pandoc gives every heading an ID.
			if !targets[id(e)] {
				content(e)[1] = emptyAttr()
			}
		case "HorizontalRule":
			return keep(newElement("RawBlock", []any{"typst", "#line(length: 100%)"}))
		case "Cite":
			return im.cite(e)
		}
		return keep(e)
	})
	blocks = transform(blocks, func(e element) []any {
		switch kind(e) {
		case "Image":
			return im.image(e)
		case "Figure", "Table":
			if im.isWord {
				removeNumber(caption(e))
			}
			if kind(e) == "Figure" {
				return cleanFigure(e)
			}
		}
		return keep(e)
	})
	blocks = transform(blocks, func(e element) []any {
		if hasClass(e, skippedImage) {
			return inlines(e)
		}
		return keep(e)
	})
	list, _ := blocks.([]any)
	doc["blocks"] = append(titleBlocks(doc), list...)
	doc["meta"] = element{}
}

// titleBlocks returns the title, the authors and the date.
func titleBlocks(doc element) (blocks []any) {
	meta, _ := doc["meta"].(element)
	for _, name := range []string{"title", "subtitle", "author", "date"} {
		for _, line := range metaLines(meta[name]) {
			if name == "title" {
				line = slices.Concat(keep(newElement("RawInline", []any{"typst", "#title["})), line, keep(newElement("RawInline", []any{"typst", "]"})))
			}
			blocks = append(blocks, newElement("Para", line))
		}
	}
	return blocks
}

func metaLines(v any) (lines [][]any) {
	e, _ := v.(element)
	switch kind(v) {
	case "MetaInlines":
		if len(content(e)) > 0 {
			lines = append(lines, content(e))
		}
	case "MetaString":
		if s, _ := e["c"].(string); s != "" {
			lines = append(lines, keep(text(s)))
		}
	case "MetaList":
		for _, item := range content(e) {
			lines = append(lines, metaLines(item)...)
		}
	case "MetaBlocks":
		for _, block := range content(e) {
			if k := kind(block); k == "Para" || k == "Plain" {
				lines = append(lines, content(block.(element)))
			}
		}
	}
	return lines
}

// cite keeps a citation if the project has the references. Otherwise Typst reports an error.
func (im *importer) cite(e element) []any {
	c := content(e)
	if len(c) != 2 {
		return keep(e)
	}
	var files []string
	citations, _ := c[0].([]any)
	for _, citation := range citations {
		fields, _ := citation.(element)
		key, _ := fields["citationId"].(string)
		file := im.bibliographies[key]
		if file == "" {
			text, _ := c[1].([]any)
			return text
		}
		files = append(files, file)
	}
	for _, file := range files {
		if !slices.Contains(im.bibFiles, file) {
			im.bibFiles = append(im.bibFiles, file)
		}
	}
	return keep(e)
}

func (im *importer) bibliography() []byte {
	var paths []string
	for _, file := range im.bibFiles {
		if path, err := filepath.Rel(im.dir, file); err == nil {
			paths = append(paths, quote(filepath.ToSlash(path)))
		}
	}
	switch len(paths) {
	case 0:
		return nil
	case 1:
		return []byte("\n#bibliography(" + paths[0] + ")\n")
	}
	return []byte("\n#bibliography((" + strings.Join(paths, ", ") + "))\n")
}

func (im *importer) image(e element) []any {
	address := target(e)
	if name, ok := im.add(address); ok {
		setTarget(e, imageFolder(im.name)+"/"+name)
		return keep(e)
	}
	label := inlines(e)
	if isWebAddress(address) {
		label = webLink(address, label)
	} else {
		im.skipped++
	}
	return keep(newElement("Span", []any{[]any{"", []any{skippedImage}, []any{}}, label}))
}

// add reads an image, and returns its new name. Only images in the folder of the document are
// used, as it may be from someone else.
func (im *importer) add(address string) (string, bool) {
	if name, ok := im.names[address]; ok {
		return name, true
	}
	_, data, ok := parseData(address)
	base := "image"
	if !ok {
		if isWebAddress(address) {
			return "", false
		}
		path := address
		if im.isWord {
			rel, err := filepath.Rel(im.source, address)
			if err != nil {
				return "", false
			}
			path = rel
		} else if unescaped, err := url.PathUnescape(address); err == nil {
			path = unescaped
		}
		root, err := os.OpenRoot(im.source)
		if err != nil {
			return "", false
		}
		defer root.Close()
		if data, err = root.ReadFile(filepath.FromSlash(path)); err != nil {
			return "", false
		}
		base = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	data, ext, ok := typstImage(data)
	if !ok {
		return "", false
	}
	name := base + ext
	for n := 2; slices.ContainsFunc(im.images, func(i importedImage) bool { return strings.EqualFold(i.name, name) }); n++ {
		name = fmt.Sprintf("%s-%d%s", base, n, ext)
	}
	im.names[address] = name
	im.images = append(im.images, importedImage{name, data})
	return name, true
}

// maxPixels limits the images which are converted.
const maxPixels = 100e6

// typstImage returns an image in a format which Typst can display, and the extension for it.
func typstImage(data []byte) (converted []byte, ext string, ok bool) {
	if http.DetectContentType(data) == "application/pdf" {
		return data, ".pdf", true
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		start := data[:min(len(data), 4096)]
		return data, ".svg", bytes.Contains(start, []byte("<svg"))
	}
	switch format {
	case "png", "gif", "webp":
		return data, "." + format, true
	case "jpeg":
		return data, ".jpg", true
	}
	if float64(config.Width)*float64(config.Height) > maxPixels {
		return nil, "", false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", false
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, "", false
	}
	return out.Bytes(), ".png", true
}

// cleanFigure replaces a figure without its image by text.
func cleanFigure(e element) []any {
	var label []any
	walk(content(e)[2], func(e element) {
		if hasClass(e, skippedImage) {
			label = append(label, e)
		}
	})
	if label == nil || contains(content(e)[2], "Image") {
		return keep(e)
	}
	text := paragraphs(caption(e))
	if plainText(label) == "" || plainText(label) == plainText(caption(e)) && !contains(label, "Link") {
		return text
	}
	blocks := keep(newElement("Para", label))
	if plainText(label) != plainText(caption(e)) {
		blocks = append(blocks, text...)
	}
	return blocks
}

var numberPattern = regexp.MustCompile(`^(?i:figure|fig\.|table|abbildung|abb\.|tabelle|tab\.|图|表)[\s\x{a0}]*\d+(?:[.-]\d+)*[:：.]?[\s\x{a0}]*`)

// removeNumber removes the number at the start of a caption, as Typst adds one too.
func removeNumber(blocks []any) {
	if len(blocks) == 0 {
		return
	}
	first, _ := blocks[0].(element)
	list, _ := first["c"].([]any)
	if k := kind(first); k != "Plain" && k != "Para" {
		return
	}
	// Only plain text is removed, so the number has to be in the first elements.
	end := 0
	for end < len(list) && (kind(list[end]) == "Str" || kind(list[end]) == "Space") {
		end++
	}
	rest := len(numberPattern.FindString(plainText(list[:end])))
	for rest > 0 {
		e := list[0].(element)
		s, _ := e["c"].(string)
		if kind(e) == "Str" && len(s) > rest {
			e["c"] = s[rest:]
			break
		}
		rest -= max(len(s), 1)
		list = list[1:]
	}
	first["c"] = list
}

var (
	linkPattern  = regexp.MustCompile(`#link\((?:<([^>\s]+)>|label\("((?:[^"\\]|\\.)*)"\))\)`)
	labelPattern = regexp.MustCompile(`<([^<>\s]+)>|#?label\("((?:[^"\\]|\\.)*)"\)`)
)

// brokenLinks returns the labels in links which are not in the document.
func brokenLinks(text []byte) map[string]bool {
	labels := map[string]bool{}
	for _, match := range labelPattern.FindAllSubmatch(linkPattern.ReplaceAll(text, nil), -1) {
		labels[string(match[1])+string(match[2])] = true
	}
	broken := map[string]bool{}
	for _, match := range linkPattern.FindAllSubmatch(text, -1) {
		if name := string(match[1]) + string(match[2]); !labels[name] {
			broken[name] = true
		}
	}
	return broken
}

// create writes the document and its images. If that fails nothing is left behind.
func (im *importer) create(path string, text []byte) (err error) {
	if err := os.MkdirAll(im.dir, 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err = errors.Join(err, file.Close()); err != nil {
			os.Remove(path)
		}
	}()
	if len(im.images) > 0 {
		folder := filepath.Join(im.dir, imageFolder(im.name))
		if err := os.Mkdir(folder, 0o755); err != nil {
			return err
		}
		for _, img := range im.images {
			if err := os.WriteFile(filepath.Join(folder, img.name), img.data, 0o644); err != nil {
				os.RemoveAll(folder)
				return err
			}
		}
	}
	_, err = file.Write(text)
	return err
}
