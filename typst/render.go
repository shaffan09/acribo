package typst

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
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
var isolatedDir = sync.OnceValues(func() (string, error) { return os.MkdirTemp("", "typstify-formula") })

// RenderFormula renders a formula, given without the dollar signs, as a PNG image. If Typst
// reports an error, its message is returned.
func RenderFormula(ctx context.Context, formula string, opts FormulaOptions) ([]byte, error) {
	root, err := isolatedDir()
	if err != nil {
		return nil, err
	}
	cmd := cmdBuilder.Build(ctx, "compile", "--root", root, "--format", "png", "--ppi", "72", "-", "-")
	if cmd == nil {
		return nil, errors.New("the Typst compiler is not installed")
	}

	padding := ""
	if opts.Display {
		padding = " "
	}
	source := fmt.Sprintf("#set page(width: auto, height: auto, margin: %.2fpt, fill: none)\n#set text(size: %.2fpt, fill: rgb(%q))\n$%s$\n",
		opts.Size*0.15, opts.Size, fmt.Sprintf("#%02x%02x%02x", opts.Color.R, opts.Color.G, opts.Color.B), padding+formula+padding)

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
