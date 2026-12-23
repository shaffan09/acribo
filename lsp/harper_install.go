package lsp

import (
	"context"
	"strings"
	"time"

	"acribo/toolchain"
	"acribo/utils"
)

// FindHarper returns the path of the Harper executable, or an empty string if it is not
// found, see [toolchain.Component.Find].
func FindHarper(customPath string) string {
	return toolchain.Get(toolchain.Harper).Find(customPath)
}

func harperCmdBuilder(customPath string) *utils.CmdBuilder {
	found := FindHarper(customPath)
	if found == "" {
		return nil
	}
	return &utils.CmdBuilder{Path: found}
}

// HarperInfo returns the path and the version of the Harper executable in use.
func HarperInfo(ctx context.Context, customPath string) (path string, version string) {
	builder := harperCmdBuilder(customPath)
	if builder == nil {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := builder.Build(ctx, "--version")
	if cmd == nil {
		return "", ""
	}
	out, _ := cmd.Output()
	return builder.Path, strings.TrimSpace(string(out))
}
