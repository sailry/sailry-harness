package composer

import (
	"os"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

// The composer's view model: what the backend offers it (Context) and what
// the user puts together (State, Message). Field names are the contract
// with the logic half.

// Context is what the conversation offers the composer, built by the page
// from the backend's data. The composer reads it and changes none of it;
// conversation changes go to State and the backend through Actions.
type Context struct {
	// EntityDrop binds native, project-scoped drag handlers once at mount.
	EntityDrop func(surface ui.Element, over func(bool), drop func(Reference))
	// FolderReference resolves a workspace browser selection on its owning Node.
	FolderReference func(string) (Reference, bool)
	EndControls     []EndControl
	// ActiveLongTask belongs to the submitted or running turn, never to the next draft.
	ActiveLongTask bool
	// LongTaskMode is the profile preference shared by all eligible composers.
	// A nil binding hides the feature and never opts a turn in.
	LongTaskMode                                  *bool
	LongTaskModeChanged                           func()
	ModelPicker                                   func(*ui.Context, kit.ModelSelectProps)
	ModelControl                                  func(c *ui.Context, label, draft string, compact bool, open *bool, width float32, hint *TrayNotice, controls func(*ui.Context))
	ModelControlHint                              *TrayNotice
	SingleModel, HideDevelopment, HideModelPicker bool
	TopSlot, ToolbarSlot                          func(*ui.Context)
	ToolbarCompactSlot                            func(*ui.Context)
	OutputDestination                             func(*ui.Context)
	// AttachMenu, when set, turns the "+" attach button into a host-built popup
	// menu. pickLocal invokes the native file picker when available (nil if not).
	AttachMenu func(c *ui.Context, m *kit.Menu, pickLocal func())
	Models     []Model
	// ProfileModels explains an empty Models list on a single-model mount.
	ProfileModels ProfileModelStatus
	// MemberModels are the models a team member may take, nil for Models:
	// on another Node only that Node's own, since a member's choice is not
	// forwarded with the local Node's provider as the lead's is.
	MemberModels []Model
	Families     []Family // the model picker's rail, in order
	Roles        []Role
	Teams        []Team
	// EditRole / EditTeam open the persistent Bot or group editor when triggered
	// from the Bot/group popover header's settings gear.
	EditRole func(id string)
	EditTeam func(id string)
	// SaveRoleModel / SaveTeamMemberModel persist model, effort and feature
	// edits made inside the composer popover directly to the Bot or group
	// profile so composer and settings stay synchronized.
	SaveRoleModel       func(roleID string, choice *MemberModel)
	SaveTeamMemberModel func(teamID, roleID string, choice *MemberModel)
	// FixedRecipient scopes the model popover. Its zero value offers the
	// full execution and model picker.
	FixedRecipient FixedRecipient
	// DiscussionOnly is a group chat that only discusses: the toolbar, the
	// compact settings, Shift+Tab and the / mode commands leave the mode and
	// permission alone, and the model popover sets the discussion model
	// without a team, member or execution choice. Recipients, project
	// references, messages and files are unaffected.
	DiscussionOnly bool
	// HideModeControls removes only the mode and permission entries from the
	// same places as DiscussionOnly, and sends as standard and asking first.
	// Teams, recipients and the model picker stay as they are.
	HideModeControls bool
	// ExecutorMentions keeps team and role @mentions as text for the
	// conversation's assistant: Send and Queue carry no recipient, and a
	// draft may mention several.
	ExecutorMentions bool
	// GroupMemberMentions lets a directory group or project team session address several members in one message.
	GroupMemberMentions bool
	// ShowRosterAtRoot expands the current team's mentionable Bots directly at
	// the top of the @ picker instead of nesting them behind the Agents subpage.
	ShowRosterAtRoot bool
	// Interactions are the approvals and question the run waits on.
	Interactions Interactions
	// Activity is what runs around the conversation: the activity strip.
	Activity Activity
	// Queue is the messages waiting for the reply to end, oldest first.
	Queue []Queued
	// Hosts are execution choices for a projectless draft. A project supplies
	// its own host; admitted conversations keep their captured location.
	Hosts []Host
	// Projects and Repository locate the conversation and its checkout.
	Projects   []Project
	Repository Repository
	// References is the @ picker's root. Supply the allowed role roster as
	// Agent rows at the root or as children of its "agents" page, and the
	// accessible project references as ProjectReference children of "projects".
	// Commands is the / picker's root.
	References []Reference
	Commands   []Reference
	// GroupChatTeams supplies TeamReference rows only in group chats. It is
	// separate from Teams, which changes how the conversation runs.
	GroupChatTeams []Reference
	// Last is the user's last message, which Up puts back in an empty
	// draft; "" when it has none or it was more than text.
	Last string
	// Readonly keeps the draft from being sent: a child session's.
	Readonly bool
	// AwaitingWelcome marks an empty editor whose final location is unknown.
	AwaitingWelcome bool
	// LocationLocked keeps an admitted session on its captured project.
	LocationLocked bool
	// Docked is a package's assistant panel: it draws no context bar, as
	// its location is captured and its session's usage shows on its page.
	// A WorkspaceProject, if given, shows only its navigation picker there
	// instead.
	Docked           bool
	WorkspaceProject *WorkspaceProjectPicker
	// HideExecutionLocation keeps captured locations out of compact settings.
	HideExecutionLocation bool
	// MaxWidth, when positive, replaces Width as the composer's maximum and
	// drops its side gutters: the host's layout already insets it, so the
	// input surface spans the host's content edges. Zero keeps Width.
	MaxWidth float32
	// EditorMinHeight, when positive, raises the draft editor's minimum
	// height for a start surface; it still grows to its usual maximum lines.
	// Zero keeps the two-line minimum.
	EditorMinHeight float32
	// Welcome keeps the footer footprint when a destination has no project controls.
	Welcome *WelcomeStrip
	// AboveSlot, when set, is a host row outside the input surface, aboveGap
	// over it and under the activity strip; a queue tray shows between the
	// two, still tucked onto the surface.
	AboveSlot func(*ui.Context)
	// WelcomeShortcuts supplies the built-in row when no host row is set.
	// It follows its own card and appearance bindings.
	WelcomeShortcuts func(*ui.Context)
	// Model notices belong to the toolbar. Other notices sit above the input.
	Notice *TrayNotice
	// PackageBranch says a package's context control chooses the branch and
	// worktree of the conversation's Git project: the bar shows that one
	// and not the native worktree menu, so there is one such control.
	PackageBranch   bool
	CheckoutControl func(*ui.Context, bool)
	// CheckoutKey returns the comparable owner and permissions captured
	// by CheckoutControl. The repository binds its own branch and refs.
	CheckoutKey func() any
	// NoWorktreeCreate leaves New worktree out of the worktree menu: the
	// window assembles no worktree actions.
	NoWorktreeCreate bool
	WorktreeOptions  func(*ui.Context, *kit.Menu)
	// Indicators are the toolbar's progress rings in their order: a
	// session's context usage. A draft without a session has none.
	Indicators []Indicator
	// SendBlocked keeps Send and Enter from starting a turn although the
	// draft has input: the Node is away, its project or worktree is not
	// available, or a request is under way. Stop is not held by it. An empty
	// draft, files in transfer and an empty Models block Send by themselves.
	SendBlocked bool
	// SelectModel opens the Node's model settings while Models is empty;
	// nil omits the setup control.
	SelectModel      func()
	PreconnectModel  func(string)
	ModelPickerHooks *kit.ModelPickerHooks
	// PluginModes are the enabled packages' conversation modes, after the
	// built-in ones in the mode menu, the compact settings and the Shift+Tab
	// cycle.
	PluginModes []PluginMode
	// SelectMode chooses a mode by its key: "code", "plan", "flagship" or a
	// PluginMode's Key. nil leaves the built-in modes to State.Mode.
	SelectMode func(key string)
	// Child is a delegated session: the composer is not shown, and its queue
	// tray is read-only (Read, Copy, Close, Remove, Withdraw).
	Child bool
	// Compact compacts the conversation with the focus /compact was given,
	// "" for none; nil leaves it to Actions.Compact.
	Compact func(focus string)
	// NewSession starts a fresh conversation session (/new). nil disables /new.
	NewSession func()
	// Stale reports that a command or skill chosen from the picker has gone
	// since the picker listed it; nil for never.
	Stale func(Reference) bool
	// Placeholder overrides the default localized composer input placeholder
	// when non-empty. The accessible label stays localized as "composer".
	Placeholder string
	// Outgoing is the message being sent to the queue, shown as a disabled
	// row until the Node lists it; nil for none.
	Outgoing *Queued
	// EnterQueuesWhenRunning swaps Enter and Tab while a reply is running:
	// Enter queues the draft and Tab guides the running reply instead of the
	// default (Enter guides, Tab queues).
	EnterQueuesWhenRunning bool
}

// TrayNotice shares the mounted conversation's notice contract.
type TrayNotice = viewapi.ComposerNotice

func (ctx *Context) inlineModelHint() bool {
	return ctx.Notice != nil && ctx.Notice.ModelHint
}

type ProfileModelStatus uint8

const (
	ProfileModelsUnavailable ProfileModelStatus = iota
	ProfileModelsConnecting
	ProfileModelsLoading
	ProfileModelsEmpty
)

// PluginMode is a package's conversation mode (live/mode.rs PluginMode).
type PluginMode struct {
	Key, Label, Description string
	Icon                    *ui.SVG
	// Disabled is a mode that cannot be chosen now: its package is not
	// available, or the draft has no configured model.
	Disabled bool
	// Selected is the mode the conversation runs in.
	Selected bool
}

// Model is a model the picker offers, as the backend lists it.
type Model struct {
	LongTaskDriver     string
	NoTools            bool
	ID, Name, Provider string
	// CanonicalID is the normalized short model ID (last '/' segment) used to
	// deduplicate identical models across channels.
	CanonicalID string
	// ProviderTag is the channel's short access/protocol label ("OAuth", "responses", ...).
	ProviderTag string
	// ReleaseDate is the ISO release date ("YYYY-MM-DD") from models.dev for newest-first sorting.
	ReleaseDate string
	// Reasoning makes it take an effort: Efforts, or the package's
	// default levels when nil.
	Reasoning     bool
	Efforts       []string
	DefaultEffort string
	// Family is the model's canonical brand/family slug ("openai", "anthropic", ...).
	Family string
	// Features are its options beyond the effort, as Fast mode.
	Features            []Feature
	Badge               string
	BadgeTooltip        string
	BadgeTooltipLocales map[string]string
	Locked              bool
	Priority            int
	ManagedSource       string
}

// Family is a group of providers on the model picker's rail: a cloud,
// a local runtime, a gateway (settings::ModelCategory).
type Family struct {
	ID    string
	Label string // i18n key
	Icon  *ui.SVG
}

// Feature is a model's option. A feature with ID "speed" is the Fast toggle;
// one with one option toggles it; others choose among their options from a
// menu.
type Feature struct {
	ID, Name string
	Icon     *ui.SVG
	Options  []FeatureOption
}

// FeatureOption is a choice of a Feature.
type FeatureOption struct {
	ID, Name string
	Icon     *ui.SVG
}

// FixedRecipient fixes the model popover to one role or team. Set at most
// one ID. A role edits State.MemberModels[Role]; a team must match State.Team
// and uses its roster in Context.Teams.
type FixedRecipient struct {
	Role, Team string
}

// Role is a Bot the conversation can run as directly from the unified picker.
type Role struct {
	ID, Name     string
	Description  string
	ModelSummary string
	Avatar       string
}

// Team is a team/group chat the conversation can run as.
type Team struct {
	ID, Name string
	LeadID   string
	LeadName string
	Members  []Member
	// Avatar is the team's picture (icons.TeamAvatar), "" for the one its
	// ID picks.
	Avatar string
	// AvatarRole supplies the picture when a scoped team represents a single role.
	AvatarRole *Member
}

// Member is a team's role, whose effective model is shown read-only in the group popover.
type Member struct {
	ID, Name     string
	ModelSummary string
	// Overridden marks a member whose model differs from the team's.
	Overridden bool
	// Avatar is the role's avatar (icons.Avatar), "" for the bot on its
	// color.
	Avatar string
}

// Queued is a message waiting for the reply to end (live/queue).
type Queued struct {
	ID       string
	Text     string
	Revision uint64
	Load     func(func(string, bool))
	Save     func(string, func(bool))
	// Attachments are the files it carries.
	Attachments []*Attachment
	// Notice is a background notice, Compaction a compaction request:
	// neither is edited, sent ahead or dragged.
	Notice, Compaction bool
	// Marker names a turn a package continues by itself: an automatic row
	// as a notice is, with the package's label for its text.
	Marker *Text
	// Summary is an optional muted single-line preview shown beside Marker.
	Summary string
	// Guided is guidance pending (Pending.guidance): the running turn
	// takes it at its next model boundary unless it is withdrawn.
	Guided bool
	// Joining is guidance aimed at the turn that takes guidance now: Send
	// now stays enabled on it, as on a row not guiding. Guidance aimed at
	// another turn has it disabled.
	Joining bool
}

// Host is an execution choice for a projectless draft.
type Host struct {
	ID, Name, Platform string
	Offline            bool
}

// Project is a location choice: a project and its worktrees.
type Project struct {
	Icon, Color string
	ID, Name    string
	Host        string
	Worktrees   []Worktree
}

// WorkspaceProjectPicker navigates the caller's project scope without moving
// the conversation. It offers Context.Projects on Node and the empty ID.
type WorkspaceProjectPicker struct {
	Node, Selected string
	Select         func(string)
}

// Worktree is a checkout of a project.
type Worktree struct {
	Branch string
	Main   bool
}

// RepositoryKind is what the worktree's folder is.
type RepositoryKind int

const (
	Inspecting  RepositoryKind = iota // the inspection runs
	Git                               // a Git repository
	Directory                         // a plain folder: no worktrees
	Unavailable                       // the folder is gone
)

// Repository is the inspection of the conversation's worktree: its kind
// and the branch checked out, or the short HEAD when detached.
type Repository struct {
	Kind   RepositoryKind
	Branch string // "" when neither: composer_branch_none
}

// ReferenceKind is what a Reference names, or does once chosen.
type ReferenceKind int

const (
	Page             ReferenceKind = iota // opens its Children
	File                                  // a file of the worktree
	Folder                                // a folder: a page whose first row selects it
	Agent                                 // a role recipient
	Session                               // another conversation
	Location                              // the host, project or worktree
	Database                              // a database or table
	Skill                                 // a plugin's skill
	Plugin                                // a plugin of the catalog
	Prompt                                // a / command putting Insert in the draft
	ModeCommand                           // a / command choosing the mode Insert names
	ModelCommand                          // a / command choosing the model Insert names
	EffortCommand                         // a / command choosing the effort Insert names
	Compact                               // /compact: compacts the conversation
	NewSession                            // /new: starts a new conversation session
	AttachFiles                           // opens the window's file picker
	Element                               // an element picked in the browser: its chip stands for its attachments
	TeamReference                         // a team recipient in a group chat, exclusive with Agent
	ProjectReference                      // a selected project, not an execution location or recipient
	Entity                                // a product-owned entity reference (e.g. board task)
)

// Reference is a row of the @ and / pickers (live/references): a page of
// more rows, or something chosen into the draft as an inline chip.
type Reference struct {
	// Source identifies the owning dynamic picker page.
	Source      string
	ID          string
	Kind        ReferenceKind
	Label       string // shown as is; an i18n key for pages (Key)
	Key         bool   // Label and Description are i18n keys
	Description string
	Icon        *ui.SVG
	// Avatar is a team or role's saved avatar identifier (or "" for its default
	// generated avatar); TeamReference and Agent rows draw their avatar instead
	// of a generic icon.
	Avatar string
	// Members are a TeamReference's member portraits (BotAvatar values),
	// which draw the squad's avatar (kit.SquadAvatar).
	Members []string
	// Alias is a word the filter matches besides the label, as "files".
	Alias string
	// Insert is what a command puts in the draft or chooses, or a recipient's
	// captured payload.
	Insert   string
	Children []Reference
	// Group is the i18n key (or literal text when GroupLiteral is true) of the
	// heading the picker shows over the first row of a run of rows sharing it; "" for none.
	Group        string
	GroupLiteral bool
	// Badge is an optional trailing tag shown on picker rows (e.g. project name).
	Badge string
	// DotColor, when non-transparent, draws a status dot on picker rows and chips.
	DotColor s.Color
	// chipStarts holds the selected occurrences in the draft (rune offsets).
	// Nil leaves legacy text-backed references unchanged.
	chipStarts []int
}

// Attachment is a file of the draft (live/attachments). The composer adds
// one for each file chosen, dropped or pasted and hands it to
// Actions.Upload; the backend moves its Status and Progress on.
type Attachment struct {
	ID, Name, Mime string
	Size           int64
	// Image is a picture's thumbnail, nil for other files or until it
	// decodes.
	Image ui.ImageSource
	// ImageRevision identifies the original when Image is scaled down.
	ImageRevision string
	// Path is where a dropped or chosen file is; Data a pasted picture's
	// PNG bytes.
	Path string
	// OpenPicked reopens only the regular file admitted by a scoped picker.
	OpenPicked func() (*os.File, error) `json:"-"`
	PickedName string                   `json:"-"` // Display-only relative name within the selected folder.
	ProductKey string                   `json:"-"` // Identifies a native product's file within its mounted draft.
	Data       []byte
	Status     AttachmentStatus
	Progress   float32 // 0 to 1 while Sending
	Error      string  // i18n key while Failed
	// Chip is the ID of the reference whose chip in the draft stands for
	// this file, as an element picked in the browser: it has no card in the
	// attachment row and leaves with its chip.
	Chip string
}

// MaxAttachments is how many files a message carries (chat_attachment_limit).
const MaxAttachments = 8

// DictationPhase is where voice input is.
type DictationPhase int

const (
	Idle DictationPhase = iota
	PreparingSpeech
	Recording
	Transcribing
)

// Dictation is voice input's state, which the backend moves on: the phase
// and, while recording, the last levels of the microphone, 0 to 1.
type Dictation struct {
	Chat        *VoiceChat
	Preparation string // localized installation progress while preparing
	Phase       DictationPhase
	Levels      []float32
}

// Message is what Send and Queue take: the draft's text, its files, the
// references chipped into it, and the choices it runs with.
type Message struct {
	LongTask    bool
	Text        string
	Attachments []*Attachment
	References  []Reference
	Mode        Mode
	Permission  Permission
	Model       string
	Effort      string
	Features    map[string]string
	Team        string
	// The editor's text before normalization, and the host of its files.
	draftText, draftHost string
}
