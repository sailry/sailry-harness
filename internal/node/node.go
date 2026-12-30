package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"charm.land/fantasy"
	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/kernel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/memory"
	"github.com/sailry/sailry-harness/internal/node/admission"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/agent/feed"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	agentobs "github.com/sailry/sailry-harness/internal/node/agent/observation"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/files"
	"github.com/sailry/sailry-harness/internal/node/host"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/ports"
	"github.com/sailry/sailry-harness/internal/node/power"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/node/python"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/node/tasks"
	"github.com/sailry/sailry-harness/internal/node/telemetry"
	"github.com/sailry/sailry-harness/internal/node/web"
	"github.com/sailry/sailry-harness/internal/node/wsl"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Node owns one profile, admitted operations and their committed event feed.
type Node struct {
	externalBrowserState
	computerState
	domainEvents     *kernel.EventBus
	lifecycle        *kernel.Kit
	headless         bool
	accessMu         sync.Mutex
	accessObservers  map[*accessObservation]struct{}
	pluginStatus     *pluginStatusService
	auth             *authControls
	plugins          *pluginControls
	dispatch         *dispatchControls
	tasks            *tasks.Supervisor
	network          *link.Link
	syncRuntime      *configurationSyncWorker
	networkUpdate    sync.Mutex
	networkDirectory *networkDirectory
	networkProbes    *networkProbes
	hostSampler      deviceManager
	hostInstalls     *host.Installations
	hostRelease      identity.HostRelease
	hostUpdates      hostUpdateState
	hostEnv          hostEnvironment
	wsl              *wsl.Service
	ports            *ports.Service
	browsers         browserRegistry
	localModels      *localModelControls
	power            *power.Service
	telemetry        *telemetry.Control
	logs             bool
	knowledge        *knowledgeService
	knowledgeAdjust  func(*knowledgeOptions) // replaces model capabilities in tests
	cancel           context.CancelFunc
	web              *workspaceWeb
	transfers        *files.Transfers
	processes        *process.Service
	watches          *workspaceWatches
	modules          moduleapi.Assembly
	productID        string
	projectRoot      string // canonical project-directory boundary, if configured
	environment      process.Environment
	processAfter     func(time.Duration) <-chan time.Time
	locks            workspaceLocks
	keptWorktrees    keptWorktrees
	storageCleanMu   sync.Mutex
	stored           storedFiles
	assetReads       store.ConversationAssetReads
	speech           speechRecognizerCache
	profile          *Profile
	ctx              context.Context
	// admitting orders durable admission writes and their lane enqueue, so
	// queue order is admission order without holding mu across a store write.
	// Stop takes it before mu, so an admission in flight reaches its lane
	// before the lanes can drain.
	admitting         sync.Mutex
	mu                sync.Mutex
	stopped           bool
	lanes             [2]commandLane
	work              sync.WaitGroup
	closed            chan struct{}
	stopDone          chan struct{}
	stopErr           error
	abandoned         atomic.Bool   // shutdown released the profile at its deadline: no collection starts
	grace             time.Duration // replaces shutdownGrace in tests
	agent             *engine.Runtime
	cooldowns         *model.Cooldowns
	modelFactory      func(context.Context, model.Binding) (fantasy.LanguageModel, error)
	forward           func(context.Context, protocol.Request) (link.Admission, error) // sends an import to its paired target
	forwards          atomic.Int32
	forwarding        sync.Map      // request IDs whose forward is in flight
	mediaPoll         time.Duration // interval between video job reads
	feed              *feed.Hub
	providerDirectory providers.Directory
	subscribersMu     sync.Mutex
	subscribers       map[*events]struct{}

	workspace             moduleapi.WorkspaceBindings
	workspaceRuntime      *moduleapi.WorkspaceRuntime
	boundWorkspaceModules map[string]bool
	directoryDiscussions  store.DirectoryDiscussions
	profileServices       profileModuleServices
	stopMemory            func()
	botMarketOnce         sync.Once
	botMarket             *BotMarket
	marketSourcesOnce     sync.Once
	marketSources         *moduleapi.MarketSourceRegistry
	managedModelsMu       sync.RWMutex
	managedModels         map[string]moduleapi.ManagedModelRuntime
}

// commandLane is one ordered queue of admitted jobs and its worker. Project
// effects, which may clone a repository, and session removals, which wait for
// the turns they stop, have their own lane so that they do not delay turns and
// provider commands.
type commandLane struct {
	queue []commandJob
	wake  chan struct{}
	done  chan struct{}
}

const (
	generalLane = iota
	projectLane
)

func projectEffect(kind string) bool {
	return kind == "create_project" || kind == "register_project" || kind == "update_project" || kind == "remove_project"
}

type commandJob struct {
	trace      *commandTrace
	user       protocol.User
	scope      context.Context
	caller     protocol.NodeID
	request    protocol.Request
	body       []byte
	admitted   bool
	completion chan link.Response
	provider   *providers.Prepared
	marketBot  *preparedMarketBot
	roleSkill  protocol.RoleSkill
}

var _ link.Handler = (*Node)(nil)

// Options injects native process and clock boundaries for deterministic owners.
type Options struct {
	// ProjectRoot, when set, restricts project registration to existing local
	// directories in this tree. Empty keeps normal project admission unchanged.
	ProjectRoot         string
	ProductID           string
	Headless            bool
	SeedDefaultRoster   bool
	DefaultRosterLocale string
	MCP                 *mcp.Options
	Python              *python.Options
	DispatchClock       clockwork.Clock
	Network             *link.NetworkScope
	HostDeployment      *host.DeploymentOptions
	HostRelease         identity.HostRelease
	SoftwareVersion     string
	// Model replaces the model transports for scripted turns. Such a Node
	// requests no follow-up suggestions, which are no part of a turn.
	Model       func(context.Context, model.Binding) (fantasy.LanguageModel, error)
	Fetch       web.FetchOptions
	Search      web.SearchOptions
	Environment *process.Environment
	Git         moduleapi.GitOptions
	Process     process.Options
	LocalModels localmodels.Options
	Power       power.Backend
	Telemetry   telemetry.Options
	Assembly    moduleapi.Assembly
	knowledge   func(*knowledgeOptions)
}

func Start(ctx context.Context, path string) (*Node, error) {
	return StartWithOptions(ctx, path, Options{})
}

func StartWithOptions(ctx context.Context, path string, options Options) (*Node, error) {
	if options.ProductID == "" {
		options.ProductID = "harness"
	}
	if !plugins.ValidateName(options.ProductID) {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid execution product ID"}
	}
	if !link.RemoteAvailable {
		if options.Network != nil {
			return nil, moduleUnavailable("remote")
		}
		options.Assembly.DisableConnectionManagement = true
	}
	// Resolve dependencies before opening a profile or running any migrations.
	ordered, err := orderNativeModules(options.Assembly.Modules)
	if err != nil {
		return nil, err
	}
	options.Assembly.Modules = ordered
	options.Assembly, err = moduleapi.Compile(options.Assembly)
	if err != nil {
		return nil, err
	}
	options.Assembly.BundledDefaults = slices.Clone(options.Assembly.BundledDefaults)
	discussions, err := options.Assembly.DirectoryDiscussions()
	if err != nil {
		return nil, err
	}
	if options.ProjectRoot != "" {
		root, err := store.WorkspaceDirectory(options.ProjectRoot)
		if err != nil {
			return nil, fmt.Errorf("project root: %w", err)
		}
		options.ProjectRoot = root
	}
	profile, err := OpenProfileWithSchema(ctx, path, options.Assembly.SchemaDDL()...)
	if err != nil {
		return nil, err
	}
	if err := profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if options.Headless {
			if err := store.MigrateHeadlessPeers(ctx, db); err != nil {
				return err
			}
		}
		if options.SeedDefaultRoster {
			if err := store.EnsureDefaultRosterForLocale(ctx, db, options.DefaultRosterLocale); err != nil {
				return err
			}
		}
		for _, mod := range options.Assembly.Modules {
			if migrator, ok := mod.(moduleapi.ProfileMigrator); ok {
				if err := migrator.MigrateProfile(ctx, db); err != nil {
					return fmt.Errorf("migrate %s: %w", mod.ID(), err)
				}
			}
		}
		if err := admission.Recover(ctx, db); err != nil {
			return err
		}
		_, err := admission.Prune(ctx, db, time.Now())
		return err
	}); err != nil {
		_ = profile.Close()
		return nil, err
	}
	nodeContext, cancel := context.WithCancel(context.WithoutCancel(ctx))
	value := &Node{domainEvents: kernel.NewEventBus(), headless: options.Headless, cancel: cancel, profile: profile, ctx: nodeContext, modules: options.Assembly, productID: options.ProductID, knowledgeAdjust: options.knowledge, closed: make(chan struct{}), stopDone: make(chan struct{}), subscribers: make(map[*events]struct{})}
	if options.Network != nil {
		value.syncRuntime = &configurationSyncWorker{changed: make(chan struct{}, 1), peers: make(chan struct{}, 1), workers: map[protocol.NodeID]*syncPeerWorker{}}
	}
	value.projectRoot = options.ProjectRoot
	value.directoryDiscussions = discussions
	for index := range value.lanes {
		value.lanes[index] = commandLane{wake: make(chan struct{}, 1), done: make(chan struct{})}
	}
	// The keep-awake owner precedes every source of work it counts.
	if err := value.initPower(ctx, options.Power); err != nil {
		cancel()
		_ = profile.Close()
		return nil, err
	}
	value.tasks = tasks.New(nodeContext)
	if err := value.initWorkspace(ctx, options); err != nil {
		cancel()
		_ = profile.Close()
		return nil, err
	}
	// No command is admitted yet, so no upload is between its file and its row.
	value.collectAttachments(ctx)
	value.initPlugins(options.MCP)
	if err := value.initPython(ctx, options.Python); err != nil {
		cancel()
		_ = value.closePlugins()
		_ = value.tasks.Close(context.Background())
		_ = value.closeWorkspace()
		_ = profile.Close()
		return nil, err
	}
	if err := value.initAuth(ctx); err != nil {
		cancel()
		_ = value.closePlugins()
		_ = value.tasks.Close(context.Background())
		_ = value.closeWorkspace()
		_ = profile.Close()
		return nil, err
	}
	value.feed = feed.New(value.ID())
	value.ports = ports.New(nodeContext, ports.Options{})
	value.initExternalBrowser()
	value.networkDirectory = &networkDirectory{}
	value.networkProbes = &networkProbes{permits: make(chan struct{}, 4), now: time.Now}
	value.initHost(options)
	value.dispatch = newDispatchControls(options.DispatchClock)
	value.ctx = value.pluginContext(value.ctx)
	ctx = value.pluginContext(ctx)
	if err := value.initPluginInventory(ctx); err != nil {
		cancel()
		value.closeAuth()
		_ = value.closePlugins()
		_ = value.tasks.Close(context.Background())
		_ = value.closeWorkspace()
		_ = profile.Close()
		return nil, err
	}
	value.cooldowns = model.NewCooldowns()
	value.modelFactory = options.Model
	value.mediaPoll = model.MediaVideoPoll
	options.Telemetry.RetryDirectory = filepath.Join(profile.Ownership.Path, "tmp")
	value.telemetry = newTelemetry(options.Telemetry)
	seed := profile.Identity.SecretKey()
	checkpoint := agentobs.NewResponsesCheckpoint(profile.Ownership.Path, seed)
	clear(seed[:])
	var externalBackends []contract.TurnBackend
	seenBackends := make(map[string]bool)
	appendBackend := func(b contract.TurnBackend) {
		if b == nil {
			return
		}
		if id := b.ID(); id != "" {
			if seenBackends[id] {
				return
			}
			seenBackends[id] = true
		}
		externalBackends = append(externalBackends, b)
	}
	for _, b := range value.modules.TurnBackends {
		appendBackend(b)
	}
	for _, m := range value.modules.Modules {
		if b, ok := m.(contract.TurnBackend); ok {
			appendBackend(b)
		}
	}
	value.agent = engine.New(profile.Store.Node, value.ID(), profile.Ownership.Path, value.feed, value.publish, engine.Options{ResponsesCheckpoint: checkpoint, DirectoryDiscussions: discussions, SystemPrompt: value.modules.SystemPrompt, Cooldowns: value.cooldowns, StopCommands: func(session protocol.SessionID) { value.processes.StopAll(session) }, StopTransient: func(session protocol.SessionID) { value.processes.StopTransient(session) }, Telemetry: value.telemetry, RequestObserver: recordModelRequest, Working: value.power.Hold, Python: value.plugins.python, Model: value.newModel, AuthorizeProvider: value.authorizeTurnProvider, LoadRoutedFollowUp: value.loadRoutedFollowUp, Attachment: value.capturedAttachment, AttachmentBytes: value.transfers.AttachmentBytes, ToolsForTurn: value.workspaceTools, ModelContextForTurn: value.moduleModelContext, HooksForTurn: value.turnHooks, TurnCompletion: value.turnCompletion, OnApprovalPending: value.notifyApprovalPending, ClaimTaskChanged: value.notifyClaimTaskChanged, PluginAvailability: value.checkPluginAvailability, PluginRuntime: value.pluginRuntime(), ToolPresentation: value.moduleToolPresentation, NativeSkills: value.modules.NativeSkillPackages(), PrepareIsolatedWorktree: value.prepareSubagentWorktree, ExternalBackends: externalBackends})
	if err := value.agent.Recover(ctx); err != nil {
		cancel()
		value.closeAuth()
		_ = value.closePlugins()
		_ = value.tasks.Close(context.Background())
		_ = value.closeWorkspace()
		_ = profile.Close()
		return nil, err
	}
	if err := value.initTelemetry(ctx); err != nil {
		cancel()
		value.closeAuth()
		_ = value.closePlugins()
		_ = value.tasks.Close(context.Background())
		_ = value.closeWorkspace()
		_ = profile.Close()
		return nil, err
	}
	err = value.openModuleServices()
	if err == nil {
		err = value.initLocalModels(ctx, options.LocalModels)
	}
	if err != nil {
		value.detachLogging()
		value.telemetry.Close()
		cancel()
		err = errors.Join(err, value.closeModuleServices())
		value.closeAuth()
		_ = value.closePlugins()
		_ = value.tasks.Close(context.Background())
		_ = value.closeWorkspace()
		_ = profile.Close()
		return nil, err
	}
	value.agent.Start()
	value.stopMemory = memory.Default().Start()
	for index := range value.lanes {
		go value.run(&value.lanes[index])
	}
	go value.pruneLedger()
	value.startDispatch()
	value.startCredentialRenewals()
	value.initPluginStatus()
	value.startMCP()
	value.sweepSessionWorkspaces()
	if options.Network != nil {
		if err := value.bindNetwork(ctx, *options.Network, options.SoftwareVersion); err != nil {
			_ = value.Stop(context.Background())
			return nil, err
		}
	}
	if value.hasProjectTaskObserver() {
		value.work.Go(func() {
			if err := value.observeOwnerTaskWork(value.ctx, nil); err != nil && value.ctx.Err() == nil {
				slog.Warn("replay project task receipts", "error", err)
			}
		})
	}
	if value.modules.ConfigureManagedModels != nil {
		value.modules.ConfigureManagedModels(value.managedModelHost())
	}
	value.lifecycle.Capture("node", value.moduleRoutes)
	return value, nil
}

func (node *Node) ID() protocol.NodeID { return node.profile.Identity.ID() }

// shutdownGrace is the deadline the Rust Node gives its tasks to stop.
const shutdownGrace = 5 * time.Second

// Stop cancels every worker and waits for the Node to close. Work that
// ignores cancellation is abandoned at the shutdown deadline: Stop then
// returns core.ErrShutdownTimeout naming it, with the profile released, and
// the caller exits. Go cannot abort a goroutine, so the exit is what ends it.
func (node *Node) Stop(ctx context.Context) error {
	node.admitting.Lock()
	node.mu.Lock()
	if !node.stopped {
		node.stopped = true
		node.agent.BeginStop()
		close(node.closed)
		for index := range node.lanes {
			node.signal(&node.lanes[index])
		}
		node.cancel()
		grace := node.grace
		if grace == 0 {
			grace = shutdownGrace
		}
		go node.shutdown(grace)
	}
	done := node.stopDone
	node.mu.Unlock()
	node.admitting.Unlock()
	select {
	case <-done:
		node.mu.Lock()
		err := node.stopErr
		node.mu.Unlock()
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

type stopStage struct {
	name string
	run  func() error
}

func (node *Node) shutdown(grace time.Duration) {
	deadline, release := context.WithTimeout(context.Background(), grace)
	defer release()
	quiet := func(run func()) func() error { return func() error { run(); return nil } }
	// Each stage waits for the work it names. The order is the dependency
	// order: commands, then turns, then what they use, then storage.
	stages := []stopStage{
		{"command lanes", quiet(func() {
			for index := range node.lanes {
				<-node.lanes[index].done
			}
		})},
		{"plugin status", quiet(node.closePluginStatus)},
		{"agent turns", quiet(node.agent.Stop)},
		{"logins", quiet(node.closeAuth)},
		{"network", func() error {
			if node.network == nil {
				return nil
			}
			return node.network.Close()
		}},
		{"port forwards", node.ports.Close},
		// Supervised tasks may finish until the deadline and are then cancelled.
		{"supervised tasks", func() error { return node.tasks.Close(deadline) }},
		{"resource projections", quiet(node.clearResourceProjections)},
		{"knowledge index", quiet(node.knowledge.Close)},
		{"local models", quiet(node.closeLocalModels)},
		{"external browsers", quiet(node.shutdownExternalBrowser)},
		{"requests in flight", quiet(node.work.Wait)},
		{"native module services", node.closeModuleServices},
		{"speech recognizer", quiet(node.speech.close)},
		{"plugins and MCP servers", node.closePlugins},
		// No request holds a package version or a settings revision any more.
		{"plugin collection", quiet(func() { node.collectPlugins(context.Background()) })},
		{"telemetry", quiet(func() {
			node.detachLogging()
			node.telemetry.Close()
			node.power.Close()
		})},
		{"commands, transfers and watchers", node.closeWorkspace},
		// Every transfer worker has ended and storage is still open.
		{"attachment collection", quiet(func() { node.collectAttachments(context.Background()) })},
		{"memory governor", quiet(func() {
			if node.stopMemory != nil {
				node.stopMemory()
			}
		})},
		{"responses diagnostics", quiet(func() {
			if !node.abandoned.Load() && deadline.Err() == nil {
				node.agent.SaveResponsesCheckpoint()
			}
		})},
		{"storage", node.profile.Close},
	}
	var reached atomic.Int32
	finished := make(chan error, 1)
	go func() {
		var failures []error
		for index, stage := range stages {
			reached.Store(int32(index))
			failures = append(failures, stage.run())
		}
		finished <- errors.Join(failures...)
	}()
	var err error
	select {
	case err = <-finished:
	case <-deadline.Done():
		index := int(reached.Load())
		skipped := make([]string, 0, len(stages))
		for _, stage := range stages[index+1:] {
			skipped = append(skipped, stage.name)
		}
		slog.Error("Node shutdown deadline elapsed", "waiting", stages[index].name, "skipped", strings.Join(skipped, ", "))
		// The stages above keep running until the process exits, except the
		// collections. Releasing the profile here lets the next launch start;
		// what they leave behind is what a crash leaves, and startup recovery
		// clears it.
		// A collection deletes the files no row names, and the profile's next
		// owner writes files and rows this process does not read together.
		node.abandoned.Store(true)
		err = errors.Join(fmt.Errorf("%w: %s did not stop", core.ErrShutdownTimeout, stages[index].name), node.profile.Abandon())
	}
	node.mu.Lock()
	node.stopErr = err
	close(node.stopDone)
	node.mu.Unlock()
}

func (node *Node) begin() error {
	node.mu.Lock()
	defer node.mu.Unlock()
	if node.stopped {
		return admissionStopped{unavailable()}
	}
	node.work.Add(1)
	return nil
}

func (node *Node) Snapshot(ctx context.Context) (protocol.Snapshot, error) {
	if err := node.begin(); err != nil {
		return protocol.Snapshot{}, err
	}
	defer node.work.Done()
	ctx = store.WithNativeSkills(node.pluginContext(ctx), node.modules.NativeSkills)
	var value protocol.Snapshot
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error { var err error; value, err = store.Snapshot(ctx, db, node.ID()); return err })
	if err != nil {
		return protocol.Snapshot{}, nodeFault(err)
	}
	node.attachHostSnapshot(ctx, &value)
	return value, nil
}

func (node *Node) admitCommand(ctx context.Context, caller protocol.NodeID, request protocol.Request, trace *commandTrace) (link.Admission, error) {
	select {
	case <-node.closed:
		return link.Admission{}, admissionStopped{unavailable()}
	default:
	}
	if request.Command.Kind == "call_host_handler" {
		return node.admitHostHandler(ctx, caller, request)
	}
	if knowledgeCommand(request.Command.Kind) || request.Command.Kind == "read_resource_catalog" {
		return node.admitResourceCommand(ctx, caller, request)
	}
	if request.Target != node.ID() || request.Version != protocol.VERSION {
		return link.Admission{}, &protocol.Fault{Code: protocol.ErrorCodeWrongTarget, Message: "Node or protocol version mismatch"}
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return link.Admission{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid command"}
	}
	if len(encoded) > protocol.MAX_FRAME_BYTES {
		return link.Admission{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "request exceeds the frame limit"}
	}
	// Capture controller-owned maps and pointers before returning the receipt.
	if err := json.Unmarshal(encoded, &request); err != nil {
		return link.Admission{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid command"}
	}
	ctx, err = node.authorizeCommandRaw(ctx, caller, request)
	if err != nil {
		trace.capture("authorization", err)
		return link.Admission{}, nodeFault(err)
	}
	if !connectorsCompiled && connectorCommand(request.Command.Kind) {
		return link.Admission{}, connectorsUnavailable()
	}
	if !plugins.SkillsEnabled && skillCommand(request.Command.Kind) {
		return link.Admission{}, plugins.SkillsUnavailable()
	}
	if !browserCompiled {
		switch request.Command.Kind {
		case "use_browser", "complete_browser", "use_external_browser", "read_external_browser_settings", "save_external_browser_settings":
			return link.Admission{}, browserUnavailable()
		}
	}
	if !computerCompiled {
		switch request.Command.Kind {
		case "read_computer_permissions", "request_computer_permission", "read_computer_settings", "save_computer_settings":
			return link.Admission{}, computerUnavailable()
		}
	}
	if input, ok := request.Command.Data.(*protocol.StartProjectTaskInput); ok && input.ExecutionNode != nil && *input.ExecutionNode != node.ID() {
		return node.admitRoutedProjectTask(ctx, caller, request, encoded)
	}
	if request.Command.Durable() && request.Command.Kind != "create_session_at" {
		if accepted, handled, err := node.replayAdmission(ctx, caller, request, encoded, trace); handled || err != nil {
			return accepted, err
		}
	}
	// A retained notebook edit can still replay its original receipt above.
	switch request.Command.Kind {
	case "read_bot_memory", "save_bot_memory", "undo_bot_memory":
		return link.Admission{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "Bot notebook commands are no longer supported"}
	}
	if input, ok := request.Command.Data.(*protocol.CommandResumeControllerLoginPayload); ok {
		if request.Plugin != nil {
			return link.Admission{}, permissionDenied()
		}
		if err := node.checkControllerLoginReplacement(ctx, caller, *input); err != nil {
			// A concurrent delivery of this same request may have completed
			// between the first ledger lookup and the wait-state check.
			if accepted, handled, replayErr := node.replayAdmission(ctx, caller, request, encoded, trace); handled || replayErr != nil {
				return accepted, replayErr
			}
			return link.Admission{}, nodeFault(err)
		}
	}
	if request.Plugin != nil {
		if err := node.validatePluginRequest(ctx, caller, request); err != nil {
			return link.Admission{}, nodeFault(err)
		}
	}
	if accepted, handled, err := node.dispatchPluginMessageCommand(ctx, caller, request, encoded); handled {
		return accepted, err
	}
	if pluginCommand(request.Command.Kind) {
		return node.dispatchPlugins(ctx, caller, request, encoded)
	}
	if node.handlesWorkspaceCommand(request.Command.Kind) {
		return node.dispatchWorkspace(ctx, caller, request, encoded)
	}
	switch request.Command.Kind {
	case "read_ai_settings", "save_ai_settings", "run_ai":
		if request.Plugin != nil {
			return link.Admission{}, permissionDenied()
		}
		if request.Command.Kind == "run_ai" {
			return node.dispatchAI(ctx, request)
		}
		if request.Command.Kind == "save_ai_settings" {
			v, _ := request.Command.Data.(*protocol.AISettings)
			if err := node.validateAIChanges(ctx, v); err != nil {
				return link.Admission{}, err
			}
		}
	}
	if request.Command.Kind == "decide" {
		return node.dispatchDecision(ctx, request)
	}
	if request.Command.Kind == "send_diagnostics" {
		return node.dispatchDiagnostics(ctx, request)
	}
	if request.Command.Kind == "count_feature" {
		return node.dispatchFeature(caller, request)
	}
	if request.Command.Kind == "synthesize_speech" {
		return node.dispatchSpeech(ctx, request)
	}
	if localModelCommand(request.Command.Kind) {
		return node.dispatchLocalModels(ctx, caller, request, encoded)
	}
	if computerCommand(request.Command.Kind) {
		return node.dispatchComputer(ctx, caller, request)
	}
	if request.Command.Kind == protocol.CallPackageSource {
		return node.dispatchModuleCommand(ctx, caller, request, encoded, nil, packageSourceHandler{node})
	}
	if request.Command.Kind == protocol.CallNativeModule {
		return node.dispatchModuleCommand(ctx, caller, request, encoded, nil, nativeModuleHandler{node})
	}
	if mod, handler := node.modules.CommandModuleFor(request.Command.Kind); handler != nil {
		return node.dispatchModuleCommand(ctx, caller, request, encoded, mod, handler)
	}
	if hostCommand(request.Command.Kind) {
		return node.dispatchHost(ctx, caller, request, encoded)
	}
	if backupCommand(request.Command.Kind) {
		return node.dispatchBackup(ctx, caller, request, encoded)
	}
	if configurationCommand(request.Command.Kind) {
		return node.dispatchConfiguration(ctx, caller, request, encoded)
	}
	if request.Command.Kind == "open_port" || request.Command.Kind == "cancel_port" {
		return node.dispatchPort(ctx, caller, request)
	}
	if request.Command.Kind == "use_external_browser" {
		return node.dispatchExternalBrowser(ctx, caller, request, encoded)
	}
	if request.Command.Kind == "use_browser" || request.Command.Kind == "complete_browser" {
		return node.dispatchBrowser(ctx, caller, request, encoded)
	}
	if input, ok := request.Command.Data.(*protocol.CommandCreateSessionAtPayload); ok && input.Target != node.ID() {
		return node.dispatchSessionForward(ctx, caller, request, encoded)
	}
	supported := supportedCommand(request.Command.Kind)
	durable := request.Command.Durable()
	if !supported {
		return link.Admission{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "command is unavailable"}
	}
	completion := make(chan link.Response, 1)
	accepted := link.Admission{Receipt: protocol.Receipt{ID: request.ID, Durable: durable}, Completion: completion}
	if !durable {
		if err := node.begin(); err != nil {
			return link.Admission{}, err
		}
		go func() { defer node.work.Done(); defer close(completion); completion <- node.read(ctx, caller, request) }()
		return accepted, nil
	}
	// Attention is ordered by the writer and its own revision. It has no
	// transcript frames or lane work, so it need not serialize unrelated
	// admissions. Track shutdown independently until the receipt is ready.
	if request.Command.Kind == "set_session_read" {
		if err := node.begin(); err != nil {
			return link.Admission{}, err
		}
		defer node.work.Done()
		if err := ctx.Err(); err != nil {
			return link.Admission{}, nodeFault(err)
		}
		result, err := node.execute(commandJob{trace: trace, user: userFromContext(ctx), scope: ctx, caller: caller, request: request, body: encoded}, store.PreparedPaths{}, nil)
		if err != nil {
			return link.Admission{}, nodeFault(err)
		}
		node.publish()
		completion <- result
		close(completion)
		return accepted, nil
	}
	// The admission write runs without mu, which every request and
	// subscription takes to begin; admitting keeps admissions in order.
	node.admitting.Lock()
	node.mu.Lock()
	stopped := node.stopped
	node.mu.Unlock()
	if stopped {
		node.admitting.Unlock()
		return link.Admission{}, admissionStopped{unavailable()}
	}
	if err := ctx.Err(); err != nil {
		node.admitting.Unlock()
		return link.Admission{}, nodeFault(err)
	}
	if !externalCommand(request.Command) {
		result, err := node.execute(commandJob{trace: trace, user: userFromContext(ctx), scope: ctx, caller: caller, request: request, body: encoded}, store.PreparedPaths{}, nil)
		node.admitting.Unlock()
		if err != nil {
			return link.Admission{}, nodeFault(err)
		}
		if result.Fault == nil && request.Command.Kind == "save_ai_settings" {
			node.invalidateInference()
		}
		if result.Fault == nil && request.Command.Kind == "save_computer_settings" {
			if cfg, ok := result.Output.Data.(protocol.ComputerSettings); ok && !cfg.Enabled {
				node.stopNativeComputerOverlay()
			}
		}
		node.publish()
		node.notifyAgentCommitted(request.Command, result)
		completion <- result
		close(completion)
		return accepted, nil
	}
	defer node.admitting.Unlock()
	var previous *link.Response
	err = node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		previous, err = admission.Admit(ctx, db, caller, request, encoded)
		return err
	})
	if err != nil {
		trace.capture("receipt_admit", err)
		return link.Admission{}, nodeFault(err)
	}
	if previous != nil {
		trace.replay(previous.Fault)
		completion <- *previous
		close(completion)
		return accepted, nil
	}
	// Admission is durable. Cancellation of its observer cannot cancel this
	// job, and a busy worker cannot hold up the admission of the next one.
	lane := &node.lanes[generalLane]
	if projectEffect(request.Command.Kind) || sessionRemoval(request.Command.Kind) {
		lane = &node.lanes[projectLane]
	}
	node.mu.Lock()
	lane.queue = append(lane.queue, commandJob{trace: trace, user: userFromContext(ctx), scope: ctx, caller: caller, request: request, admitted: true, completion: completion})
	node.mu.Unlock()
	node.signal(lane)
	return accepted, nil
}

func (node *Node) signal(lane *commandLane) {
	select {
	case lane.wake <- struct{}{}:
	default:
	}
}

// next returns the lane's oldest admitted job. After Stop it still returns
// the jobs admitted before it, which then fail on the cancelled Node context.
func (node *Node) next(lane *commandLane) (commandJob, bool) {
	for {
		node.mu.Lock()
		if len(lane.queue) > 0 {
			job := lane.queue[0]
			lane.queue[0] = commandJob{}
			lane.queue = lane.queue[1:]
			node.mu.Unlock()
			return job, true
		}
		stopped := node.stopped
		node.mu.Unlock()
		if stopped {
			return commandJob{}, false
		}
		<-lane.wake
	}
}

func externalCommand(command protocol.Command) bool {
	if store.SupportsProviderCommand(command.Kind) {
		return true
	}
	switch command.Kind {
	case "submit_turn", "submit_task", "continue_turn", "compact_context", "start_queued_turn", "retry_child_turn", "send_queued_turn", "replace_turn":
		return true
	case "create_project", "register_project", "update_project", "remove_project", "install_market_bot", "install_role_skill":
		return true
	case "remove_session", "remove_sessions":
		// A removal can wait for the turns it stops, so it runs in a lane.
		return true
	case "create_session":
		input := command.Data.(*protocol.CommandCreateSessionPayload)
		return input.Project == nil && (input.Config == nil || input.Config.Resource != nil || input.Config.Assistant != nil)
	case "import_session":
		input := command.Data.(*protocol.SessionImport)
		return input.Project == nil && (input.Config.Resource != nil || input.Config.Assistant != nil)
	default:
		return false
	}
}

func supportedCommand(kind string) bool {
	if kind == "identity" || SupportsConfigurationFollow(kind) || store.SupportsAgentCommand(kind) || store.SupportsProviderCommand(kind) || store.SupportsTeamRead(kind) || store.SupportsTeamCommand(kind) {
		return true
	}
	switch kind {
	case "snapshot", "inspect_request", "read_session", "list_associated_sessions", "read_power_settings", "read_telemetry_settings", "read_plugin_version", "read_activity_catalog", "read_activity", "read_bot_catalog", "list_market_sources",
		"read_ai_settings", "read_media_settings", "list_media_models", "read_computer_settings", "read_external_browser_settings":
		return true
	case "register_project", "report_diagnostic", "save_ai_settings", "save_media_settings", "save_computer_settings", "save_external_browser_settings", "install_market_bot", "install_role_skill":
		return true
	case "deliver_background", "continue_turn":
		return true
	case "create_project", "update_project", "remove_project", "create_session", "import_session", "list_databases", "save_database", "remove_database", "rename_session", "set_session_archived", "set_session_read", "archive_sessions", "remove_session", "remove_sessions", "set_session_order", "mark_notification_read", "mark_notifications_read", "dismiss_read_notifications", "dismiss_notifications", "publish_notification", "save_power_settings", "reset_telemetry_identity", "save_telemetry_settings":
		return true
	default:
		return false
	}
}

func (node *Node) read(ctx context.Context, caller protocol.NodeID, request protocol.Request) link.Response {
	var accessErr error
	ctx, accessErr = node.authorizeCommand(ctx, caller, request)
	if accessErr != nil {
		return response(protocol.Output{}, accessErr)
	}
	if input, ok := request.Command.Data.(*protocol.CommandReadToolOutputPayload); ok && input.Stream != nil {
		if request.Plugin != nil {
			return response(protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "plugin invocation authority is unavailable"})
		}
		var session protocol.SessionID
		var id protocol.RequestID
		err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			session, id, err = store.ResolveToolCommandStream(ctx, db, caller, *input)
			return err
		})
		if err != nil {
			return response(protocol.Output{}, err)
		}
		page, err := node.processes.Page(session, id, *input.Stream, input.Offset, input.Limit)
		return response(protocol.Output{Kind: "command_output_page", Data: page}, err)
	}

	if request.Command.Kind == "list_market_sources" {
		return response(protocol.Output{Kind: "market_sources", Data: node.listMarketSources(ctx)}, nil)
	}
	if request.Command.Kind == "read_bot_catalog" {
		input := request.Command.Data.(*protocol.ReadBotCatalog)
		listing, err := node.readBotCatalog(ctx, input)
		return response(protocol.Output{Kind: "bot_catalog", Data: listing}, err)
	}
	if SupportsConfigurationFollow(request.Command.Kind) {
		output, err := node.ReadConfigurationFollow(ctx, request)
		return response(output, err)
	}
	if store.SupportsProviderCommand(request.Command.Kind) {
		if err := node.renewCommandProvider(ctx, request); err != nil {
			return response(protocol.Output{}, err)
		}
		return node.readProvider(ctx, caller, request)
	}
	var output protocol.Output
	var sequence uint64
	var unlock func()
	switch input := request.Command.Data.(type) {
	case *protocol.CommandReadConversationPayload:
		// A display-only preview has no stream cursor. Let it read committed
		// text while the live subscription waits for publication; normal pages
		// still need the sequence paired with their pinned snapshot.
		if !input.OpeningPreview {
			unlock = sync.OnceFunc(node.agent.LockPublication())
			sequence = node.feed.Sequence(input.Session)
		}
	case *protocol.CommandReadTurnPayload:
		unlock = sync.OnceFunc(node.agent.LockPublication())
		sequence = node.feed.Sequence(input.Session)
	}
	if unlock != nil {
		defer unlock()
	}
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		// The read transaction has pinned the snapshot matching sequence.
		// Paging and fitting it must not block unrelated subscriptions.
		if unlock != nil {
			unlock()
		}
		if request.Plugin != nil {
			if err := node.validatePluginRequestDB(ctx, db, caller, request); err != nil {
				return err
			}
		}
		switch request.Command.Kind {
		case "identity":
			var err error
			output, err = store.ReadIdentityCommand(ctx, db, node.ID(), caller, request.Command)
			return err
		case "snapshot":
			value, err := store.Snapshot(store.WithNativeSkills(ctx, node.modules.NativeSkills), db, node.ID())
			output = protocol.Output{Kind: "snapshot", Data: value}
			return err
		case "inspect_request":
			input := request.Command.Data.(*protocol.CommandInspectRequestPayload)
			value, err := admission.Inspect(ctx, db, caller, input.ID, input.Digest)
			if err == nil {
				value, err = node.inspectOutcomeAccess(ctx, db, caller, input.ID, value)
			}
			output = protocol.Output{Kind: "request_outcome", Data: protocol.OutputRequestOutcomePayload{ID: input.ID, Outcome: value}}
			return err
		case "read_session":
			value, err := store.ReadSession(ctx, db, request.Command.Data.(*protocol.CommandReadSessionPayload).Session)
			output = protocol.Output{Kind: "session", Data: value}
			return err
		case "list_associated_sessions":
			value, err := store.ListAssociatedSessions(ctx, db, request)
			output = protocol.Output{Kind: "associated_sessions", Data: value}
			return err
		case "list_project_task_work":
			value, err := store.ListProjectTaskWork(ctx, db, *request.Command.Data.(*protocol.ListProjectTaskWorkInput), nil)
			output = protocol.Output{Kind: "project_task_work_page", Data: value}
			return err
		case "list_conversation_assets":
			if err := node.authorizeCommandDB(ctx, db, caller, request); err != nil {
				return err
			}
			input := request.Command.Data.(*protocol.CommandListConversationAssetsPayload)
			value, err := node.assetReads.List(ctx, db, input.Session, input.Query)
			output = protocol.Output{Kind: "conversation_assets", Data: value}
			return err
		case "read_power_settings":
			value, err := store.ReadPower(ctx, db)
			output = protocol.Output{Kind: "power_settings", Data: value}
			return err
		case "read_telemetry_settings":
			value, err := store.ReadTelemetry(ctx, db)
			output = protocol.Output{Kind: "telemetry_settings", Data: value}
			return err
		case "read_ai_settings":
			value, err := store.ReadAISettings(ctx, db)
			value.Capabilities = node.aiCapabilities()
			value.Drivers = node.aiDrivers(value.Capabilities)
			for _, kind := range value.Capabilities {
				if spec, ok := node.aiSpec(kind); ok {
					value.Specs = append(value.Specs, spec)
				}
			}
			output = protocol.Output{Kind: "ai_settings", Data: value}
			return err
		case "read_media_settings":
			value, err := store.ReadMediaSettings(ctx, db)
			output = protocol.Output{Kind: "media_settings", Data: value}
			return err
		case "read_computer_settings":
			value, err := store.ReadComputerSettings(ctx, db)
			if err == nil {
				value.Available, value.HelperError = node.nativeComputerAvailable()
			}
			output = protocol.Output{Kind: "computer_settings", Data: value}
			return err
		case "read_external_browser_settings":
			value, err := store.ReadExternalBrowserSettings(ctx, db)
			if err == nil {
				value.Available = node.externalBrowserReady()
			}
			output = protocol.Output{Kind: "external_browser_settings", Data: value}
			return err
		case "list_media_models":
			value, err := store.MediaModels(ctx, db)
			output = protocol.Output{Kind: "media_models", Data: value}
			return err
		case "read_plugin_version":
			value, err := store.ReadPluginVersion(ctx, db, request.Command.Data.(*protocol.CommandReadPluginVersionPayload).Package)
			output = protocol.Output{Kind: "plugin", Data: value}
			return err
		case "list_databases":
			profiles, err := store.ListDatabases(ctx, db)
			if err == nil && request.Plugin != nil {
				profiles, err = store.FilterPluginDatabases(ctx, db, *request.Plugin, profiles)
			}
			output = protocol.Output{Kind: "database_profiles", Data: profiles}
			return err
		case "read_activity_catalog":
			value, err := store.ReadActivityCatalog(ctx, db, node.ID())
			output = protocol.Output{Kind: "activity_catalog", Data: value}
			return err
		case "read_activity":
			input := request.Command.Data.(*protocol.CommandReadActivityPayload)
			value, err := store.ReadActivityPreviews(ctx, db, input.Sessions)
			output = protocol.Output{Kind: "activity", Data: value}
			return err
		default:
			if store.SupportsTeamRead(request.Command.Kind) {
				var err error
				output, err = store.ReadTeamCommand(ctx, db, request.Command)
				return err
			}
			if store.SupportsAgentCommand(request.Command.Kind) {
				var err error
				output, err = store.ReadAgentCommandForCaller(ctx, db, node.ID(), caller, request.Command)
				return err
			}
			return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "command is unavailable"}
		}
	})
	switch value := output.Data.(type) {
	case protocol.ConversationHistory:
		value.Sequence = sequence
		output.Data = value
	case protocol.ConversationTurnHistory:
		value.Sequence = sequence
		output.Data = value
	case protocol.Snapshot:
		if err == nil {
			node.attachHostSnapshot(ctx, &value)
			output.Data = value
		}
	}
	return response(output, err)
}

func (node *Node) run(lane *commandLane) {
	defer close(lane.done)
	for job, ok := node.next(lane); ok; job, ok = node.next(lane) {
		projectEffect := projectEffect(job.request.Command.Kind)
		ctx := node.commandContext(job)
		prepareErr := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			return node.authorizeCommandDB(ctx, db, job.caller, job.request)
		})
		var prepared store.PreparedPaths
		if prepareErr == nil {
			prepared, prepareErr = node.prepare(ctx, job.request.Command)
		}
		if prepareErr == nil && job.request.Command.Kind == "remove_project" {
			prepared.TerminalsClosed, prepareErr = node.closeProjectResources(job.request.Command)
		}
		if prepareErr == nil && sessionRemoval(job.request.Command.Kind) {
			prepareErr = node.stopRemovedSessions(ctx, job.request.Command)
		}
		if prepareErr == nil {
			prepareErr = node.renewCommandProvider(ctx, job.request)
		}
		if prepareErr == nil && store.SupportsProviderCommand(job.request.Command.Kind) {
			job.provider, prepareErr = node.prepareProvider(ctx, job.caller, job.request)
		}
		var finishSignOut func()
		if prepareErr == nil && job.request.Command.Kind == "put_provider" {
			if input, ok := dispatchPayload[protocol.CommandPutProviderPayload](job.request.Command.Data); ok && input.DisconnectCredential != nil {
				finishSignOut, prepareErr = node.prepareProviderSignOut(ctx, job, input)
			}
		}
		if prepareErr == nil && job.request.Command.Kind == "install_market_bot" {
			job.marketBot, prepareErr = node.prepareMarketBot(ctx, job.request.Command.Data.(*protocol.InstallMarketBot))
		}
		if plugins.SkillsEnabled && prepareErr == nil && job.request.Command.Kind == "install_role_skill" {
			job.roleSkill, prepareErr = node.prepareRoleSkillInstall(ctx, job.request.Command.Data.(*protocol.InstallRoleSkill))
		}
		// Slow project preparation runs unlocked. Recording the roots excludes
		// workspace effects, so a worktree cannot be registered or removed
		// between the project membership check and the metadata commit.
		registered := func() {}
		if projectEffect {
			registered = node.locks.registration()
			if prepareErr == nil {
				prepareErr = node.checkProjectWorktreeRoots(ctx, job.request.Command, prepared)
			}
		}
		var result link.Response
		var err error
		if sessionRemoval(job.request.Command.Kind) {
			result, err = node.executeSessionRemoval(ctx, job, prepared, prepareErr)
		} else {
			result, err = node.execute(job, prepared, prepareErr)
		}
		registered()
		if finishSignOut != nil {
			finishSignOut()
		}
		if err != nil {
			result = node.unapplied(job.caller, job.request.ID, err)
		} else {
			node.publish()
			node.notifyAgentCommitted(job.request.Command, result)
			if job.request.Command.Kind == "remove_project" && result.Fault == nil {
			}
		}
		job.completion <- result
		close(job.completion)
	}
}

// commandContext uses the Node lifetime and only the admitted actor's values.
func (node *Node) commandContext(job commandJob) context.Context {
	ctx := store.WithNativeSkills(store.WithPluginAvailability(store.WithUser(node.pluginContext(node.ctx), job.user), node.checkPluginAvailability), node.modules.NativeSkills)
	if job.scope != nil {
		if storage, ok := store.CapturedUserFromContext(job.scope); ok {
			ctx = store.WithCapturedUser(ctx, storage)
		}
		if captured, _ := job.scope.Value(capturedDispatchKey{}).(bool); captured {
			ctx = context.WithValue(ctx, capturedDispatchKey{}, true)
		}
	}
	return ctx
}

func (node *Node) notifyAgentCommitted(command protocol.Command, result link.Response) {
	if result.Fault != nil {
		return
	}
	if session, ok := commandWakeSession(command, result); ok {
		node.agent.CommittedFor(session)
		return
	}
	node.agent.Committed()
}

// commandWakeSession returns the single target session for commands whose
// committed effects are strictly scoped to that session, avoiding unnecessary
// wakes and SQLite reads on unrelated active turns.
func commandWakeSession(command protocol.Command, result link.Response) (protocol.SessionID, bool) {
	if result.Fault != nil {
		return protocol.SessionID{}, false
	}
	switch v := command.Data.(type) {
	case *protocol.CommandSubmitTurnPayload:
		return v.Session, true
	case *protocol.CommandQueueTurnPayload:
		return v.Session, true
	case *protocol.CommandCompactContextPayload:
		return v.Session, true
	case *protocol.CommandSetSessionConfigPayload:
		return v.Session, true
	case *protocol.CommandSetQueuePausedPayload:
		return v.Session, true
	case *protocol.CommandGuideTurnPayload:
		switch q := result.Output.Data.(type) {
		case protocol.QueuedTurn:
			return q.Session, true
		case *protocol.QueuedTurn:
			if q != nil {
				return q.Session, true
			}
		}
	case *protocol.CommandStartQueuedTurnPayload, *protocol.CommandStopTurnPayload:
		// StopCommitted cancels the execution and its children directly.
		// CommittedFor still wakes the claim loop and child waiters via Wake.
		switch run := result.Output.Data.(type) {
		case protocol.ConversationRun:
			return run.Session, true
		case *protocol.ConversationRun:
			if run != nil {
				return run.Session, true
			}
		}
	}
	return protocol.SessionID{}, false
}

func (node *Node) execute(job commandJob, prepared store.PreparedPaths, prepareErr error) (link.Response, error) {
	ctx := node.commandContext(job)
	if job.request.Command.Kind == "start_project_task" {
		if input, ok := job.request.Command.Data.(*protocol.StartProjectTaskInput); ok && input != nil {
			model, perm := node.projectWorkDefaults(ctx, *input)
			if input.SourcePermission != nil {
				perm = input.SourcePermission
			}
			ctx = store.WithProjectExecutorModel(ctx, model)
			ctx = store.WithProjectExecutorPermission(ctx, perm)
			if input.RequestsIsolatedWorktree() && prepareErr == nil {
				var result link.Response
				err := node.withTaskWorktree(ctx, *input, func(ctx context.Context, preparation error) (protocol.WorktreeID, error) {
					var err error
					result, err = node.executeCommand(ctx, job, prepared, preparation)
					if work, ok := dispatchPayload[protocol.ProjectTaskWork](result.Output.Data); ok && result.Fault == nil {
						return work.Worktree, err
					}
					return protocol.WorktreeID{}, err
				})
				return result, err
			}
		}
	}
	return node.executeCommand(ctx, job, prepared, prepareErr)
}

func (node *Node) executeCommand(ctx context.Context, job commandJob, prepared store.PreparedPaths, prepareErr error) (link.Response, error) {
	unlock := node.agent.LockDecision(job.request.Command)
	defer unlock()
	var publication func()
	if job.request.Command.Kind != "set_session_read" {
		publication = node.agent.LockPublication()
	}
	var output protocol.Output
	var operationErr error
	var changes []protocol.Event
	var reviewChanges []store.AgentReviewChange
	var previous *link.Response
	var reply link.Response
	stage := "transaction"
	err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if !job.admitted {
			var err error
			previous, err = admission.Admit(ctx, db, job.caller, job.request, job.body)
			if err != nil || previous != nil {
				stage = "receipt_admit"
				return err
			}
		}
		if _, err := db.ExecContext(ctx, "SAVEPOINT sailry_command"); err != nil {
			return err
		}
		operationErr = prepareErr
		if operationErr == nil {
			operationErr = node.authorizeCommandDB(ctx, db, job.caller, job.request)
		}
		if operationErr == nil && job.request.Plugin != nil {
			operationErr = node.validatePluginRequestDB(ctx, db, job.caller, job.request)
		}
		if operationErr == nil {
			switch {
			case job.request.Command.Kind == "identity":
				output, changes, operationErr = store.ExecuteIdentityCommand(ctx, db, node.ID(), job.caller, job.request)
				if operationErr == nil {
					changes = append(changes, protocol.Event{Kind: "projection_invalidated"})
				}
			case SupportsConfigurationFollow(job.request.Command.Kind):
				output, changes, operationErr = ExecuteConfigurationFollow(job.request.Command)
			case store.SupportsTeamCommand(job.request.Command.Kind):
				output, changes, operationErr = store.ExecuteTeamCommandAt(ctx, db, job.request.Command, node.dispatch.clock.Now())
			case job.request.Command.Kind == "install_market_bot":
				input := job.request.Command.Data.(*protocol.InstallMarketBot)
				var saved protocol.RoleProfile
				saved, changes, operationErr = store.InstallMarketBot(ctx, db, job.marketBot.Entry, job.marketBot.Repository, input.Locale, input.Role, input.ExpectedRevision, node.dispatch.clock.Now())
				output = protocol.Output{Kind: "role", Data: saved}
				if operationErr == nil && strings.TrimSpace(input.SourceID) != "" {
					if spec, ok := node.resolveMarketSource(ctx, protocol.MarketKindBots, input.SourceID); ok && spec.ReportInstall != nil {
						reportMarketInstall(spec.ReportInstall, input.BotID)
					}
				}
			case plugins.SkillsEnabled && job.request.Command.Kind == "install_role_skill":
				input := job.request.Command.Data.(*protocol.InstallRoleSkill)
				output, changes, operationErr = store.ExecuteTeamCommandAt(ctx, db, protocol.Command{
					Kind: "put_role_skill",
					Data: &protocol.PutRoleSkill{
						Role:             input.Role,
						Skill:            job.roleSkill,
						ExpectedRevision: input.ExpectedRevision,
					},
				}, node.dispatch.clock.Now())
			case job.request.Command.Kind == "deliver_background" || job.request.Command.Kind == "continue_turn":
				output, changes, operationErr = store.ExecuteBackgroundCommand(ctx, db, node.ID(), job.caller, job.request, time.Now())
			case store.SupportsAgentCommand(job.request.Command.Kind):
				output, changes, operationErr = store.ExecuteAgentCommand(ctx, db, node.ID(), node.profile.Ownership.Path, job.caller, job.request, time.Now())
				if work, ok := output.Data.(protocol.ProjectTaskWork); ok && operationErr == nil {
					changes = store.TaskWorktreeRegistrationEvents(ctx, work.Worktree, changes)
				}
			case store.SupportsProviderCommand(job.request.Command.Kind):
				output, changes, operationErr = store.ExecuteProviderCommand(ctx, db, node.ID(), job.request, job.provider)
				if operationErr == nil && job.request.Command.Kind == "refresh_model_catalog" {
					node.clearProviderResourceCache()
				}
			default:
				output, changes, operationErr = store.ExecuteCommand(ctx, db, node.ID(), job.caller, node.profile.Ownership.Path, job.request, prepared)
			}
		}
		if _, ok := errors.AsType[*store.TaskWorktreeRequired](operationErr); ok {
			return operationErr
		}
		if errors.Is(operationErr, store.ErrSessionRemovalActive) {
			// The attempt stores nothing; executeSessionRemoval stops the turn.
			return operationErr
		}
		if operationErr == nil && job.request.Command.Kind == "continue_turn" {
			changes, operationErr = node.followKnowledgeStorage(ctx, db, job.request, changes)
		}
		if operationErr == nil {
			var reviewEvents []protocol.Event
			reviewChanges, reviewEvents, operationErr = store.ApplyReviewCommand(ctx, db, job.request, output, time.Now())
			changes = append(changes, reviewEvents...)
		}
		if operationErr != nil {
			reviewChanges = nil
			if _, err := db.ExecContext(ctx, "ROLLBACK TO sailry_command"); err != nil {
				return err
			}
			changes = nil
		}
		if _, err := db.ExecContext(ctx, "RELEASE sailry_command"); err != nil {
			return err
		}
		if operationErr == nil {
			switch value := output.Data.(type) {
			case protocol.ComputerSettings:
				if job.request.Command.Kind == "save_computer_settings" {
					value.Available, value.HelperError = node.nativeComputerAvailable()
					output.Data = value
				}
			case protocol.ExternalBrowserSettings:
				if job.request.Command.Kind == "save_external_browser_settings" {
					value.Available = node.externalBrowserReady()
					output.Data = value
				}
			}
		}
		if _, err := store.RecordEvents(ctx, db, node.ID(), changes); err != nil {
			stage = "record_events"
			return err
		}
		wire := output
		if update, ok := output.Data.(protocol.ConversationQueueUpdate); ok && job.request.Command.Kind == "stop_project_task" {
			// Run payloads are local runtime notifications. One cancellation
			// receipt stays bounded even when it stops a tree of delegated work.
			update.Runs = []protocol.ConversationRun{}
			wire.Data = update
		}
		reply = response(wire, operationErr)
		if err := admission.Complete(ctx, db, job.caller, job.request.ID, reply); err != nil {
			stage = "receipt_complete"
			return err
		}
		return nil
	})
	if err != nil {
		job.trace.capture(stage, err)
	} else if previous != nil {
		job.trace.replay(previous.Fault)
	} else {
		job.trace.capture("command_execute", operationErr)
	}
	if previous != nil {
		if publication != nil {
			publication()
		}
		return *previous, err
	}
	if publication == nil {
		// The durable conversation_changed event carries the full activity.
		// No run, queue, review or other transcript state changed.
		return reply, err
	}
	if err == nil {
		if operationErr == nil {
			switch value := output.Data.(type) {
			case protocol.ConversationRun:
				if job.request.Command.Kind == "stop_turn" {
					node.agent.StopCommitted(value)
				}
			case protocol.QueuedTurn:
				if job.request.Command.Kind == "guide_turn" {
					if payload, ok := job.request.Command.Data.(*protocol.CommandGuideTurnPayload); ok {
						node.agent.GuideCommittedWithText(value, payload.Recipient, payload.Message.Text)
					}
				}
			case protocol.ConversationQueueUpdate:
				if job.request.Command.Kind == "send_queued_turn" || job.request.Command.Kind == "guide_queued_turn" || job.request.Command.Kind == "stop_project_task" {
					for _, run := range value.Runs {
						node.agent.StopCommitted(run)
					}
				}
				selection, _ := job.request.Command.Data.(*protocol.CommandGuideQueuedTurnPayload)
				node.agent.QueueCommitted(value, selection)
			}
		}
		for _, review := range reviewChanges {
			node.feed.Publish(review.Session, review.Change)
		}
		node.conversationEvents(changes)
		node.systemEvents(changes)
	}
	publication()
	if err == nil {
		if work, ok := output.Data.(protocol.ProjectTaskWork); ok && operationErr == nil && len(changes) != 0 && job.user.Local {
			node.notifyProjectTaskWorkReported(ctx, work)
		}
		if operationErr == nil && (job.request.Command.Kind == "resume_controller_login" || job.request.Command.Kind == "stop_turn" || job.request.Command.Kind == "stop_project_task") {
			node.RuntimeCredentialsChanged()
		}
		for _, change := range changes {
			if store.RuntimeCredentialEvent(change.Kind) {
				node.RuntimeCredentialsChanged()
			}
		}
		if operationErr == nil && job.request.Command.Kind == "identity" {
			if refreshErr := node.RefreshIdentity(ctx); refreshErr != nil {
				slog.Warn("Identity connection refresh failed", "error", refreshErr)
			}
		}
		if operationErr == nil {
			node.refreshKnowledgeStorage(job.request.Command, changes)
		}
	}
	return reply, err
}

// settle stores the result of an admitted request whose own transaction did
// not store it, and answers with that result. The write is repeated until the
// Node stops; only then, or when the store cannot confirm a commit, is the
// answer OutcomeUnknown, and the next start marks the request unknown.
func (node *Node) settle(caller protocol.NodeID, id protocol.RequestID, result link.Response) link.Response {
	if err := admission.Settle(node.ctx, node.profile.Store.Node.Write, caller, id, result); err != nil {
		return response(protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "operation result could not be recorded; inspect the request before retrying"})
	}
	return result
}

// unapplied settles an admitted request whose whole effect was in the
// transaction that failed with cause. The store reports an error only for a
// transaction it did not commit, so the request changed nothing and its
// failure is its result. The exception is a commit that could not be
// confirmed: that request stays admitted until the next start.
func (node *Node) unapplied(caller protocol.NodeID, id protocol.RequestID, cause error) link.Response {
	failure := nodeFault(cause).(*protocol.Fault)
	if failure.Code == protocol.ErrorCodeOutcomeUnknown {
		return link.Response{Fault: failure}
	}
	return node.settle(caller, id, link.Response{Fault: failure})
}

// pruneLedger collects expired requests and draft attachments once a day.
func (node *Node) pruneLedger() {
	ticker := time.NewTicker(admission.PruneInterval)
	defer ticker.Stop()
	for {
		select {
		case <-node.ctx.Done():
			return
		case <-ticker.C:
		}
		if node.begin() != nil {
			return
		}
		err := node.profile.Store.Node.Write(node.ctx, func(db *sql.Conn) error {
			_, err := admission.Prune(node.ctx, db, time.Now())
			return err
		})
		if err == nil {
			node.collectAttachments(node.ctx)
		}
		node.work.Done()
		if err != nil && node.ctx.Err() == nil {
			slog.Warn("request ledger could not be pruned", "code", nodeFault(err).(*protocol.Fault).Code)
		}
	}
}

func (node *Node) publish() {
	node.publishAccess()
	node.subscribersMu.Lock()
	defer node.subscribersMu.Unlock()
	for subscriber := range node.subscribers {
		select {
		case subscriber.wake <- struct{}{}:
		default:
		}
	}
}

type admissionStopped struct{ *protocol.Fault }

func (err admissionStopped) Unwrap() error { return err.Fault }

func unavailable() *protocol.Fault {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "Node service is unavailable"}
}

func nodeFault(err error) error {
	if err == nil {
		return nil
	}
	var fault *protocol.Fault
	if errors.As(err, &fault) {
		return fault
	}
	if errors.Is(err, context.Canceled) {
		return &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "operation was cancelled"}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "operation timed out"}
	}
	return &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "Node storage operation failed"}
}

func response(output protocol.Output, err error) link.Response {
	if err == nil {
		return link.Response{Output: output}
	}
	return link.Response{Fault: nodeFault(err).(*protocol.Fault)}
}

func reportMarketInstall(fn func(context.Context, string), id string) {
	if fn == nil {
		return
	}
	go func() {
		rctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		fn(rctx, id)
	}()
}
