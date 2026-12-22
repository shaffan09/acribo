package lsp

import (
	"context"
	"log"
	"runtime"
	"strings"
	"sync"

	"looz.ws/typstify/service/settings"
	"looz.ws/typstify/utils"
)

var (
	// clients are the clients of the opened projects.
	clients    = make(map[string]*Client)
	clientsMu  sync.Mutex
	version    string
	cmdBuilder utils.CmdBuilder
)

// use init function to setup PATH.
func SetupCmdBuilder(externalExe string) {
	exists, isDir := utils.CheckFileExists(externalExe)
	if exists && !isDir {
		cmdBuilder.Path = externalExe
	} else {
		var exeName = "tinymist"
		if runtime.GOOS == "windows" {
			exeName = "tinymist.exe"
		}
		cmdBuilder.Path = exeName
	}

	cmdBuilder.DefaultArgs = []string{}
	cmdBuilder.Check()
}

// GetLspClient returns the client of a project. It is started if necessary, and runs until
// StopLsp is called. It returns nil if no project is open or if it cannot be started.
func GetLspClient(workspace string, setting *settings.Settings) *Client {
	if workspace == "" {
		return nil
	}

	clientsMu.Lock()
	defer clientsMu.Unlock()
	if client := clients[workspace]; client != nil {
		return client
	}

	lspClient := newTinymistClient(workspace)
	clients[workspace] = lspClient
	err := lspClient.Start(context.Background(), setting)
	if err != nil {
		log.Println("LSP client setup failed: ", err)
		return nil
	}

	log.Println("LSP client is setup")
	return lspClient
}

// StopLsp stops the client of a project.
func StopLsp(workspace string) {
	clientsMu.Lock()
	client := clients[workspace]
	delete(clients, workspace)
	clientsMu.Unlock()
	if client != nil {
		client.Stop()
	}
}

func newTinymistClient(workspace string) *Client {
	return newClient(newServer(workspace, serverSpec{
		name: "Tinymist",
		cmd:  &cmdBuilder,
		args: []string{"lsp"},
	}))
}

// Version returns the LSP server version.
func Version() string {
	if version == "" {
		cmd := cmdBuilder.Build(context.Background(), "-V")
		out, _ := cmd.Output()
		version = strings.TrimSpace(string(out))
	}

	return version
}
