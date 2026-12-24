package typst

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// FormulaOptions configure how a formula is rendered.
type FormulaOptions struct {
	// Display renders the formula in an own line instead of inside of text.
	Display bool
	// Size is the font size in pixels.
	Size  float32
	Color color.NRGBA
}

// isolatedDir is an empty directory, so that a formula can't access any files.
var isolatedDir = sync.OnceValues(func() (string, error) { return os.MkdirTemp("", "acribo-formula") })

// RenderFormula renders a formula, given without the dollar signs, as a PNG image. If Typst
// reports an error, its message is returned.
func RenderFormula(ctx context.Context, formula string, opts FormulaOptions) ([]byte, error) {
	root, err := isolatedDir()
	if err != nil {
		return nil, err
	}
	padding := ""
	if opts.Display {
		padding = " "
	}
	source := fmt.Sprintf("#set page(width: auto, height: auto, margin: %.2fpt, fill: none)\n#set text(size: %.2fpt, fill: rgb(%q))\n$%s$\n",
		opts.Size*0.15, opts.Size, fmt.Sprintf("#%02x%02x%02x", opts.Color.R, opts.Color.G, opts.Color.B), padding+formula+padding)

	return renderPNG(ctx, root, source, "72")
}

// ReferenceOptions configure how a reference is rendered.
type ReferenceOptions struct {
	// Style is the name of a style, or the path of a file with a slash at its start, which is
	// relative to Root.
	Style, Root string
	// Width and Size, the font size, are in pixels.
	Width, Size float32
	Color       color.NRGBA
}

// RenderReference renders an entry of the bibliography as a PNG image. The source is a BibTeX
// file with it.
func RenderReference(ctx context.Context, source, key string, opts ReferenceOptions) ([]byte, error) {
	root := opts.Root
	if !strings.HasPrefix(opts.Style, "/") {
		var err error
		if root, err = isolatedDir(); err != nil {
			return nil, err
		}
	}
	style := ""
	if opts.Style != "" {
		style = ", style: " + typstString(opts.Style)
	}
	document := fmt.Sprintf("#set page(width: %.2fpt, height: auto, margin: 1pt, fill: none)\n#set text(size: %.2fpt, fill: rgb(%q))\n#show link: it => it.body\n#show bibliography: none\n#cite(label(%s), form: \"full\")\n#bibliography(bytes(%s)%s)\n",
		opts.Width, opts.Size, fmt.Sprintf("#%02x%02x%02x", opts.Color.R, opts.Color.G, opts.Color.B), typstString(key), typstString(source), style)
	return renderPNG(ctx, root, document, "72")
}

// typstString returns a string literal. Typst knows fewer escapes than Go.
func typstString(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
}

// ImageScale is the number of pixels for a point in the images of RenderImage.
const ImageScale = 2

// RenderImage renders the first page of a file which can be used as an image in Typst.
func RenderImage(ctx context.Context, path string) ([]byte, error) {
	name := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(filepath.Base(path))
	source := fmt.Sprintf("#set page(width: auto, height: auto, margin: 0pt, fill: none)\n#image(\"/%s\")\n", name)
	return renderPNG(ctx, filepath.Dir(path), source, strconv.Itoa(72*ImageScale))
}

// renderPNG compiles a document with one page. It can only access files in root.
func renderPNG(ctx context.Context, root, source, ppi string) ([]byte, error) {
	cmd := cmdBuilder.Build(ctx, "compile", "--root", root, "--format", "png", "--ppi", ppi, "-", "-")
	if cmd == nil {
		return nil, errors.New("the Typst compiler is not installed")
	}
	var out, stderr bytes.Buffer
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(source)
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for line := range strings.Lines(stderr.String()) {
			if message, ok := strings.CutPrefix(line, "error: "); ok {
				return nil, errors.New(strings.TrimSpace(message))
			}
		}
		return nil, err
	}
	return out.Bytes(), nil
}
