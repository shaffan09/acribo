package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"acribo/service/bus"
	"acribo/utils"
	"acribo/widgets/filetree"
	"github.com/fsnotify/fsnotify"
	bolt "go.etcd.io/bbolt"
)

type WorkspaceSettings struct {
	// preview mode: document|slide
	PreviewMode string `json:"preview_mode"`
	// EntryFile is the entry file pinned by the user for preview and export.
	// It is a path relative to the project root. Empty means no entry file is
	// pinned, in which case the focused document is used.
	EntryFile string `json:"entry_file,omitempty"`
	// WordGoals are the numbers of words to reach by file. The paths are relative to the
	// project root, with slashes.
	WordGoals map[string]int `json:"word_goals,omitempty"`
}

type GitRepoState struct {
	// Revision changes with the branch and the changed files.
	Revision int
	// current git branch
	Branch      string
	Changes     []utils.GitFileChange
	AllBranches []utils.BranchInfo
}

type WorkspaceState struct {
	Path         string
	RelPath      string
	LastAccessAt time.Time
	TreeState    *filetree.TreeState
	OpenedFiles  []string
}

type AppState struct {
	WindowSize []int
}

// workspaceStore keeps the state of the projects and the application. It is shared by all
// windows, as the database can be opened only once.
type workspaceStore struct {
	db            *bolt.DB
	stateIndex    *utils.Bucket[utils.SKey, WorkspaceState]
	appStateIndex *utils.Bucket[utils.SKey, AppState]

	mu sync.Mutex
	// recent caches all projects, the last opened one first. It is nil if it is outdated.
	recent []WorkspaceState
}

func newWorkspaceStore(dataDir string) *workspaceStore {
	db := openDB(filepath.Join(dataDir, "recent.db"))
	return &workspaceStore{
		db:            db,
		stateIndex:    utils.NewBucket[utils.SKey]("recent-projects", db, &utils.JsonEncoder[WorkspaceState]{}),
		appStateIndex: utils.NewBucket[utils.SKey]("app-state", db, &utils.JsonEncoder[AppState]{}),
	}
}

func (st *workspaceStore) Close() {
	if err := st.db.Close(); err != nil {
		log.Println("close database failed: ", err)
	}
}

func (st *workspaceStore) save(project WorkspaceState) {
	st.stateIndex.Save(utils.SKey(project.Path), project)
	st.mu.Lock()
	defer st.mu.Unlock()
	st.recent = nil
}

// WorkspaceService manages the project of a window.
type WorkspaceService struct {
	store            *workspaceStore
	currentWorkspace WorkspaceState

	appState AppState
	// mu guards the switching/reading of currentWorkspace as well as the
	// workspace settings file accessors.
	mu sync.Mutex
	// entryFile caches the absolute path of the entry file pinned for preview
	// and export. It is refreshed whenever the workspace or the pin changes,
	// because the file tree asks for it on every frame.
	entryFile string

	fileWatcher *WorkspaceFileWatcher
	eventBus    *bus.EventBus

	gitRepoState *GitRepoState
	// gitDir is the folder with the data of the watched repository.
	gitDir string
	gitMu  sync.Mutex
	// gitUpdate is held while the state is read, so that an older one is never the last.
	gitUpdate sync.Mutex

	gitDebounceTimer *time.Timer
	gitRepoDirty     atomic.Bool
}

const gitDebounceInterval = 500 * time.Millisecond

func newWorkspaceService(store *workspaceStore, eventBus *bus.EventBus) *WorkspaceService {
	return &WorkspaceService{
		store:        store,
		fileWatcher:  NewWorkspaceFileWatcher(eventBus),
		eventBus:     eventBus,
		gitRepoState: &GitRepoState{},
	}
}

// SwitchWorkspace switches projects.
func (rp *WorkspaceService) SwitchWorkspace(projectDir string) {
	rp.mu.Lock()
	lastWorkspaceDir := rp.currentWorkspace.Path

	// restore or build states for the new workspace.
	project, err := rp.store.stateIndex.Get(utils.SKey(projectDir))
	if err == nil {
		rp.currentWorkspace = project
		rp.currentWorkspace.LastAccessAt = time.Now()
	} else {
		rp.currentWorkspace = WorkspaceState{Path: projectDir, LastAccessAt: time.Now()}
	}
	rp.store.save(rp.currentWorkspace)
	rp.entryFile = rp.resolveEntryFileLocked()
	rp.mu.Unlock()

	// unwatch last git repo if it is a git repo.
	if lastWorkspaceDir != "" {
		rp.unwatchGitRepo()
	}

	rp.gitMu.Lock()
	rp.gitRepoState = &GitRepoState{}
	rp.gitMu.Unlock()
	rp.startGit(projectDir)
}

func (rp *WorkspaceService) startGit(projectDir string) {
	if rp.updateGitRepoState(projectDir); rp.GitRepo().Branch != "" {
		rp.watchGitRepo()
	}
}

// CreateGitRepo creates a repository in the folder of the project.
func (rp *WorkspaceService) CreateGitRepo() error {
	rp.mu.Lock()
	dir := rp.currentWorkspace.Path
	rp.mu.Unlock()
	if dir == "" || rp.GitRepo().Branch != "" {
		return nil
	}
	if err := utils.GitInit(dir); err != nil {
		return err
	}
	rp.startGit(dir)
	return nil
}

// RefreshGitRepo reads the state of the repository again. New files are not noticed otherwise.
func (rp *WorkspaceService) RefreshGitRepo() {
	rp.mu.Lock()
	dir := rp.currentWorkspace.Path
	rp.mu.Unlock()
	if dir != "" {
		rp.updateGitRepoState(dir)
	}
}

// CloseWorkspace closes the project.
func (rp *WorkspaceService) CloseWorkspace() {
	rp.mu.Lock()
	dir := rp.currentWorkspace.Path
	rp.currentWorkspace = WorkspaceState{}
	rp.entryFile = ""
	rp.mu.Unlock()
	if dir != "" {
		rp.unwatchGitRepo()
	}

	rp.gitMu.Lock()
	defer rp.gitMu.Unlock()
	if rp.gitDebounceTimer != nil {
		rp.gitDebounceTimer.Stop()
	}
	rp.gitRepoState = &GitRepoState{}
}

func (rp *WorkspaceService) SaveSnapshot(treeState *filetree.TreeState, openedFiles []string) {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	if rp.currentWorkspace.Path == "" {
		return
	}
	rp.currentWorkspace.TreeState = treeState
	rp.currentWorkspace.OpenedFiles = openedFiles
	rp.store.save(rp.currentWorkspace)
}

func (rp *WorkspaceService) Current() *WorkspaceState {
	return &rp.currentWorkspace
}

func (rp *WorkspaceService) GetHistory(maxSize int) []WorkspaceState {
	rp.store.mu.Lock()
	defer rp.store.mu.Unlock()
	if recent := rp.store.recent; recent != nil {
		return recent[:min(len(recent), maxSize)]
	}

	all, err := rp.store.stateIndex.GetAll()
	if err != nil {
		log.Println("get recent projects failed: ", err)
		return nil
	}

	slices.SortFunc(all, func(a, b WorkspaceState) int {
		return -a.LastAccessAt.Compare(b.LastAccessAt)
	})

	rp.shortenPaths(&all)
	rp.store.recent = all

	return all[:min(len(all), maxSize)]
}

func (rp *WorkspaceService) shortenPaths(all *[]WorkspaceState) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}
	homeDir = filepath.Clean(homeDir)

	for idx := range *all {
		projectPath := (*all)[idx].Path
		if strings.HasPrefix(projectPath, homeDir) {
			relPath, err := filepath.Rel(homeDir, projectPath)
			if err != nil {
				log.Printf("Error calculating relative path: %v\n", err)
			} else {
				(*all)[idx].RelPath = filepath.Join("~", relPath)
			}
		}
	}
}

var appStateKey = utils.SKey("app-state")

func (rp *WorkspaceService) RememberWindowSize(x, y int) {
	if x <= 0 || y <= 0 {
		return
	}

	rp.appState.WindowSize = []int{x, y}
}

func (rp *WorkspaceService) GetAppState() *AppState {
	if rp.appState.WindowSize == nil {
		appState, err := rp.store.appStateIndex.Get(appStateKey)
		if err != nil {
			return nil
		}
		rp.appState.WindowSize = appState.WindowSize
	}

	return &rp.appState
}

func (rp *WorkspaceService) Close() {
	if rp.appState.WindowSize != nil {
		rp.store.appStateIndex.Save(appStateKey, rp.appState)
	}

	if rp.fileWatcher != nil {
		rp.fileWatcher.Close()
	}

	if rp.gitDebounceTimer != nil {
		rp.gitDebounceTimer.Stop()
	}
}

// LoadWorkspaceSettings lookup settings.json in $projectDir/.acribo/settings.json
// and deserialize the json to WorkspaceSettings
// The settings file is tiny and read rarely, so it is read on every call
// instead of being cached. Caching it would require invalidating the cache on
// every workspace switch and every write.
func (rp *WorkspaceService) LoadWorkspaceSettings() WorkspaceSettings {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	return rp.loadWorkspaceSettingsForPath(rp.currentWorkspace.Path)
}

func (rp *WorkspaceService) loadWorkspaceSettingsForPath(projectDir string) WorkspaceSettings {
	if projectDir == "" {
		return WorkspaceSettings{}
	}

	settingsFile, err := projectDataFile(projectDir, "settings.json")
	if err != nil {
		log.Printf("create .acribo directory failed: %v", err)
		return WorkspaceSettings{}
	}

	data, err := os.ReadFile(settingsFile)
	if err != nil {
		if os.IsNotExist(err) {
			return WorkspaceSettings{}
		}
		log.Printf("read workspace settings failed: %v", err)
		return WorkspaceSettings{}
	}

	var settings WorkspaceSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		log.Printf("parse workspace settings failed: %v", err)
		return WorkspaceSettings{}
	}

	return settings
}

func (rp *WorkspaceService) saveWorkspaceSettingForPath(projectDir string, setting WorkspaceSettings) {
	if projectDir == "" {
		return
	}

	settingsFile, err := projectDataFile(projectDir, "settings.json")
	if err != nil {
		log.Printf("create .acribo directory failed: %v", err)
		return
	}

	data, err := json.MarshalIndent(setting, "", "  ")
	if err != nil {
		log.Printf("serialize workspace settings failed: %v", err)
		return
	}

	err = os.WriteFile(settingsFile, data, 0644)
	if err != nil {
		log.Printf("write workspace settings failed: %v", err)
	}
}

func (rp *WorkspaceService) SetPreviewMode(mode string) {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	projectDir := rp.currentWorkspace.Path
	if projectDir == "" {
		return
	}

	settings := rp.loadWorkspaceSettingsForPath(projectDir)
	settings.PreviewMode = mode
	rp.saveWorkspaceSettingForPath(projectDir, settings)
}

// WordGoal returns the number of words which the user wants to write in a file, or zero.
func (rp *WorkspaceService) WordGoal(path string) int {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	relPath, ok := rp.relativeLocked(path)
	if !ok {
		return 0
	}
	return rp.loadWorkspaceSettingsForPath(rp.currentWorkspace.Path).WordGoals[relPath]
}

// SetWordGoal saves the goal of a file. Zero removes it.
func (rp *WorkspaceService) SetWordGoal(path string, words int) {
	rp.changeWordGoals(path, func(goals map[string]int, relPath string) {
		if words > 0 {
			goals[relPath] = words
		} else {
			delete(goals, relPath)
		}
	})
}

// RenameWordGoals keeps the goals of a file or folder which was renamed.
func (rp *WorkspaceService) RenameWordGoals(oldPath, newPath string) {
	rp.changeWordGoals(oldPath, func(goals map[string]int, from string) {
		to, ok := rp.relativeLocked(newPath)
		if !ok {
			return
		}
		for path, words := range maps.Clone(goals) {
			if rest, ok := strings.CutPrefix(path, from); ok && (rest == "" || rest[0] == '/') {
				delete(goals, path)
				goals[to+rest] = words
			}
		}
	})
}

func (rp *WorkspaceService) changeWordGoals(path string, change func(goals map[string]int, relPath string)) {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	relPath, ok := rp.relativeLocked(path)
	if !ok {
		return
	}
	settings := rp.loadWorkspaceSettingsForPath(rp.currentWorkspace.Path)
	goals := maps.Clone(settings.WordGoals)
	if goals == nil {
		goals = map[string]int{}
	}
	change(goals, relPath)
	if maps.Equal(goals, settings.WordGoals) {
		return
	}
	settings.WordGoals = goals
	rp.saveWorkspaceSettingForPath(rp.currentWorkspace.Path, settings)
}

// relativeLocked returns the path in the project with slashes. rp.mu must be held.
func (rp *WorkspaceService) relativeLocked(path string) (string, bool) {
	if rp.currentWorkspace.Path == "" {
		return "", false
	}
	relPath, err := filepath.Rel(rp.currentWorkspace.Path, path)
	if err != nil || !filepath.IsLocal(relPath) {
		return "", false
	}
	return filepath.ToSlash(relPath), true
}

// EntryFile returns the absolute path of the entry file pinned for preview and
// export. It returns an empty string when no entry file is pinned or when the
// pinned file does not exist anymore.
func (rp *WorkspaceService) EntryFile() string {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	return rp.entryFile
}

// resolveEntryFileLocked returns the absolute path of the pinned entry file, or
// an empty string when no entry file is pinned or when the pinned file does not
// exist anymore. bs.mu must be held.
func (rp *WorkspaceService) resolveEntryFileLocked() string {
	if rp.currentWorkspace.Path == "" {
		return ""
	}

	settings := rp.loadWorkspaceSettingsForPath(rp.currentWorkspace.Path)
	if settings.EntryFile == "" {
		return ""
	}

	entryFile := filepath.Join(rp.currentWorkspace.Path, settings.EntryFile)
	if exists, isDir := utils.CheckFileExists(entryFile); !exists || isDir {
		return ""
	}

	return entryFile
}

// SetEntryFile pins relPath, a file path relative to the project root, as the
// entry file for preview and export. Passing an empty path unpins the entry
// file, so preview and export follow the focused document again.
func (rp *WorkspaceService) SetEntryFile(relPath string) error {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	projectDir := rp.currentWorkspace.Path
	if projectDir == "" {
		return errors.New("no project is opened")
	}

	if relPath != "" {
		relPath = filepath.Clean(relPath)
		if !filepath.IsLocal(relPath) {
			return fmt.Errorf("invalid entry file: %s", relPath)
		}

		exists, isDir := utils.CheckFileExists(filepath.Join(projectDir, relPath))
		if !exists || isDir {
			return fmt.Errorf("entry file does not exist: %s", relPath)
		}
	}

	settings := rp.loadWorkspaceSettingsForPath(projectDir)
	settings.EntryFile = relPath
	rp.saveWorkspaceSettingForPath(projectDir, settings)
	rp.entryFile = rp.resolveEntryFileLocked()

	return nil
}

func (rp *WorkspaceService) WatchFile(path string) error {
	if rp.fileWatcher == nil {
		return nil
	}

	return rp.fileWatcher.WatchFile(path)
}

func (rp *WorkspaceService) UnwatchFile(path string) error {
	if rp.fileWatcher == nil {
		return nil
	}

	return rp.fileWatcher.UnwatchFile(path)
}

// watchGitRepo watches git branch switching, staging, etc., and emits events
// via eventbus. Editors or other components subscribe to these events to update
// their states.
func (rp *WorkspaceService) watchGitRepo() {
	if rp.currentWorkspace.Path == "" {
		return
	}

	workspaceRoot := rp.currentWorkspace.Path
	// The project can be in a folder of the repository.
	gitDir, err := utils.GitDir(workspaceRoot)
	if err != nil {
		log.Println("find git repo failed: ", err)
		return
	}
	log.Println("watch git repo: ", gitDir)
	rp.gitMu.Lock()
	rp.gitDir = gitDir
	rp.gitMu.Unlock()
	rp.fileWatcher.setGitDir(gitDir)

	if err := rp.WatchFile(filepath.Join(gitDir, "HEAD")); err != nil {
		log.Println("watch git branch switch failed: ", err)
		return
	}

	if err := rp.WatchFile(filepath.Join(gitDir, "index")); err != nil {
		// There is no index before the first file is added.
		log.Println("watch git staging failed: ", err)
	}

	// watch for event bus events:
	rp.eventBus.Subscribe(rp, "workspace.gitrepo.changed", `git\..*`, func(topic string, data interface{}) {
		go rp.updateGitRepoState(workspaceRoot)
	})

	rp.eventBus.Subscribe(rp, "workspace.gitrepo.files", `workspace\.file\.changed`, func(topic string, data interface{}) {
		rp.scheduleGitUpdate()
	})

}

func (rp *WorkspaceService) unwatchGitRepo() {
	rp.gitMu.Lock()
	gitDir := rp.gitDir
	rp.gitDir = ""
	rp.gitMu.Unlock()
	if gitDir != "" {
		for _, name := range []string{"HEAD", "index"} {
			err := rp.UnwatchFile(filepath.Join(gitDir, name))
			if err != nil && !errors.Is(err, fsnotify.ErrNonExistentWatch) {
				log.Println("unwatch file failed: ", err)
			}
		}
		rp.fileWatcher.setGitDir("")
	}

	rp.eventBus.Unsubscribe(rp)
}

func (rp *WorkspaceService) updateGitRepoState(workspaceRoot string) {
	rp.gitUpdate.Lock()
	defer rp.gitUpdate.Unlock()
	branch, err := utils.CurrentGitBranch(workspaceRoot)
	if err != nil {
		return
	}

	if branch == "" {
		// Detached HEAD (tag, remote branch, or bare commit) —
		// resolve to a human-readable name so the indicator stays
		// visible and the user can still switch to a real branch.
		branch = utils.HeadRefName(workspaceRoot)
	}

	allBranches, _ := utils.ListGitBranches(workspaceRoot)

	newState := &GitRepoState{
		Branch:      branch,
		Changes:     utils.GitRepoStatus(workspaceRoot),
		AllBranches: allBranches,
	}

	rp.mu.Lock()
	current := rp.currentWorkspace.Path
	rp.mu.Unlock()
	if workspaceRoot != current {
		return // The project was closed in the meantime.
	}

	rp.gitMu.Lock()
	newState.Revision = rp.gitRepoState.Revision
	changed := !reflect.DeepEqual(newState, rp.gitRepoState)
	if changed {
		if newState.Branch != rp.gitRepoState.Branch || !reflect.DeepEqual(newState.Changes, rp.gitRepoState.Changes) {
			newState.Revision++
		}
		rp.gitRepoState = newState
	}
	rp.gitMu.Unlock()
	if changed {
		rp.eventBus.Emit(bus.TopicRepositoryUpdated, nil)
	}
}

func (rp *WorkspaceService) GitRepo() GitRepoState {
	rp.gitMu.Lock()
	defer rp.gitMu.Unlock()
	return *rp.gitRepoState
}

// scheduleGitUpdate debounces workspace file changes so we only run
// expensive git commands (status, for-each-ref) once after changes settle.
func (rp *WorkspaceService) scheduleGitUpdate() {
	rp.gitRepoDirty.Store(true)

	rp.gitMu.Lock()
	defer rp.gitMu.Unlock()

	if rp.gitDebounceTimer != nil {
		rp.gitDebounceTimer.Stop()
	}
	rp.gitDebounceTimer = time.AfterFunc(gitDebounceInterval, func() {
		if rp.gitRepoDirty.CompareAndSwap(true, false) {
			go rp.updateGitRepoState(rp.currentWorkspace.Path)
		}
	})
}

func openDB(dbFile string) *bolt.DB {
	baseDir := filepath.Dir(dbFile)
	err := os.MkdirAll(baseDir, 0700)
	if err != nil {
		log.Fatal(err)
	}

	// It will be created if it doesn't exist.
	db, err := bolt.Open(dbFile, 0600, &bolt.Options{Timeout: 1 * time.Second})
	if err != nil {
		log.Fatal(err)
	}

	// don't forget to close it if needed
	return db
}
