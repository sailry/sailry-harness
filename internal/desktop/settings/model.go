package settings

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// The settings' view model: the boundary between the pages and their
// logic. Pages read and edit these fields; the logic
// half loads them, validates and saves them, and reports how a save went.
//
// Two kinds of settings, as in the reference: - App preferences are the app's
// own and apply as they change; they are plain fields. - Node settings
// (power, telemetry, sandbox, the terminal host, hooks, the Python index,
// local models, backup) are a host's, saved by a revisioned request: Stored
// keeps the saved value, the draft the page edits and the revision the draft
// is based on.

// Stored is a Node setting: Saved at Revision, the Draft the page edits,
// and Pending while a save is under way, which locks the page's controls.
type Stored[T any] struct {
	Saved, Draft T
	Revision     uint64
	Pending      bool
}

// Stored creates a setting saved as v.
func stored[T any](v T) Stored[T] { return Stored[T]{Saved: v, Draft: v, Revision: 1} }

// Commit saves the draft. The preview has no Node: the draft becomes the
// saved value in memory and the save is Done. The logic half sends the
// request with Revision and returns its outcome: Failed keeps the draft,
// Conflict keeps it until the saved value is read again, Uncertain keeps
// it while the result is unknown.
func (s *Stored[T]) Commit() kit.Outcome {
	s.Saved = s.Draft
	s.Revision++
	return kit.Done
}

// Messages are the toasts of a save's outcomes, by i18n key; "" shows
// none, as the reference's switches show no success toast.
type Messages struct{ Done, Failed, Conflict, Uncertain string }

// report shows a save's outcome as a toast, the only place outcomes show.
func report(c *ui.Context, o kit.Outcome, m Messages) {
	key := map[kit.Outcome]string{kit.Done: m.Done, kit.Failed: m.Failed, kit.Conflict: m.Conflict, kit.Uncertain: m.Uncertain}[o]
	if key != "" {
		kit.Toast(c, o, i18n.T(c, key))
	}
}

// Report delivers an asynchronous settings save result through the same toasts.
func Report(c *ui.Context, o kit.Outcome, m Messages) { report(c, o, m) }

// notice is the toast of an action the preview does not carry out: one
// that would read the disk, use the network, pair or run a model.
func notice(c *ui.Context) { kit.Message(c, i18n.T(c, "preview_notice")) }

// Telemetry is what diagnostics send.
type Telemetry struct{ Errors, Metrics bool }

// Suggestions is the follow-up suggestions setting. Model is a ModelSelect
// ID, "provider/model", or "" for each conversation's own model.
type Suggestions struct {
	Enabled bool
	Model   string
}

// TerminalHost is a host's terminal settings: its environment and the shell,
// an index of Shells.
type TerminalHost struct {
	Env   []preview.EnvVar
	Shell int
}

// Python is the host's package index: an index of Indexes, the last being a
// custom URL.
type Python struct {
	Index  int
	Custom string
}

// LocalModels is a kind of local model's page: enabled, the model chosen
// among the installed ones, the Installed or Available tab, and the models.
type LocalModels struct {
	Enabled Stored[bool]
	Model   int // index of the installed models
	Tab     int // 0 installed, 1 available
	Query   string
	Models  []preview.LocalModel
	Catalog []preview.LocalModel
	// Its kind (a Models* key), and a live page's: the chosen model's name
	// when the host no longer has it installed (the picker's last choice),
	// and whether the host cannot run this kind.
	Kind        string
	Missing     string
	Unavailable bool
}

// Installed are the models a host has.
func (m *LocalModels) Installed() []preview.LocalModel {
	var out []preview.LocalModel
	for _, x := range m.Models {
		if x.Status == preview.ModelInstalled {
			out = append(out, x)
		}
	}
	return out
}

// BackupTarget is where backups go: WebDAV, S3 or a local folder (Tab), its
// fields, and the schedule. Secrets are never loaded: Identity, Secret, Token
// and the passphrases are what the user types to replace them, the saved ones
// shown as masked placeholders.
type BackupTarget struct {
	Tab                              int // 0 WebDAV, 1 S3, 2 local
	Endpoint, Prefix, Bucket, Region string
	Identity, Secret, Token          string
	Passphrase, Confirm              string
	Directory                        string
	Schedule                         bool
	Time                             time.Time // the daily time
	Timezone                         string
	PassphraseSet, CredentialsSet    bool
	// Keep is how many of this Node's backups stay in storage; 0 keeps all.
	Keep int
	// Last is how the most recent backup ended.
	Last BackupLast
}

// BackupLast is the most recent backup's outcome; At is zero before any.
// Problem is the i18n key of a failure, "" after a success; Reason is the
// Node's own account of it; Skipped counts the items the backup left out.
type BackupLast struct {
	At              time.Time
	Problem, Reason string
	Skipped         int
}

// Model is the settings pages' view model.
// DefaultTextSize is a conversation's text size until the user chooses one,
// as Kit draws it without a preference.
const DefaultTextSize = 14

type Model struct {
	PersonalInstructions      *PersonalInstructions
	EditPersonalInstructions  func()
	RetryPersonalInstructions func()
	ReadPersonalInstructions  func()

	// ManagedNode is the shared target for Node-owned settings in this window.
	ManagedNode  string
	ManagedHosts func() []ProviderHost
	// Live keeps later-phase controls unavailable and routes saves to the Client.
	Live                bool
	SavePower           func()
	SaveSandbox         func()
	SaveHooks           func(HookSettings) bool
	HooksContext        func() (HookTarget, bool)
	HooksSandboxed      func() bool
	ConcurrencyReadOnly bool
	TeamActions         *TeamActions
	ModelPickerHooks    *kit.ModelPickerHooks
	SaveTelemetry       func()
	ResetTelemetry      func()
	SendDiagnostics     func()
	SaveTerminal        func()
	ProviderActions     ProviderActions
	ConnectorActions    *ConnectorActions
	PackageActions      *PackageActions
	AppearanceActions   *AppearanceActions
	ModelActions        *ModelActions
	// PermissionActions are the live permissions page's; the preview has none.
	PermissionActions *PermissionActions
	// General.
	Language       int // of Languages
	SidebarMetrics bool
	// Memory is this Desktop's memory by class, projected by the live
	// runtime while Experimental shows; nil hides its map.
	Memory []kit.TreemapGroup
	// DemoMode is an in-memory presentation switch for fixture harnesses.
	// Normal startup never restores it from preferences.
	DemoMode                bool
	Notify                  [4]bool // system, approval, completed, failed
	Toast                   int     // of ToastSeconds
	Power                   Stored[bool]
	ExecutionSettingsStatus string
	Telemetry               Stored[Telemetry]

	// Conversation.
	Sandbox           Stored[bool]
	ExecutionSettings []ExecutionSetting
	SessionOrder      int     // 0 created, 1 updated, 2 name: a sidebar.Sort
	MessageDisplay    int     // 0 detailed, 1 compact
	MessageSendMode   int     // 0 tab_queue (Tab queues, Enter guides), 1 enter_queue (Enter queues, Tab guides)
	TextSize          float64 // 12..18, a pixel a step; DefaultTextSize unless chosen
	// ViewZoom is the interface size, an index of preferences.ViewZoomLevels:
	// 0 for 100%.
	ViewZoom int
	// Suggestions are the settings host's follow-up suggestions, saved by
	// SaveSuggestions at their revision; SuggestionModels are its models.
	Suggestions      Stored[Suggestions]
	SuggestionModels []kit.ModelOption
	SaveSuggestions  func()

	// Shortcuts.
	Keys Keys

	// Dictation.
	MicrophoneGranted bool
	Microphone        int // 0 default, then Microphones
	Microphones       []string
	SpeechLanguage    int // 0 auto, 1 Chinese, 2 English
	SpeechModel       int // of Speech
	SpeechTab         int // 0 installed, 1 available
	SpeechQuery       string
	Speech            []preview.LocalModel
	info              *modelInfo // the model whose details show
	dropping          *modelInfo // the model whose removal is asked

	// Providers (settings/providers): the channels, the directory's
	// brands, the catalog, the compaction threshold and the family
	// filter ("" for all).
	Channels       []preview.Channel
	ChannelsByNode map[string][]preview.Channel
	Brands         []preview.Brand
	Catalog        preview.Catalog
	Compaction     Stored[float64]
	Family         string
	// Media models: the model each of viewmodel.MediaKinds uses, by its
	// MediaOption.Key, "" following the conversation model; the models
	// offered; and the saved choices that can no longer run. SaveMedia sends
	// the draft at its revision.
	Media            Stored[[4]string]
	MediaOptions     []viewmodel.MediaOption
	MediaUnavailable [4]bool
	SaveMedia        func()

	// Connectors and MCP: the services, declared types, and CLI accounts.
	Services           []preview.Service
	ConnTypes          []preview.ConnectorType
	ConnAccounts       []string
	ConnectorPageState ConnectorPageState

	Teams            []preview.Team
	Roles            []preview.Role
	Concurrency      Stored[float64]
	TeamPageState    TeamPageState
	TeamChannels     []preview.Channel
	TeamModelOptions []kit.ModelOption

	// Installed packages, installed skills, and the profile's themes.
	Packages       []preview.Package
	SkillList      []preview.Skill
	Themes         []preview.MarketTheme
	Library        []preview.LibraryModel
	SkillPageState SkillPageState
	MarketCatalog
	// LibraryLoad is the model library's search: placeholder rows before
	// its first page, a spinner over the results after. LibraryMore marks
	// a hub with a further page and LibraryFailed a search that failed,
	// which Retry runs again.
	LibraryLoad preview.Fetch
	// pageScroll is where the section's page is scrolled, of scrolled.
	pageScroll    ui.ScrollState
	scrolled      Section
	LibraryMore   bool
	LibraryFailed bool
	config        pluginConfig
	install       pluginInstall
	download      pluginDownload
	updates       pluginUpdates
	checked       bool // the plugins' update check ran: its updates show in the header
	uninstalling  string
	library       library

	// Busy names the operations in flight (BusyCatalog and the like): each
	// one's button shows Kit's pending look and takes no press until the
	// live adapter clears it.
	Busy map[string]bool

	// Terminal.
	Host            Stored[TerminalHost]
	Shells          []preview.Shell
	PasteProtection bool
	FontSize        float64 // 8..32
	Font            string
	env             envEditor

	// Connections.
	Devices           []viewmodel.Device
	Relays            []string
	ConnectionRelays  []RelayChoice
	ConnectionActions *ConnectionActions
	ConnectionPending bool
	ConnectionStage   string
	// ConnectionFailure is how the Add host dialog's last attempt ended,
	// said in the dialog while it stays open; closing it forgets it.
	ConnectionFailure    *ConnectionFailure
	Share                ShareState
	NetworkEditor        *NetworkEditor
	HostTrust            *HostTrust
	pairing              pairing
	connectionGeneration uint64

	// Hooks (hooks/*).
	Hooks       Stored[HookSettings]
	HooksStatus string
	// HookPageState holds the mounted page's drafts across navigation.
	HookPageState any

	// Runtime and OCR (runtime/*, models/*).
	PythonVersion string
	PythonStatus  string
	// PythonPreparing are the packages whose Python dependencies the Node
	// is preparing now, with the stage each is at.
	PythonPreparing   []PythonPreparation
	Indexes           []string
	Python            Stored[Python]
	OCR               LocalModels
	Knowledge         LocalModels // embedding models (knowledge-settings)
	LocalModelsStatus string
	// Collections span the controller's own and directly connected Nodes.
	Collections []viewmodel.KnowledgeCollection
	Decision    LocalModels // decision models

	// Permissions.
	Permissions             []preview.Permission
	StandingApprovals       StandingApprovalsState
	StandingApprovalActions *StandingApprovalActions

	// Native feature modules (browser, web-search, memory, computer).
	Browser         BrowserSettings
	BrowserActions  *BrowserActions
	Search          SearchSettingsState
	SearchActions   *SearchActions
	MemorySettings  MemorySettingsState
	MemoryActions   *MemoryActions
	Computer        ComputerSettingsState
	ComputerActions *ComputerActions
	SearchPageState NativeModuleDialogHost
	MemoryPageState NativeModuleDialogHost

	// Backup (backup/*).
	Backup   Stored[BackupTarget]
	Archived []preview.Archived
	Sessions int
	backups  backupDialogs
	// BackupActions are the live backup page's; the preview has none.
	BackupActions *BackupActions
	configuration configurationImport
	// ConfigurationActions copy the live Node's configuration through a
	// file; the preview has none.
	ConfigurationActions *ConfigurationActions

	// About.
	ProductName           string
	LocalizedProductNames map[string]string
	Version               string
	Build                 string // the build row's message key, "" for the preview
	Website               string
	Channel               int // 0 stable, 1 experience
	// Updater is the app's updater (About).
	Updater Updater
	// UpdateActions drive the real updater; nil plays the preview's.
	UpdateActions *UpdateActions
}

// DisplayProductName returns the product display name for lang, preferring
// LocalizedProductNames and falling back to ProductName.
func (m *Model) DisplayProductName(lang string) string {
	if m == nil {
		return ""
	}
	if len(m.LocalizedProductNames) > 0 {
		if raw := strings.TrimSpace(lang); raw != "" {
			if name := strings.TrimSpace(m.LocalizedProductNames[raw]); name != "" {
				return name
			}
			if matched := i18n.Match(raw); matched != "" {
				if name := strings.TrimSpace(m.LocalizedProductNames[matched]); name != "" {
					return name
				}
			}
		}
	}
	return strings.TrimSpace(m.ProductName)
}

// Languages are the language choices.
var Languages = []string{
	"settings_language_system", "settings_language_english", "settings_language_chinese",
	"settings_language_traditional_chinese", "settings_language_japanese", "settings_language_korean",
	"settings_language_french", "settings_language_german", "settings_language_spanish",
	"settings_language_portuguese_brazil", "settings_language_russian",
}

// ToastSeconds are the toast durations offered.
var ToastSeconds = []int{3, 5, 8, 10}

// NewModel builds the view model over the settings' dataset.
func NewModel(d *preview.Settings) *Model {
	pr := preview.ProvidersData()
	cn := preview.ConnectorsData()
	td := preview.TeamsData()
	ex := preview.ExtensionsData()
	m := &Model{
		Channels: pr.Channels, Brands: pr.Brands, Catalog: pr.Catalog, Compaction: stored(pr.Compaction),
		Media: stored([4]string{}), MediaOptions: pr.Media,
		Services: cn.Services, ConnTypes: cn.Types, ConnAccounts: cn.Accounts,
		Teams: td.Teams, Roles: td.Roles, Concurrency: stored(td.Concurrency),
		Packages: ex.Packages, SkillList: ex.Skills, Themes: ex.Themes, Library: ex.Library,
		MarketCatalog: MarketCatalog{MarketPlugins: ex.Catalog, MarketSkills: ex.Market},
		Notify:        [4]bool{true, true, true, true}, Toast: 1,
		Power:                stored(d.PreventSleep),
		Telemetry:            stored(Telemetry{Errors: d.Errors, Metrics: d.Metrics}),
		PersonalInstructions: &PersonalInstructions{Known: true},
		Sandbox:              stored(d.Sandbox), TextSize: DefaultTextSize, SessionOrder: 1, Suggestions: stored(Suggestions{Enabled: true}),
		Keys:        NewKeys(),
		Microphones: d.Microphones, Speech: d.Speech,
		Host:   stored(TerminalHost{Env: d.Env}),
		Shells: d.Shells, PasteProtection: true, FontSize: 13,
		Devices: d.Devices, Relays: d.Relays,
		Hooks:         stored(HookSettings{Enabled: d.HooksOn, Scripts: d.Hooks}),
		PythonVersion: d.Python, Indexes: d.Indexes, Python: stored(Python{}),
		OCR:         LocalModels{Enabled: stored(true), Models: d.OCR, Catalog: d.OCRCatalog, Kind: ModelsOCR},
		Knowledge:   LocalModels{Enabled: stored(true), Models: d.Embedding, Catalog: d.Embedding, Kind: ModelsEmbedding},
		Decision:    LocalModels{Enabled: stored(false), Model: -1, Models: d.Decision, Catalog: d.Decision, Kind: ModelsDecision},
		Permissions: d.Permissions,
		Browser: BrowserSettings{
			Supported: true, Enabled: true, Persistent: true,
			ExternalEnabled: stored(false), ExternalAvailable: true, ExternalLoaded: true,
		},
		Search: SearchSettingsState{
			Revision: 1, Loaded: true, Connected: true, DefaultDriver: "auto", Fallback: true,
			Drivers: []SearchDriver{
				{ID: "exa", Enabled: true, KeyRequired: true, Quota: "free_quota"},
				{ID: "tavily", Enabled: false, KeyRequired: true, Quota: "free_quota"},
				{ID: "brave", Enabled: false, KeyRequired: true, Quota: "paid"},
				{ID: "searxng", Enabled: false, Quota: "keyless"},
				{ID: "model", Enabled: true, Quota: "paid"},
			},
		},
		MemorySettings: MemorySettingsState{
			Config:    stored(MemoryConfig{Enabled: true, AutoWrite: true, ContextBytes: 8192, ReviewAfterDays: 90}),
			Loaded:    true,
			Connected: true,
			View:      "active",
			Scope:     "all",
		},
		Computer: ComputerSettingsState{
			Enabled: stored(false), Loaded: true, Available: true,
		},
		Backup: stored(BackupTarget{Endpoint: "https://dav.example.com/remote.php/dav", Prefix: "sailry",
			Schedule: true, Time: time.Date(2026, 1, 1, 3, 0, 0, 0, time.Local), Timezone: "Asia/Shanghai", PassphraseSet: true, CredentialsSet: true}),
		Archived: d.Archived, Sessions: d.Sessions,
		Version: d.Version,
	}
	m.SetTeamChannels(pr.Channels)
	m.MarketLoad.Start()
	return m
}

// ConnectionFailure is a failed or uncertain Add host attempt: Title is the
// outcome's i18n key, Detail the reason as the Node or the host gave it.
type ConnectionFailure struct {
	Tone          kit.Tone
	Title, Detail string
}
