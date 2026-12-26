// Package convert exports Typst documents to Word and Markdown, and imports such files. It
// needs Pandoc.
package convert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"acribo/utils"
)

// Pandoc is an installed Pandoc.
type Pandoc struct {
	Path string
	// Log receives its warnings, if it is set.
	Log io.Writer
}

// arguments returns the arguments to convert a document. The sandbox keeps Pandoc from reading
// any files or web addresses a document refers to.
func arguments(from, to string, more ...string) []string {
	return append([]string{"--sandbox", "--from=" + from, "--to=" + to, "--wrap=none"}, more...)
}

func (p Pandoc) run(ctx context.Context, input []byte, args []string) (out []byte, warnings string, err error) {
	if p.Path == "" {
		return nil, "", errors.New("Pandoc is not installed")
	}
	cmd := utils.BuildCmd(ctx, p.Path, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if p.Log != nil && stderr.Len() > 0 {
		p.Log.Write(stderr.Bytes())
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && stderr.Len() > 0 {
		err = fmt.Errorf("Pandoc: %s", strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), stderr.String(), err
}

// read parses a document.
func (p Pandoc) read(ctx context.Context, input []byte, from string, more ...string) (element, error) {
	out, _, err := p.run(ctx, input, arguments(from, "json", more...))
	if err != nil {
		return nil, err
	}
	var doc element
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, fmt.Errorf("Pandoc: %w", err)
	}
	return doc, nil
}

// write converts a parsed document to a format.
func (p Pandoc) write(ctx context.Context, doc element, to string) (out []byte, warnings string, err error) {
	input, err := json.Marshal(doc)
	if err != nil {
		return nil, "", err
	}
	return p.run(ctx, input, arguments("json", to, "--output=-"))
}
