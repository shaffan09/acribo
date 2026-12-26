package service

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"acribo/agent"
	"acribo/keymap"
	"acribo/lsp"
	"acribo/service/bus"
	"acribo/service/history"
	"acribo/service/mcp"
	"acribo/service/settings"
	"acribo/toolchain"
	"acribo/typst"
	"acribo/typst/pkg"
	"acribo/widgets/console"
	"github.com/coder/acp-go-sdk"
	"github.com/oligo/gioview/explorer"
	"github.com/oligo/gioview/view"
)

const (
	staticMcpServerPort = 5322
)

// ServiceFacade gives access to the services of a window.
type ServiceFacade struct {
	app *Application
	// show brings the window to the front and opens a file or a folder in it.
	show func(path string)
	// closing are the services of closed projects which are still shutting down.
	closing sync.WaitGroup

	vm                 view.ViewManager
	settings           *settings.Settings
	eventbus           *bus.EventBus
	workspaceSrv       *WorkspaceService
	bibliographySrv    *BibliographyService
	referenceSrv       *ReferenceService
	pkgService         *pkg.TypstPkgService
	windowSrv          *WindowService
	previewSrv         *lsp.PreviewService
	grammarSrv         *lsp.GrammarService
	fileChooserBuilder func() *explorer.FileChooser
	consoleState       *console.ConsoleState
	acpSessionManager  *agent.SessionManager
	acpMu              sync.Mutex
	mcpServer          *agent.McpServer // the built-in mcp server
	keymap             *keymap.Keymap
	// closed is called after the window is closed, if it is set.
	closed func()

	currentProjectDir string
	// sourceJump is the last click in the preview which is not handled yet.
	sourceJump atomic.Pointer[lsp.SourceJump]

	// PreviewOrigin is the position of the preview in the window. Set by the home view each
	// frame, as the native webview is not positioned by the layout.
	PreviewOrigin image.Point
}

func newService(app *Application) *ServiceFacade {
	st := app.settings
	eventbus := bus.NewEventBus(app.ctx, false)
	s := &ServiceFacade{
		app:          app,
		eventbus:     eventbus,
		settings:     st,
		windowSrv:    NewWindowService(app.ctx, st),
		consoleState: console.NewConsoleState(1000),
	}

	createPkgService := func() {
		service := pkg.NewTypstPkgService(st.Typst(), st.Tpix(), s.consoleState)
		if app.packageServer != "" {
			service.SetServer(app.packageServer)
		}
		s.pkgService = service
	}
	createPkgService()

	eventbus.Subscribe(s, "service.onSettingUpdate", bus.TopicSettingsUpdated, func(topic string, data interface{}) {
		createPkgService()
	})

	s.grammarSrv = lsp.NewGrammarService(func() {
		if s.vm != nil {
			s.RefreshWindow()
		}
	})
	eventbus.Subscribe(s, "service.onGrammarSettingUpdate", bus.TopicSettingsUpdated, func(topic string, data interface{}) {
		if st, ok := data.(*settings.GrammarSettings); ok {
			s.grammarSrv.Configure(st)
		}
	})

	s.workspaceSrv = newWorkspaceService(app.store, eventbus)
	eventbus.Subscribe(s, "service.onRepositoryUpdated", bus.TopicRepositoryUpdated, func(topic string, data interface{}) {
		if s.vm != nil {
			s.RefreshWindow()
		}
	})
	s.referenceSrv = newReferenceService(s)

	// init executable lookup path.
	lsp.SetupCmdBuilder(s.settings.General().ExternalTinymist)
	typst.SetupCmdBuilder(s.settings.General().ExternalTypst)

	s.keymap = app.newKeymap()
	eventbus.Subscribe(s, "service.onShortcutsUpdate", bus.TopicSettingsUpdated, func(topic string, data interface{}) {
		if st, ok := data.(*settings.ShortcutSettings); ok {
			s.keymap.SetOverrides(st.Bindings)
		}
	})

	return s
}

// Keymap returns the keyboard shortcuts of the application.
func (s *ServiceFacade) Keymap() *keymap.Keymap {
	return s.keymap
}

func (s *ServiceFacade) EventBus() *bus.EventBus {
	return s.eventbus
}

func (s *ServiceFacade) Settings() *settings.Settings {
	return s.settings
}

func (s *ServiceFacade) PkgService() *pkg.TypstPkgService {
	return s.pkgService
}

func (s *ServiceFacade) Workspace() *WorkspaceService {
	return s.workspaceSrv
}

func (s *ServiceFacade) Bibliography() *BibliographyService {
	return s.bibliographySrv
}

// History returns the older versions of the files. It is never nil.
func (s *ServiceFacade) History() *history.Store { return s.app.history }

// References returns the references of the current project. It is never nil.
func (s *ServiceFacade) References() *ReferenceService {
	return s.referenceSrv
}

func (s *ServiceFacade) WindowService() *WindowService {
	return s.windowSrv
}

func (s *ServiceFacade) InitFileChooser(builder func() *explorer.FileChooser) {
	s.fileChooserBuilder = builder
}

func (s *ServiceFacade) FileChooser() *explorer.FileChooser {
	return s.fileChooserBuilder()
}

func (s *ServiceFacade) SetViewManager(vm view.ViewManager) {
	s.vm = vm
}

func (s *ServiceFacade) RequestSwitch(intent view.Intent) {
	s.vm.RequestSwitch(intent)
}

func (s *ServiceFacade) RefreshWindow() {
	s.vm.Invalidate()
}

// Close stops the services of the window.
func (s *ServiceFacade) Close(ctx context.Context) {
	s.CloseProject()
	s.app.remove(s)
	s.closing.Wait()

	s.workspaceSrv.Close()
	s.windowSrv.Shutdown()
	s.windowSrv.Wait()
	if s.closed != nil {
		s.closed()
	}
	log.Println("service down")
}

// OnShow sets the function which brings the window to the front, and opens a file or a
// folder in it.
func (s *ServiceFacade) OnShow(show func(path string)) { s.show = show }

// OpenWindow opens another window, with a file or a folder if path is not empty.
func (s *ServiceFacade) OpenWindow(path string) { s.app.OpenWindow(path) }

// ShowProject shows path in the window which has opened its project, see
// [Application.ShowProject].
func (s *ServiceFacade) ShowProject(path string) bool { return s.app.ShowProject(path) }

// ClaimProject has to be called before a project is opened. It returns false if the
// project is open in another window.
func (s *ServiceFacade) ClaimProject(dir string) bool { return s.app.claim(s, dir) }

// CloseProject stops everything which belongs to the project. The editors must be closed
// before.
func (s *ServiceFacade) CloseProject() {
	if s.currentProjectDir == "" {
		return
	}
	dir := s.currentProjectDir
	s.currentProjectDir = "" // an agent which is still starting is stopped, too
	s.stopProject(dir)
	s.Workspace().CloseWorkspace()
	s.app.release(s)
}

// stopProject stops the services of a project. The agent may need some time, so
// that is done in the background.
func (s *ServiceFacade) stopProject(dir string) {
	s.sourceJump.Store(nil)
	s.grammarSrv.Stop()
	if s.bibliographySrv != nil {
		s.bibliographySrv.Close()
		s.bibliographySrv = nil
	}
	// This stops the preview, too.
	lsp.StopLsp(dir)
	s.previewSrv = nil

	s.acpMu.Lock()
	manager, mcpServer := s.acpSessionManager, s.mcpServer
	s.acpSessionManager, s.mcpServer = nil, nil
	s.acpMu.Unlock()
	if manager == nil && mcpServer == nil {
		return
	}
	s.closing.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if manager != nil {
			manager.Close(ctx)
		}
		if mcpServer != nil {
			mcpServer.Shutdown(ctx)
		}
	})
}

func (s *ServiceFacade) SetProjectDir(dir string) {
	if dir == "" {
		return
	}

	previous := s.currentProjectDir
	s.currentProjectDir = dir
	if previous != "" {
		s.stopProject(previous)
	}

	s.Workspace().SwitchWorkspace(s.currentProjectDir)
	s.bibliographySrv = NewBibliographyService(s.currentProjectDir, s.pkgService.TpixClient())

	// init executable lookup path.
	lsp.SetupCmdBuilder(s.settings.General().ExternalTinymist)
	typst.SetupCmdBuilder(s.settings.General().ExternalTypst)

	// connect to LSP server in an eager way.
	client := lsp.GetLspClient(s.currentProjectDir, s.Settings())
	s.streamServerLog(client)
	client.OnCompileStatusChanged(s.RefreshWindow)
	client.OnDiagnosticsChanged(s.RefreshWindow)
	s.sourceJump.Store(nil)
	client.OnSourceJump(func(jump lsp.SourceJump) {
		s.sourceJump.Store(&jump)
		s.RefreshWindow()
	})

	s.grammarSrv.Start(s.currentProjectDir, s.settings.Grammar())

	previewMode := lsp.PreviewMode(s.Workspace().LoadWorkspaceSettings().PreviewMode)
	if previewMode == "" {
		previewMode = lsp.DocumentPreviewMode
	}

	// Settings are only accessed by the UI goroutine.
	partialRender := s.settings.Lsp().EnablePartialRenderPreview
	previewSrv := lsp.NewPreviwService(client)
	s.previewSrv = previewSrv
	// The preview always compiles the entry file pinned by the user, if any.
	s.previewSrv.SetPinnedMainFileProvider(s.Workspace().EntryFile)
	go func() {
		previewSrv.Start(context.Background(),
			lsp.PreviewOptions{
				Mode:          previewMode,
				InvertColor:   "never",
				PartialRender: partialRender,
			}, nil)
		// The preview may already be waiting for the server.
		if s.vm != nil {
			s.RefreshWindow()
		}
	}()
}

// streamServerLog reads the log of the language server, which must not fill up its pipe.
func (s *ServiceFacade) streamServerLog(client *lsp.Client) {
	if s.settings.Lsp().EnableLSPLogs != 0 {
		client.SetServreLogStreamer(s.consoleState)
	} else {
		client.SetServreLogStreamer(io.Discard)
	}
}

// Installer installs the executables Acribo depends on.
func (s *ServiceFacade) Installer() *toolchain.Installer { return s.app.installer }

// FindComponent returns the path of an executable, or an empty string if it is missing.
func (s *ServiceFacade) FindComponent(id toolchain.ID) string {
	custom := ""
	switch id {
	case toolchain.Typst:
		custom = s.settings.General().ExternalTypst
	case toolchain.Tinymist:
		custom = s.settings.General().ExternalTinymist
	case toolchain.Harper:
		custom = s.settings.Grammar().HarperPath
	}
	return toolchain.Get(id).Find(custom)
}

// UseComponent starts to use an executable after it is installed. It has to be called by the
// UI goroutine.
func (s *ServiceFacade) UseComponent(id toolchain.ID) {
	switch id {
	case toolchain.Typst:
		typst.SetupCmdBuilder(s.settings.General().ExternalTypst)
	case toolchain.Tinymist:
		lsp.SetupCmdBuilder(s.settings.General().ExternalTinymist)
		if lsp.StartLsp(s.currentProjectDir, s.settings) {
			s.streamServerLog(lsp.GetLspClient(s.currentProjectDir, s.settings))
			s.RestartPreview(context.Background(), s.RefreshWindow)
		}
	case toolchain.Harper:
		s.grammarSrv.Configure(s.settings.Grammar())
	}
}

func (s *ServiceFacade) RestartPreview(ctx context.Context, onFinish func()) {
	if s.previewSrv == nil {
		return
	}

	previewMode := lsp.PreviewMode(s.Workspace().LoadWorkspaceSettings().PreviewMode)
	if previewMode == "" {
		previewMode = lsp.DocumentPreviewMode
	}

	previewSrv, projectDir := s.previewSrv, s.currentProjectDir
	partialRender := s.settings.Lsp().EnablePartialRenderPreview
	go func() {
		previewSrv.Start(context.Background(),
			lsp.PreviewOptions{
				Mode:          previewMode,
				ProjectRoot:   projectDir,
				InvertColor:   "never",
				PartialRender: partialRender,
			}, onFinish)
	}()
}

// TakeSourceJump returns the source position of the last click in the preview, or nil
// if there is no new one.
func (s *ServiceFacade) TakeSourceJump() *lsp.SourceJump {
	return s.sourceJump.Swap(nil)
}

func (s *ServiceFacade) PreviewService() *lsp.PreviewService {
	return s.previewSrv
}

// Grammar returns the grammar checker. It is never nil.
func (s *ServiceFacade) Grammar() *lsp.GrammarService {
	return s.grammarSrv
}

func (s *ServiceFacade) CurrentProjectDir() string {
	return s.currentProjectDir
}

// EntryFile returns the absolute path of the entry file pinned for preview and
// export, or an empty string if no entry file is pinned.
func (s *ServiceFacade) EntryFile() string {
	return s.Workspace().EntryFile()
}

// ActiveDocumentFile returns the file edited by the current view, or an empty
// string when the current view is not an editor.
func (s *ServiceFacade) ActiveDocumentFile() string {
	if s.vm == nil {
		return ""
	}

	cv := s.vm.CurrentView()
	if cv == nil {
		return ""
	}

	provider, ok := cv.(mcp.ActiveDocProvider)
	if !ok {
		return ""
	}

	return provider.GetActiveDocument().File
}

// SetEntryFile pins relPath, a file path relative to the project root, as the
// entry file used by preview and export. An empty path unpins the entry file.
func (s *ServiceFacade) SetEntryFile(relPath string) error {
	err := s.Workspace().SetEntryFile(relPath)
	if err != nil {
		return err
	}

	// Tell the language server to compile the pinned entry file from now on.
	// Pinning makes tinymist ignore the focused document, and unpinning makes it
	// follow the focused document again.
	if s.previewSrv != nil {
		entryFile, previewSrv := s.Workspace().EntryFile(), s.previewSrv
		go func() {
			if err := previewSrv.PinMain(context.Background(), entryFile); err != nil {
				log.Println(err)
			}
		}()
	}

	return nil
}

func (s *ServiceFacade) Console() *console.ConsoleState {
	return s.consoleState
}

// newMcpServer starts the built-in MCP server for the agent of the current project.
func (s *ServiceFacade) newMcpServer() *agent.McpServer {
	serverPort := 0
	useStaticPort := s.settings.AcpAgent().UseStaticMcpPort == 1
	if useStaticPort {
		serverPort = staticMcpServerPort
	}
	server := agent.NewMcpServer(serverPort)

	client := lsp.GetLspClient(s.currentProjectDir, s.Settings())

	// compilerTool := mcp.TypstCompilerHandler(s.CurrentProjectDir(), s.Settings().Typst())
	// agent.AddMcpTool(server, mcp.TypstCompilerTool, compilerTool)
	activeDocQuerier := func() *mcp.ActiveDocument {
		if s.vm == nil {
			return nil
		}
		cv := s.vm.CurrentView()
		if cv == nil {
			return nil
		}
		if provider, ok := cv.(mcp.ActiveDocProvider); ok {
			doc := provider.GetActiveDocument()
			return &doc
		}
		return nil
	}
	editorToolSrv := mcp.NewEditorMcpService(s.currentProjectDir, s.settings, client, s.previewSrv, s.eventbus, activeDocQuerier)
	server.RegisterToolProvider(editorToolSrv)

	pkgToolSrv := mcp.NewPackageMcpService(s.currentProjectDir, s.PkgService().TpixClient(), s.PkgService())
	server.RegisterToolProvider(pkgToolSrv)
	server.RegisterResourceProvider(pkgToolSrv)

	server.Run()
	return server
}

func listMcpServer(server *agent.McpServer) []acp.McpServer {
	mcpServers := make([]acp.McpServer, 0)

	// built-in mcp server
	ip, port := server.Addr()
	mcpServers = append(mcpServers, acp.McpServer{
		Http: &acp.McpServerHttpInline{
			Name:    agent.ServerName,
			Type:    "http",
			Url:     fmt.Sprintf("http://%s:%d", ip, port),
			Headers: []acp.HttpHeader{},
		},
	})

	return mcpServers
}

func (s *ServiceFacade) StartACPSession(ctx context.Context, projectDir string) (*agent.ACPSession, error) {
	as := s.settings.AcpAgent()

	s.acpMu.Lock()
	mgr := s.acpSessionManager
	// If the configured agent changed, stop the running one.
	if mgr != nil && !configEqual(mgr.Config(), as) {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := mgr.Close(closeCtx); err != nil {
			log.Printf("close old ACP session manager: %v", err)
		}
		s.acpSessionManager = nil
		mgr = nil
		log.Println("agent config changed, restarting session manager...")
	}
	s.acpMu.Unlock()

	if mgr == nil {
		if err := s.startAcpSessionManager(ctx); err != nil {
			return nil, err
		}
		s.acpMu.Lock()
		mgr = s.acpSessionManager
		s.acpMu.Unlock()
	}

	return mgr.NewSession(ctx, projectDir)
}

func configEqual(a agent.AgentConfig, as *settings.AcpAgentSettings) bool {
	return a.Name == as.AgentName && a.Cmd == as.Cmd && strings.Join(a.Args, " ") == as.Args && strings.Join(a.Env, " ") == as.Env
}

func (s *ServiceFacade) CloseACPSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	if s.acpSessionManager == nil {
		return nil
	}

	return s.acpSessionManager.CloseSession(ctx, sessionID)
}

// defaultAgentConfig is the fallback when no agent is configured.
var defaultAgentConfig = agent.AgentConfig{
	Name: "Claude Code",
	Cmd:  "npx",
	Args: []string{"-y", "@agentclientprotocol/claude-agent-acp@0.50.0"},
}

func (s *ServiceFacade) buildAgentConfig() agent.AgentConfig {
	as := s.settings.AcpAgent()
	if as.Cmd == "" {
		return defaultAgentConfig
	}
	return agent.AgentConfig{
		Name: as.AgentName,
		Cmd:  as.Cmd,
		Args: strings.Fields(as.Args),
		Env:  strings.Fields(as.Env),
	}
}

func (s *ServiceFacade) startAcpSessionManager(ctx context.Context) error {
	cwd := s.CurrentProjectDir()
	if cwd == "" {
		return errors.New("No project dir is open")
	}

	childCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// start the mcp server
	s.acpMu.Lock()
	previous := s.mcpServer
	s.mcpServer = nil
	s.acpMu.Unlock()
	if previous != nil {
		previous.Shutdown(ctx)
	}
	server := s.newMcpServer()

	mgr := agent.NewSessionManager(listMcpServer(server))

	// Setting env ACP_DEBUG=1 will turn Acribo into ACP debug mode.
	acpDebug := os.Getenv("ACP_DEBUG") == "1"
	agentConfig := s.buildAgentConfig()

	// stream agent logs(usually streamed via stderr) to console. Some agents like Cline
	// write Device-auth flow guide to the console log stream, so user can complete the authentication flow.
	if err := mgr.Start(childCtx, agentConfig, acpDebug, s.consoleState); err != nil {
		server.Shutdown(ctx)
		return err
	}

	s.acpMu.Lock()
	closed := s.CurrentProjectDir() != cwd
	if !closed {
		s.acpSessionManager, s.mcpServer = mgr, server
	}
	s.acpMu.Unlock()
	if closed {
		// The project was switched in the meantime.
		mgr.Close(context.Background())
		server.Shutdown(context.Background())
		return errors.New("The project was closed")
	}
	return nil
}

func (s *ServiceFacade) AcpSessionManager() *agent.SessionManager {
	if s.acpSessionManager != nil {
		return s.acpSessionManager
	}

	childCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	err := s.startAcpSessionManager(childCtx)
	if err != nil {
		log.Println("start ACP session manager failed: ", err)
		return nil
	}

	return s.acpSessionManager
}

func (s *ServiceFacade) Authenticated() bool {
	return s.settings.Tpix().ApiKey != ""
}
