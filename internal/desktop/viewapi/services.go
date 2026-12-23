// Package viewapi defines the window-scoped service contracts shared between
// live Desktop windows and compiled view modules.
package viewapi

import (
	"context"
	"io"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type (
	Session                 = protocol.Session
	SessionConfig           = protocol.SessionConfig
	TerminalInfo            = protocol.TerminalInfo
	ConversationAssociation = protocol.ConversationAssociation
)

type Change struct {
	Cursor    string `json:"cursor"`
	Connected bool   `json:"connected"`
}

type Receipt struct {
	State  string
	Output protocol.Output
	Fault  *protocol.Fault
}

// FileImport creates a new project file. Exactly one source is allowed: an
// absolute path captured from a native picker/drop, or native clipboard data.
// Path is the requested worktree-relative destination, never a local path.
type FileImport struct {
	Worktree protocol.WorktreeID
	Path     string
	Source   string
	Data     []byte
}

type SourceFile struct {
	Reader   io.ReadCloser
	Size     uint64
	Revision string
}

type Destination struct {
	Writer  io.WriteCloser
	Publish func(context.Context) error
	Close   func()
}

type Terminal struct {
	Render func(*ui.Context)
	Focus  func()
	Close  func()
}

// ConversationDraft supplies the project, association and execution scope for
// a new conversation. A zero Project means no project. Team, Role and
// DefaultTeam are mutually exclusive; leaving all zero keeps the default scope.
type ConversationDraft struct {
	Project     protocol.ProjectID
	Association *protocol.ConversationAssociation
	Team        protocol.TeamID
	Role        protocol.RoleID
	DefaultTeam bool
}

// ConversationIdentity gives the welcome surface a name, optional description and optional avatar.
type ConversationIdentity struct {
	Name        string
	Description string
	Avatar      func(*ui.Context, float32)
	// AvatarKey identifies the default speaker's drawing inputs. Leave it
	// empty when the avatar must be redrawn on ordinary host updates.
	AvatarKey string
}

// SetModelControl lets a mount place the native model controls in a custom
// popover. The renderer and any model-specific notice are frame-local.
// Other notices stay in the tray. Nil restores the stock chip.
func (s *ConversationSpec) SetModelControl(draw func(c *ui.Context, label, draft string, compact bool, open *bool, width float32, hint *ComposerNotice, controls func(*ui.Context))) {
	s.ModelControl = draw
}

// SetModelPicker replaces the direct model list inside SetModelControl.
// The controls callback invokes draw only while rendering the picker. Options
// are a snapshot. Use its frame-local callbacks to change the active composer.
// Fixed recipients and member editors retain the native controls.
func (s *ConversationSpec) SetModelPicker(draw func(*ui.Context, kit.ModelSelectProps)) {
	s.ModelPicker = draw
}

// SetModelNotice routes a mount's model-specific guidance through its model
// control when available. The same guidance stays visible on other surfaces.
func (s *ConversationSpec) SetModelNotice(get func(*ui.Context) *ComposerNotice) {
	if get == nil {
		s.ComposerNotice = nil
		return
	}
	s.ComposerNotice = func(c *ui.Context) *ComposerNotice {
		if n := get(c); n != nil {
			hint := *n
			hint.ModelHint = true
			return &hint
		}
		return nil
	}
}

type ConversationSpec struct {
	ModelPicker  func(*ui.Context, kit.ModelSelectProps)
	ModelControl func(c *ui.Context, label, draft string, compact bool, open *bool, width float32, hint *ComposerNotice, controls func(*ui.Context))
	// ResourcePanelScope opts this transcript into its module page's shared
	// right panel. It returns the expected WorkspaceSlots.PanelScope on the
	// UI thread. An empty or mismatched scope does not admit scoped resources.
	// Nil keeps the ordinary conversation open behavior.
	ResourcePanelScope func() string
	// MarkdownBlocks binds fenced replies to this writable mount only. The
	// session ID belongs to the rendered transcript, not the current selection.
	MarkdownBlocks map[string]func(c *ui.Context, session, code string) bool
	// Node selects the execution Node whose sessions the mount opens and
	// drives: its history and Match, draft and first send, sends, Header,
	// FocusSession, SelectedSession and Identity's sessions. Zero keeps the
	// window's target Node (Services.Node). A peer must be connected when
	// the mount is made, or MountConversation returns the zero Conversation;
	// while it is away afterwards the mount is unavailable (it draws nothing
	// and refuses edits) and resumes on the same Node when the peer returns.
	// It never falls back to another Node.
	Node protocol.NodeID
	// Session pins the mount to one existing session on this Node, including a
	// listed delegated session. Once a writable, unfiltered target disappears
	// from the live inventory its mount offers an unsent draft in that location.
	// ReadOnly and Match retain their explicit admission boundary.
	Session protocol.SessionID
	Match   func(Session) bool
	// ReadOnly renders a pinned session as a transcript, without composer or
	// execution controls. It does not admit sessions outside Match.
	ReadOnly bool
	// ReadOnlyHistory admits additional sessions to an unpinned mount's
	// history picker and FocusSession. It does not select sessions automatically,
	// adopt drafts, or grant write access. Match takes precedence.
	ReadOnlyHistory func(Session) bool
	// WritableHistory admits additional sessions to an unpinned mount's
	// picker and composer only on explicit selection. The Node decides
	// whether a submitted turn makes the selected session current.
	WritableHistory func(Session) bool
	// Project is the selected project ID on this mount's execution Node. A
	// nonempty ID scopes history and the first turn to that project's worktree.
	Project string
	Profile *ComposerProfile
	// Association scopes the history and is captured on the first submitted
	// turn. When supplied, Match and Config are optional refinements.
	Association *ConversationAssociation
	// AssociationAtSend optionally supplies the association ID (empty keeps
	// Association.ID) at a draft's first send, on the UI thread. Namespace and
	// Kind stay fixed; retries of an unresolved request use the captured ID.
	// Set both Association and Match: Match then selects IDs within that
	// Namespace and Kind, including any ID the callback can supply.
	AssociationAtSend func() string
	// Config supplies a draft configuration. Its resource, if any, is
	// captured at mount time by calling Config with a default configuration.
	Config func(SessionConfig) SessionConfig
	// Draft opts into the native welcome composer and sets its draft scope.
	Draft *ConversationDraft
	// SelectWorkspaceProject offers project navigation under the composer of a
	// team or role mount. The zero ID selects No project. The callback runs on
	// the UI thread and changes the caller's workspace, not the mounted draft
	// or session's project.
	SelectWorkspaceProject func(protocol.ProjectID)
	// ProjectMentions offers projects visible on the current Node as message
	// references. Choosing one does not change the session or its worktree.
	ProjectMentions bool
	// Identity, if given, is read on the UI thread when drawing the welcome surface.
	Identity func() ConversationIdentity
	// DefaultSpeaker, if given, supplies the default assistant name and avatar
	// for replies in this mount that have no explicit addressed speaker.
	DefaultSpeaker func() ConversationIdentity
	// WelcomeTargetID opts a module draft into the shared destination picker.
	WelcomeTargetID string
	// HideWelcomeShortcuts omits development prompt cards from this mount's
	// empty conversation without replacing its identity or native composer.
	HideWelcomeShortcuts bool
	// Prompts, if given, are shown as capsules above the composer while the
	// mounted conversation has no turns. Choosing one replaces the editor's
	// text with its Text and focuses the editor; it never sends. Read on the
	// UI thread while drawing. Up to three show as given. From a longer list
	// every Pinned prompt shows first, in order, and a random choice of the
	// others fills up to three; the choice stays while that empty
	// conversation or draft shows. After a reply the capsules show the
	// Node's follow-up suggestions instead, as in every live conversation.
	Prompts func() []ConversationPrompt
	// HideNewSession makes an unpinned mount one continuous conversation, as
	// a Bot's or a lead's chat: Header shows only the history control, with
	// no new-conversation button, and nothing in the mount starts a second
	// session while one is selected. The first session still starts from
	// the draft. History can be opened by ID and ResumeConversation returns
	// to the current writable selection.
	HideNewSession bool
	// HideHistory omits the header history picker button for single-stream
	// continuous chats such as Bot DMs and Group chats.
	HideHistory bool
	// HideModeControls removes the composer's mode and permission entries,
	// including Shift+Tab and / mode commands; sends use the standard mode and
	// ask first (or Permission when provided). Models, teams, attachments and
	// references are unaffected.
	HideModeControls bool
	// HideModelControls removes the composer's model/role selector chip for
	// surfaces whose model or roster is already owned by the active Bot or Group.
	HideModelControls bool
	// Permission, when non-nil, supplies the live permission level for this
	// mounted conversation (e.g. synced from a Bot or Group contact permission
	// picker) instead of clamping discussion turns to AskFirst.
	Permission func() protocol.Permission
	// HideTurnMenus removes per-turn Fork/Rewind and More/Export menus from
	// reply footers (e.g. in Bot and Group desk chats) while keeping Copy,
	// Read aloud, Retry, and timestamps.
	HideTurnMenus bool
	// HideTurnChanges hides the per-turn edited-files review card (used for
	// Bot/Group desk chats that have no git repository).
	HideTurnChanges bool
	// ReplyFooter, when non-nil, renders product-specific secondary metadata
	// (such as per-turn credit consumption) at the end of each reply footer.
	ReplyFooter func(c *ui.Context, turnID string, finished bool)
	// ExecutorMentions makes team and role @mentions name executors for the
	// conversation's own assistant to assign: they stay in the message text
	// but are never sent as recipients, so the default speaker always
	// replies, and a message may name several of them.
	ExecutorMentions bool
	// CanSend optionally gates composer submissions without hiding the editor.
	// It is checked on the UI thread during rendering and again at submission.
	CanSend func() bool
	// Tools is optional. Its callback runs on the UI thread while mounted.
	Tools *ConversationToolObserver
	// FirstMessageContext supplies optional text appended to a new session's
	// first message. It runs on the UI thread at send time. The editor and
	// its recoverable draft are not changed, and retries of an unresolved
	// request use the originally captured text.
	FirstMessageContext func() string
	// TurnContext supplies optional hidden workbench/mode context sent in
	// ConversationInput.Context on both the first message of a new session
	// and every subsequent turn in this mounted conversation. Unlike
	// FirstMessageContext, it is never appended to the visible user message
	// text shown in the transcript.
	TurnContext func() string
	// SendBlocked temporarily holds submission while the module prepares draft
	// inputs. It does not override the Shell's existing model or upload checks.
	SendBlocked func() bool
	// ComposerTop renders above the editor. ComposerToolbar renders inline
	// beside Attach; it should use controls with intrinsic widths. If set,
	// ComposerToolbarCompact replaces it when the editor gets narrow.
	ComposerTop, ComposerToolbar func(*ui.Context)
	ComposerToolbarCompact       func(*ui.Context)
	// ComposerAttachMenu, when set, turns the composer's "+" attach button into
	// a popup menu populated by the host. pickLocal triggers the native OS file
	// picker (nil when file picking is unavailable). nil keeps direct-click attach.
	ComposerAttachMenu func(c *ui.Context, m *kit.Menu, pickLocal func())
	// ComposerNotice, when non-nil and returning a non-empty notice, renders a
	// status tray stacked onto the top edge of the composer surface (sharing the
	// queue tray's tucked layout).
	ComposerNotice func(*ui.Context) *ComposerNotice
	// ComposerPlaceholder, when non-nil and returning a non-empty string,
	// overrides the composer input placeholder for this mounted conversation.
	ComposerPlaceholder func(*ui.Context) string
	// ComposerMaxWidth, if positive, lets RenderComposer's input surface span
	// up to this width with no side gutter of its own, so a page that already
	// pads its content can align the surface with its other content. Zero
	// keeps the transcript composer's width and gutter. Render ignores it.
	ComposerMaxWidth float32
	// ComposerEditorMinHeight, if positive, raises RenderComposer's editor
	// minimum height (two lines, 42) for a start page; the editor still grows
	// to its usual maximum. Fonts and toolbar sizes are unchanged. Render
	// ignores it.
	ComposerEditorMinHeight float32
	// ComposerAbove, if set, renders a row outside the input surface, 8 above
	// it: under the activity strip and over the queue tray, which stays
	// tucked onto the surface. It takes no room of the activity strip or the
	// queue, and leaves the surface's own content as it is. Render ignores it.
	ComposerAbove func(*ui.Context)
	// EmptyState, if set, replaces the default docked empty-conversation
	// placeholder ("Start a session") when the conversation has no turns yet.
	EmptyState func(*ui.Context)
	// Overview, if set, supplies a custom floating/popover overview card for
	// this mounted conversation, reusing the shell's three-tier width layout.
	Overview func(*ui.Context) *ConversationOverview
	// SimpleMeterFooter, when non-nil, renders a simplified context ring to the
	// left of the composer's model chip showing only context window size,
	// compaction progress, and this custom footer (e.g. used/remaining credits),
	// omitting developer pace/cost telemetry tiles.
	SimpleMeterFooter func(*ui.Context)
}

// ConversationOverview supplies custom content for a mounted conversation's
// overview card (docked beside wide transcripts, or a header popover in narrow
// panes).
type ConversationOverview struct {
	// A nonempty BodyKey identifies a renderer with its own reactive
	// bindings. Change the key when its captured owner or actions change.
	BodyKey   string
	Title     string
	Icon      *ui.SVG
	Active    bool
	Badge     int
	Attention bool
	Render    func(c *ui.Context, close func())
	OnOpen    func(open bool)
}

// PanelTabSpec registers a dynamic module-owned tab in the window's right panel.
type PanelTabSpec struct {
	// OwnsInset lets a full-width scroll view inset its content only.
	OwnsInset bool
	Kind      string
	Key       string
	// Title is the static fallback tab title when TitleFunc is nil or returns empty.
	Title string
	// TitleFunc, when non-nil, is evaluated live on every frame for the tab title.
	TitleFunc func() string
	Icon      *ui.SVG
	// Busy is the static fallback spinner flag when BusyFunc is nil.
	Busy bool
	// BusyFunc, when non-nil, is evaluated live on every frame for the tab spinner.
	BusyFunc func() bool
	Render   func(*ui.Context)
	OnClose  func()
}

// DocumentTabSpec opens a read-only file or rich document preview in the
// window's right panel, falling back to the modal preview dialog when the
// active page cannot host dynamic panel tabs (for example, pages that own a
// custom WorkspaceSlots.Details column). Either Data (non-nil) or Read must
// be provided.
type DocumentTabSpec struct {
	// Key uniquely identifies the tab within the document-preview tab kind.
	// Re-opening the same Key focuses and refreshes the existing tab.
	Key string
	// Title is the tab display title; when empty, the base name of Name is used.
	Title string
	// Name is the file name or path with extension (e.g. "report.docx",
	// "notes.md") used to select the preview renderer and size limit.
	Name string
	// Icon overrides the default document tab icon when non-nil.
	Icon *ui.SVG
	// Data provides already-loaded bytes directly without an async reader.
	// Ignored when Read is non-nil.
	Data []byte
	// Read asynchronously loads the file bytes within limit (64 MiB for rich
	// documents, 4 MiB for text/images) and reports optional progress. Cancelled
	// automatically if the tab is closed or superseded.
	Read func(ctx context.Context, limit uint64, progress func(copied, total uint64)) ([]byte, error)
	// OpenExternal, when non-nil, adds an external-open action to the preview toolbar.
	OpenExternal func()
}

// MessageReference attaches a structured @mention (role, team, project, entity,
// or session) to a programmatically sent message.
type MessageReference struct {
	Kind, ID, Label string
}

// SendMessageRequest sends a message into an existing session through the
// standard composer submission pipeline without overwriting the user's draft.
type SendMessageRequest struct {
	Text       string
	Context    string
	References []MessageReference
	OnSettled  func(bool)
}

// ComposerNotice describes guidance in the toolbar or above the composer.
type ComposerNotice struct {
	Text        string
	ActionLabel string
	OnAction    func()
	Warning     bool
	// ModelHint uses the inline model control when available.
	ModelHint bool
}

// ConversationPrompt is a starter a mount offers over its empty
// conversation: Label on the capsule, Text put in the editor (Label when
// empty). Pinned keeps it among the starters when the mount offers more
// than three; all pinned prompts show even beyond three.
type ConversationPrompt struct {
	Label, Text string
	Pinned      bool
}

// ComposerProfile limits the mount to single-model execution. MatchModel
// refines the authenticated Node catalog, including when RequireTools is set.
type ComposerProfile struct {
	RequireTools, HideDevelopment bool
	MatchModel                    func(ComposerModel) bool
}

type ComposerModel struct {
	Provider string // provider ID
	Model    protocol.ConversationModel
}

// ConversationSource is a single URL citation or referenced file belonging
// strictly to the mounted session.
type ConversationSource struct {
	ID    string
	Label string
	URI   string
	Kind  string // "url" or "file"
	Open  func()
}

// DraftTransfer moves only unsent input between two writable native drafts.
// Execution settings and permissions always remain with the destination.
type DraftTransfer interface {
	MoveInputTo(DraftTransfer) bool
	ProductAttachmentKeys() ([]string, bool)
}

// ProductAttachmentKeys reports the product-owned cards still in the
// current draft, including uploads. An unavailable mount is not an empty
// draft. This exposes neither local paths nor unrelated user attachments.
func (v Conversation) ProductAttachmentKeys() ([]string, bool) {
	if v.Transfer == nil {
		return nil, false
	}
	return v.Transfer.ProductAttachmentKeys()
}

func (v Conversation) MoveDraftTo(dst Conversation) bool {
	return v.Transfer != nil && dst.Transfer != nil && v.Transfer.MoveInputTo(dst.Transfer)
}

type Conversation struct {
	Transfer DraftTransfer
	Render   func(*ui.Context)
	Header   func(*ui.Context, string)
	// SelectedSession reports the current history selection, or zero for a
	// draft or an as-yet unselected mount. Call on the UI thread.
	SelectedSession func() protocol.SessionID
	// FocusSession explicitly selects an existing session admitted by Match or
	// either history predicate. When the Node cannot open that session, the
	// mount shows its draft and returns false. Only unpinned mounts can focus.
	// Call on the UI thread.
	FocusSession func(protocol.SessionID) bool
	// StartNewSession starts a fresh unsent draft in an unpinned mount and
	// focuses its composer. Call on the UI thread.
	StartNewSession func()
	// ResumeConversation leaves explicitly selected history for the continuous mount's
	// current conversation or retained draft. Call on the UI thread.
	ResumeConversation func()
	// HasDraft reports whether the mount has unsent input or a submission
	// that is still in flight or unconfirmed. Call on the UI thread.
	HasDraft func() bool
	// PickAttachments opens an OS picker. Call on the UI thread. If accepted,
	// done runs on the UI thread after selection, while this target is current.
	PickAttachments func(AttachmentPickMode, func(AttachmentSelection, error)) bool
	// ReplaceProductAttachments, when available, stages files in this mount's
	// unsent draft without changing attachments added through the composer.
	// Call on the UI thread, including before the first render if the mount
	// resolves to a draft. An empty batch clears only the product files.
	// An admission error keeps existing cards; uploads report on their cards.
	ReplaceProductAttachments func([]ProductAttachment) error
	// ReplaceSessionProductAttachments applies the same batch rules to the
	// editable session pinned, explicitly focused or created by this mount.
	// Capture SelectedSession before loading files and pass that nonzero ID
	// on the UI thread. Never selects a session or falls back to a draft.
	ReplaceSessionProductAttachments func(protocol.SessionID, []ProductAttachment) error
	// ReadyAttachments is an ordered, all-or-nothing snapshot for submission.
	ReadyAttachments func() ([]ComposerAttachment, bool)
	// FillPrompt replaces the current editor text and requests focus. UI thread
	// only. False means the mounted target cannot currently accept this edit.
	FillPrompt func(string) bool
	// AppendPrompt stages more text without submitting or replacing unsent input.
	AppendPrompt func(string) bool
	// InsertMention inserts or replaces a structured @mention chip (kind is
	// "team" or "role", id is the bare team/role ID) in the current editor and
	// focuses it. Kind "entity" with id "<type>:<id>" instead adds the chip of
	// an entity reference the conversation offers, after the draft. UI thread
	// only.
	InsertMention func(kind, id string) bool
	// SendMessage submits a message into this mount's active session without
	// overwriting the user's composer draft. UI thread only.
	SendMessage func(SendMessageRequest) bool
	// SessionSources returns URL citations and referenced/attached files
	// belonging strictly to this mount's active session. Call on the UI thread.
	SessionSources func(*ui.Context) []ConversationSource
	// RenderComposer lays out only the native editor at its intrinsic height.
	// Render either RenderComposer or Render once per mount per frame.
	RenderComposer func(*ui.Context)
	Close          func()
}

// NodeAvailability distinguishes a temporarily unavailable executor from an
// explicitly removed relationship. Unknown devices are treated as offline.
type NodeAvailability struct {
	Label   string
	Online  bool
	Removed bool
}

// NodeInfo describes an execution Node visible to this window.
type NodeInfo struct {
	ID             protocol.NodeID
	Label          string
	Connected      bool
	Local          bool
	ProjectSources []string
	Tools          []protocol.HostTool
	CanClone       bool
}

// UsageSource identifies a Node included in usage reads and overviews.
type UsageSource struct {
	ID    protocol.NodeID
	Label string
	Local bool
}

// UsageNodeView is the current observation state of one Node in a usage overview.
type UsageNodeView struct {
	Report     *protocol.UsageReport
	Connected  bool
	Refreshing bool
	Error      *protocol.Fault
}

// UsageNodeSource pairs a Node route with its observed usage view.
type UsageNodeSource struct {
	Node  protocol.NodeID
	Entry protocol.NodeID
	View  UsageNodeView
}

// UsageScopedGroup tags a usage breakdown group with the Node that reported it.
type UsageScopedGroup struct {
	Node  protocol.NodeID
	Entry protocol.NodeID
	Group protocol.UsageGroup
}

// UsageScopedRequest tags a usage request record with its entry Node.
type UsageScopedRequest struct {
	Request protocol.UsageRequest
	Entry   protocol.NodeID
}

// UsageScopedPage is one cursor-paginated slice of merged usage requests.
type UsageScopedPage struct {
	Items   []UsageScopedRequest
	HasMore bool
}

// UsageSummary aggregates totals, time buckets, breakdown groups and requests
// across the Nodes observed by a usage overview.
type UsageSummary struct {
	Totals   protocol.UsageMetrics
	Days     []protocol.UsagePoint
	Recent   []protocol.UsagePoint
	Groups   []UsageScopedGroup
	Requests UsageScopedPage
}

// UsageOverview is one consistent snapshot produced by WatchOverview.
type UsageOverview struct {
	Sources  []UsageNodeSource
	Summary  *UsageSummary
	Complete bool
	Error    *protocol.Fault
}

// UsageWatch owns a live or sample usage overview subscription.
type UsageWatch struct {
	Refresh func(context.Context) error
	Close   func()
}

// UsageInventory holds the filter options available on one Node.
type UsageInventory struct {
	Node      protocol.NodeID
	Label     string
	Projects  []protocol.Project
	Providers []protocol.ConversationProvider
}

// UsageSample serves in-memory Demo usage reports and filter inventory without
// contacting any Node. Revision advances whenever the demo ledger changes.
type UsageSample struct {
	Revision  uint64
	Report    func(protocol.NodeID, protocol.UsageQuery) (protocol.UsageReport, error)
	Inventory func() ([]protocol.Project, []protocol.ConversationProvider)
}

// UsageServices exposes multi-node and Demo usage operations to native modules.
type UsageServices struct {
	Sources func() []UsageSource
	// WatchOverview observes usage for target, or across all active Sources
	// when target is the zero NodeID. onUpdate runs off the UI thread. Call
	// Close to release the watch; closing the window also stops active watches.
	WatchOverview func(context.Context, protocol.NodeID, protocol.UsageQuery, func(UsageOverview, error)) (UsageWatch, error)
	ReadUsage     func(context.Context, protocol.NodeID, protocol.UsageQuery) (protocol.UsageReport, error)
	Inventory     func(protocol.NodeID) (UsageInventory, bool)
	Sample        func() (*UsageSample, bool)
}

// ProviderAccount identifies a connected provider's credential binding.
// CredentialKnown is false until its credential metadata has loaded.
type ProviderAccount struct {
	Authentication     protocol.Authentication
	ProviderRevision   uint64
	Credential         protocol.CredentialID
	CredentialKnown    bool
	CredentialRevision uint64
	AccountLabel       string
	Brand              string
	PluginPackage      string
	PluginProvider     string
}

// MemoryFilter selects active entries by exact ownership. A positive Limit
// bounds a read. Entry identifies a saved entry to open directly.
type MemoryFilter struct {
	Bot, Project *string
	Limit        int
	Entry        string
}

type MemorySummary = protocol.MemorySummary

// Services belong to one window and its local Node. They are for compiled
// contributions, which expose only their scoped operations to a template.
// Requests and local file paths must come from those native operations, not
// directly from a template. Persistent operations outlive a template.
type Services struct {
	// ProfileDir is the absolute desktop preferences directory for private
	// native state. Empty for windows without a persistent local profile.
	ProfileDir string
	Node       protocol.NodeID
	Connected  func() bool
	Next       func(context.Context, string) (Change, error)
	Post       func(func(*ui.Context)) bool
	Wake       func()
	Async      func(func()) bool

	Prepare func(protocol.Command) protocol.Request
	Execute func(context.Context, protocol.Request) (protocol.Output, error)
	Settle  func(context.Context, protocol.Request) (protocol.Output, error)
	Resolve func(context.Context, protocol.Request) (Receipt, error)
	Outcome func(context.Context, protocol.Request) (protocol.RequestOutcome, error)

	// Multi-node discovery, execution, snapshots and window-wide notifications.
	Nodes func() []NodeInfo
	// NodeLabel resolves the canonical localized display name for any Node ID:
	// the local host name in the window's active locale, the peer's canonical
	// name when known or remembered, or a consistent short ID fallback.
	NodeLabel        func(protocol.NodeID) string
	NodeAvailability func(protocol.NodeID) NodeAvailability
	// ModelOptions returns the canonical kit.ModelSelect options for enabled
	// model channels on the given Node (zero NodeID selects the local Node),
	// with Mark, Brand, BrandName, Efforts, DefaultEffort, and Score populated.
	ModelOptions func(protocol.NodeID) []kit.ModelOption
	PrepareOn    func(protocol.NodeID, protocol.Command) (protocol.Request, error)
	ExecuteOn    func(context.Context, protocol.NodeID, protocol.Request) (protocol.Output, error)
	SettleOn     func(context.Context, protocol.NodeID, protocol.Request) (protocol.Output, error)
	ResolveOn    func(context.Context, protocol.NodeID, protocol.Request) (Receipt, error)
	OutcomeOn    func(context.Context, protocol.NodeID, protocol.Request) (protocol.RequestOutcome, error)
	Snapshot     func(protocol.NodeID) (*protocol.Snapshot, bool)
	// SessionExists queries the live session inventory without copying it.
	// During initial load, disconnection or recovery it returns known=false.
	SessionExists   func(node protocol.NodeID, session protocol.SessionID) (exists, known bool)
	ProviderAccount func(protocol.NodeID, protocol.ProviderID) (ProviderAccount, bool)
	Credentials     func(protocol.NodeID) map[protocol.CredentialID]protocol.Credential
	// OpenSession opens a session or, when absent or zero, the Node's new conversation.
	OpenSession func(protocol.NodeID, protocol.SessionID)
	// OpenArtifact opens a session-owned HTML artifact read-only in the current
	// page's right panel (works on Bot, Tasks, and Conversation pages).
	OpenArtifact func(node protocol.NodeID, session protocol.SessionID, artifact protocol.ArtifactID, title string) bool
	// OpenDocumentTab opens a read-only file or rich document preview in the
	// active page's right panel, falling back to the modal preview dialog when
	// the active page cannot host dynamic panel tabs. Safe to call from any goroutine.
	OpenDocumentTab func(DocumentTabSpec) bool
	// OpenDraftAt opens an unsent conversation on this Node in the given
	// project and worktree. Zero IDs select the Node's ordinary draft location.
	OpenDraftAt func(protocol.NodeID, protocol.ProjectID, protocol.WorktreeID)
	// OpenConnectorAccount binds the credentials editor to the caller's Node.
	// On close, reload account summaries without exposing credentials to the caller.
	OpenConnectorAccount func(node protocol.NodeID, provider string, closed func()) bool

	// OpenRosterEditor opens the selected Node's Bot or squad editor over
	// the window's current page, or its templates in Settings, on the UI
	// thread. Use "bot" or "squad" with an empty ID to create.
	OpenRosterEditor func(node protocol.NodeID, kind, id string) bool
	// ReadMemories runs off the UI thread. OpenMemory and NewMemory navigate on it.
	ReadMemories  func(context.Context, protocol.NodeID, MemoryFilter) ([]MemorySummary, error)
	OpenMemory    func(protocol.NodeID, MemoryFilter) bool
	NewMemory     func(protocol.NodeID, MemoryFilter) bool
	RevealDetails func()
	// OpenPanelTab opens or focuses a dynamic module-owned tab in the window's
	// right panel on the current page. UI thread only.
	OpenPanelTab func(PanelTabSpec) bool
	// UpdatePanelTab updates an open module-owned right-panel tab in place.
	UpdatePanelTab func(PanelTabSpec) bool
	// ClosePanelTab closes a module-owned right-panel tab by kind and key.
	ClosePanelTab func(kind, key string) bool
	// SendMessage sends a message into an existing session through the standard
	// composer submission pipeline without disturbing the user's draft.
	SendMessage func(node protocol.NodeID, session protocol.SessionID, req SendMessageRequest) bool
	// FillSessionDraft replaces an existing session's composer draft text and
	// focuses the editor with the caret at the end.
	FillSessionDraft func(node protocol.NodeID, session protocol.SessionID, text string) bool
	// OpenPage shows another page of this window: a page's ID, or
	// "page#subview" for one of its registered subviews (as a welcome card
	// links them), the page choosing what the subview opens. It runs on
	// the UI thread after the current frame; an unknown target is ignored.
	OpenPage func(target string)
	// HTMLView draws an HTML page in the element's place, in the same
	// sandbox as a conversation's documents: no network, no navigation
	// away, no new windows. key names the page, so one kept page reloads
	// only when html changes. It reports false where no web view can show
	// it, and the caller draws its fallback. UI thread only.
	HTMLView func(c *ui.Context, key, html string) bool
	// DocumentView draws a rich document (PDF, Office, OFD, eBook, etc.) in the
	// element's place using the sandboxed offline file-viewer. key identifies
	// the slot so the WebView reloads only when name or content changes. It
	// reports false where no WebView or bundle is available, and the caller
	// draws its fallback. UI thread only.
	DocumentView  func(c *ui.Context, key, name string, data []byte) bool
	Unread        func(string) int
	HintDismissed func(string) bool
	DismissHint   func(string)
	OnChange      func(func()) func()
	Usage         *UsageServices
	// ProjectActions opens the shared editor and confirmation on the UI thread.
	ProjectActions ProjectActions

	// Mounting and interacting with these elements run on the window's UI thread.
	TerminalLaunch    func(*ui.Context) any
	MountTerminal     func(protocol.TerminalID, func(TerminalInfo) bool) Terminal
	MountConversation func(ConversationSpec) Conversation

	// Native pickers wait for a choice; call them outside the UI thread.
	PickFiles func(context.Context) ([]string, error)
	// PickFilesOf is PickFiles offering only files of the given types.
	PickFilesOf     func(context.Context, FileTypes) ([]string, error)
	PickFolder      func(context.Context) (string, error)
	PickDestination func(context.Context, string) (string, error)
	PickSecret      func(context.Context, string) ([]byte, string, error)
	WriteClipboard  func(string) error
	Preview         func(string, func(context.Context, uint64, func(uint64, uint64)) ([]byte, error)) error
	// ImportFile streams to the specified Node without replacing existing files.
	// Call off the UI thread. A nil error means publication was acknowledged.
	ImportFile func(context.Context, protocol.NodeID, FileImport) error
	// File paths are captured by a native picker or drop, not by the template.
	OpenSource      func(context.Context, string, uint64) (SourceFile, error)
	OpenDestination func(string) (Destination, error)
	Upload          func(context.Context, protocol.StreamID, uint64, string, io.ReadCloser, func(uint64)) error
	Download        func(context.Context, protocol.StreamID, uint64, string, io.WriteCloser, func(uint64)) error
	ReleaseStream   func(protocol.StreamID)
}

type serviceKey struct{}

func WithServices(ctx context.Context, services Services) context.Context {
	return context.WithValue(ctx, serviceKey{}, services)
}

func WindowServices(ctx context.Context) (Services, bool) {
	if ctx == nil || ctx.Err() != nil {
		return Services{}, false
	}
	services, ok := ctx.Value(serviceKey{}).(Services)
	return services, ok
}

// FileTypes are the files a picker offers: their kind's name, and their
// extensions with or without the dot.
type FileTypes struct {
	Name       string
	Extensions []string
}
