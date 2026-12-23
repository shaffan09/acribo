package lsp

import (
	"context"
	"log"
	"strings"
	"sync"

	"acribo/service/settings"
	"acribo/toolchain"
	"acribo/utils"
)

var (
	// clients are the clients of the opened projects.
	clients    = make(map[string]*Client)
	clientsMu  sync.Mutex
	version    string
	cmdBuilder utils.CmdBuilder
	available  bool
)

// SetupCmdBuilder looks up Tinymist. It has to be called again after it is installed.
func SetupCmdBuilder(externalExe string) {
	tinymist := toolchain.Get(toolchain.Tinymist)
	path := tinymist.Find(externalExe)
	available = path != ""
	if !available {
		path = tinymist.ExeName()
	}
	if path != cmdBuilder.Path {
		cmdBuilder = utils.CmdBuilder{Path: path}
		version = ""
	}
}

// Available reports whether Tinymist was found by SetupCmdBuilder.
func Available() bool { return available }

// GetLspClient returns the client of a project. It is started if necessary, and runs until
// StopLsp is called. If it cannot be started, the returned client is not connected, and
// StartLsp can be used to try again. It returns nil if no project is open.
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
	if err := lspClient.Start(context.Background(), setting); err != nil {
		log.Println("LSP client setup failed: ", err)
	} else {
		log.Println("LSP client is setup")
	}
	return lspClient
}

// StartLsp starts the client of a project if it is not running, for example after the server
// is installed. The documents opened in the meantime are sent to the server. It reports
// whether the client has been started.
func StartLsp(workspace string, setting *settings.Settings) bool {
	clientsMu.Lock()
	defer clientsMu.Unlock()
	client := clients[workspace]
	if client == nil || client.server.IsRunning() {
		return false
	}
	if err := client.Start(context.Background(), setting); err != nil {
		log.Println("LSP client setup failed: ", err)
		return false
	}
	return true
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
