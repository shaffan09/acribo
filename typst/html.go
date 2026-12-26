package typst

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
)

// CompileHTML compiles a document, given as its source, to HTML. It can only access files in
// the root of the options. The messages of Typst are returned too.
func CompileHTML(ctx context.Context, source string, opts CompileCmdOptions) (html []byte, messages string, err error) {
	opts.Format, opts.Features = HTML, "html"
	opts.Deps, opts.DepsFormat = "", ""
	args := append([]string{"compile"}, opts.Build()...)
	cmd := cmdBuilder.Build(ctx, append(args, "-", "-")...)
	if cmd == nil {
		return nil, "", errors.New("the Typst compiler is not installed")
	}
	var out, stderr bytes.Buffer
	cmd.Dir = opts.RootDir
	cmd.Stdin = strings.NewReader(source)
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, stderr.String(), ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			for line := range strings.Lines(stderr.String()) {
				if message, ok := strings.CutPrefix(line, "error: "); ok {
					return nil, stderr.String(), errors.New(strings.TrimSpace(message))
				}
			}
		}
		return nil, stderr.String(), err
	}
	return out.Bytes(), stderr.String(), nil
}
