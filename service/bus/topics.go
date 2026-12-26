package bus

const (
	TopicSettingsUpdated      = "settings.updated"
	TopicStatusbarNotifyEvent = "statusbar.notification"
	TopicProjectSwitched      = "project.switched"
	// request to create a new project.
	TopicProjectCreate        = "project.create"
	TopicWorkspaceFileChanged = "workspace.file.changed"
	TopicGitBranchChanged     = "git.branch.changed"
	TopicGitFileStaged        = "git.file.staged"
	// TopicRepositoryUpdated is emitted after the state of the Git repository was read.
	TopicRepositoryUpdated = "repository.updated"
	TopicPreviewToggle     = "preview.toggle" // for agent tool
	// an executable is installed, or that has failed. The data is a ComponentEvent.
	TopicComponentInstalled = "component.installed"
	// request to show the errors and warnings.
	TopicShowProblems = "problems.show"
)

type FileChangedEvent struct {
	Path string
}

type ComponentEvent struct {
	ID  string // see the toolchain package
	Err error
}

var allTopics = []string{
	TopicSettingsUpdated,
	TopicStatusbarNotifyEvent,
	TopicProjectSwitched,
	TopicProjectCreate,
	TopicWorkspaceFileChanged,
	TopicGitBranchChanged,
	TopicGitFileStaged,
	TopicRepositoryUpdated,
	TopicPreviewToggle,
	TopicComponentInstalled,
	TopicShowProblems,
}
