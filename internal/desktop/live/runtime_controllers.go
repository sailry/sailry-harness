package live

import (
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// settingsController owns all Settings-page state and per-domain configuration
// editors previously flattened onto live.Runtime.
type settingsController struct {
	executionSettingFactories []settings.ExecutionSettingFactory
	executionSettings         []settings.ExecutionSetting
	browserConfig             browserSettingsState
	searchSettings            searchSettingsState
	memorySettings            *memorySettingsState
	computerSettings          computerSettingsState
	workspaceSettings         workspaceSettingsState
	suggestionSettings        suggestionSettingsState
	hookSettings              hookSettingsState
	personalInstructions      personalInstructionsState
	// instructionsOwner is the Runtime whose custom prompt the settings page
	// edits, on the local Runtime.
	instructionsOwner  *Runtime
	settingsShown      *Runtime
	settingsGeneration uint64
	settingsPages      []liveSettingsPage
	backupSettings     backupSettingsState
	localModels        localModelState
}

// pluginController owns desktop plugin view, control, card, and package catalog state.
type pluginController struct {
	pluginViews               *pluginViewState
	pluginControlReplacements []shell.PluginControlReplacement
	pluginStatus              map[string]*pluginStatusFeed
	pluginControls            map[string]*pluginControlPresentation
	pluginCards               *pluginCardState
	// pluginCatalog is pluginViewInfos as of pluginCatalogKey.
	pluginCatalog    []protocol.PluginInfo
	pluginCatalogKey pluginCatalogKey
	packages         *packageState
}

// composerController owns per-conversation composer revision, permission, base,
// and catalog projection state.
type composerController struct {
	composerRevisions    map[string]uint64
	composerSaving       map[string]bool
	composerWaiters      map[string][]func(bool)
	composerBases        map[*composer.State]protocol.SessionConfig
	composerPermissions  map[*composer.State]func() protocol.Permission
	composerBaseRevision uint64
	sessionBases         map[*composer.State]*sessionBaseStart
	// composerCatalogs are the composer catalogs by conversation.
	composerCatalogs map[string]*composerCatalog
}

// hostController owns remote Host discovery, saved connections, port forwards,
// and connection reference catalogs.
type hostController struct {
	hosts                map[string]*liveHost
	hostsProjection      hostsProjectionKey
	localHostID          string
	localHostIDNode      protocol.NodeID
	connections          *connectionState
	connectionReferences map[string]*referenceCatalog
	ports                *livePorts
	pickKeyFile          func(func(string))
}

// workspaceController owns project workspace, worktree workflow, terminal tab,
// and background command state.
type workspaceController struct {
	worktreeActions  shell.ConversationWorktreeActions
	projectLocations func(shell.ProjectLocationReader)
	workspaceActions map[string]shell.WorkspaceAction
	workspace        *workspaceState
	resourcePage     resourcePageState
	terminalBinding  *shell.TerminalRuntimeBinding
	commands         *liveCommands
}
