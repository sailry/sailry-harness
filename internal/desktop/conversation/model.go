package conversation

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// This file is the transcript's contract: the view models a backend fills
// and the actions the transcript emits. The view groups, colors and lays
// them out; it never fetches or changes them.

// RunStatus is the status of a reply's run.
type RunStatus int

const (
	Completed RunStatus = iota
	Queued
	Running
	Stopping
	Continued
	Cancelled
	Interrupted
	Failed
	Unsynced // last accepted run is active, but conversation updates are unavailable
)

// Active reports a run whose end has not been observed, keeping its work
// region and actions available. Unsynced runs do not show live animation.
func (s RunStatus) Active() bool {
	return s == Queued || s == Running || s == Stopping || s == Unsynced
}

// Phase is what an active run is doing, shown at the end of the reply.
type Phase int

const (
	PhaseNone Phase = iota
	Thinking
	Generating
	AwaitingResponse
	Compacting
	WaitingChildren // Reply.Waiting is the count
	WaitingController
	ExecutingTool
	WaitingUser
)

// Delivery describes local input before its run starts. It never enables run controls.
type Delivery uint8

const (
	NoDelivery Delivery = iota
	Sending
	WaitingToStart
)

// Turn is a conversation exchange, with input and reply when present.
type Turn struct {
	ExternalSender *protocol.ConversationExternalSender
	Origin         *Marker
	ID             string
	User           string
	// Sent is when the user message was sent; the footer shows it on hover.
	Sent time.Time
	// Images and Files are the message's attachments: thumbnails and file cards
	// under the bubble.
	Images []Image
	Files  []File
	// Segments interleave consumed guidance with the output that preceded it.
	// They share this turn's identity and reply; From indexes Reply.Blocks.
	Segments []Segment
	// InputOnly is local input whose admission has not yet been observed.
	InputOnly bool
	Delivery  Delivery
	// Arriving is a message the user just sent, shown before the Node has
	// it: its row rises into the transcript.
	Arriving bool
	// Compaction makes the turn a context compaction: a marker row, its summary
	// or failure, and no reply frame.
	Compaction *Compaction
	// Marker makes the turn one a package continued by itself: a compact
	// marker row stands in place of its input, which is the package's prompt
	// to the model and not a message of the user.
	Marker *Marker
	Reply  Reply
	// Editing turns the bubble into an editor of the message; nil shows it.
	Editing *Editing
	// Controls says which of the message's actions apply.
	Controls Controls
}

// Segment starts with its user inputs and ends before the next segment's From.
// Only the final segment carries the task's live status and reply actions.
type Segment struct {
	Inputs []Input
	From   int
}

// Input retains the identity and attachments of one user message. Attachment
// indices refer to the turn's enriched Images and Files, avoiding stale copies.
type Input struct {
	ExternalSender *protocol.ConversationExternalSender
	Origin         *Marker
	ID             string
	User           string
	Sent           time.Time
	Images         []int
	Files          []int
}

// Editing is a sent message being edited in its bubble: the text the editor
// opens with, and Pending while its replacement is in flight.
type Editing struct {
	Text    string
	Pending bool
}

// Controls is which actions of a turn apply; the zero value enables them
// all. ReadOnly, a delegated or unowned session, hides Edit and the fork
// menu; the rest disable their control. Busy is a fork or rewind of the turn
// in flight: the fork menu shows a loader and is disabled. HideWorktree
// leaves New worktree out of the fork menu: the window assembles no worktree
// actions.
type Controls struct {
	ReadOnly                             bool
	NoEdit, NoFork, NoRewind, NoWorktree bool
	HideWorktree                         bool
	// Retryable lets a read-only delegated child offer Retry on its latest
	// failed or interrupted turn without unlocking Edit, Fork or Rewind.
	Retryable bool
	// NoExport disables the export menu: the Node does not answer.
	NoExport bool
	Busy     bool
}

// Reply is the assistant's part of a turn: blocks in order.
type Reply struct {
	Status  RunStatus
	Elapsed time.Duration
	Phase   Phase
	Waiting int // children waited for, with WaitingChildren
	// LoginRecovery is an explicit sign-in action for this waiting task.
	LoginRecovery bool
	// PhaseElapsed is how long the Compacting phase has run; 0 shows none.
	PhaseElapsed time.Duration
	Blocks       []Block
	// Finished is when the run ended; the footer shows it on hover.
	Finished time.Time
	// Citations are the answer's sources, numbered links placed at their End (a
	// rune offset into the answer's text) or after it.
	Citations []Citation
	// Changes is the files the turn edited, the card after the answer; nil for
	// none.
	Changes *Changes
	// Notice marks an automatic background follow-up, not a user turn that
	// can be forked, rewound or retried.
	Notice bool
}

// BlockKind says what a block holds.
type BlockKind int

const (
	TextBlock       BlockKind = iota // Markdown in Text
	ReasoningBlock                   // the model's thinking in Text
	ToolsBlock                       // Calls, grouped by the view
	QuestionBlock                    // Question, its history row
	ChildrenBlock                    // Children: delegated runs; Calls: their launch details, if visible
	ProgressBlock                    // Steps: a task's progress
	ErrorBlock                       // the turn's failure: Label, Fields and Text
	ImagesBlock                      // Images: generated or attached pictures
	FilesBlock                       // Files: output files as cards
	SearchBlock                      // grounding: Text is the answer, Sources its pages
	RetryBlock                       // Retry: the model request retried
	VisualBlock                      // Visual: a chart or diagram the model drew
	CompactionBlock                  // Text: an automatic handoff's disclosed summary
	LimitBlock                       // the answer ended at the model's output limit
	ScreenWaitBlock                  // Text identifies the turn using the executor screen
)

// Block is one part of a reply.
type Block struct {
	// SourceTurn identifies the run that produced this Markdown, even when
	// joined runs are displayed in the same transcript row.
	SourceTurn   string `json:",omitempty"`
	Kind         BlockKind
	Text         string
	Label        string      // TextBlock: its addressed speaker; ErrorBlock: its localized title
	SpeakerRole  string      `json:",omitempty"`
	RecoveryHint string      `json:",omitempty"`
	Fields       [][2]string // ErrorBlock: diagnostic fields in display order
	Calls        []Call
	Question     *Question
	Children     []Child
	Steps        []Step
	Images       []Image
	Files        []File
	Sources      []Citation
	// Suggestions are the links of the search provider's own suggestions.
	Suggestions []Citation
	Retry       *Retry
	Visual      *Visual
}

// Image is a picture of a message: its name, size in pixels and the decoded
// source, nil while it loads. Missing is a picture that cannot show (removed,
// or past the size limits): a line of text takes its place.
type Image struct {
	ID, Name      string
	Width, Height int
	Source        ui.ImageSource
	Animation     *ui.VideoPlayer `json:"-"`
	Missing       bool
	// OriginalRevision identifies the original when Source is scaled down.
	OriginalRevision string `json:"-"`
	// Reference is how a reply's Markdown names a tool result's picture
	// (sailry-image:<Reference>): the result's ID and the picture's index.
	Reference string

	thumbnailFactsOnly bool
}

// ThumbnailFactsOnly asks the resolver for layout facts without retaining or
// requesting pixels. The tile resolves its source separately once in view.
func (i Image) ThumbnailFactsOnly() bool { return i.thumbnailFactsOnly }

// Embed is what an image standing alone in a reply's Markdown shows as:
// a picture, its file fallback, or the line that its picture is gone.
type Embed struct {
	File    *File
	Image   *Image
	Missing bool
}

// FileKind is how the file preview shows a file (content/files).
type FileKind int

const (
	TextFile     FileKind = iota // plain text
	CodeFile                     // highlighted by its extension
	MarkdownFile                 // rendered Markdown
	ImageFile                    // Image
	OtherFile                    // no native preview: the system's app opens it
	DocumentFile                 // rich document previewed by the embedded file-viewer
)

// PreviewState is what the preview of a file has come to.
type PreviewState int

const (
	PreviewReady PreviewState = iota
	PreviewLoading
	PreviewFailed
	PreviewLarge   // past the 2 MiB preview limit
	PreviewChanged // the file changed since the turn wrote it
)

// File is a file a message attached or a turn produced, as a card that opens
// its preview. Pictures use the shared image viewer.
type File struct {
	ID   string
	Path string // worktree-relative; its last element is the label
	Mime string
	Size int64
	Kind FileKind
	// Text is a text, code or Markdown file's content; Image a picture's.
	Text  string
	Image *Image
	State PreviewState
	// Editable lets Request edit act on the file.
	Editable bool
	// Document is a document the turn published: its menu exports it as HTML
	// and as an image; Exportable is whether its content can export now.
	Document, Exportable bool
	// Interactive is a published preview, which exports as HTML alone.
	Interactive bool
}

// Name is the file's label: the last element of its path.
func (f File) Name() string {
	if i := strings.LastIndexByte(f.Path, '/'); i >= 0 {
		return f.Path[i+1:]
	}
	return f.Path
}

// Citation is a source of the answer or of a search: its address, title
// and the rune offset in the answer where its mark goes (0: after it).
type Citation struct {
	URI, Title string
	End        int
}

// Retry is a model request retried: the attempt of Limit, its reason (an i18n
// key, chat_model_*) and whether it gave up. Stopped is a retry the provider
// ended for Reason before the attempts ran out.
type Retry struct {
	Request        string // shared by the attempts of one model request
	Attempt, Limit int
	Reason         string
	Progress       string // i18n key for this attempt's live draft only
	Detail         string // the provider's message, shown when opened
	Exhausted      bool
	Stopped        bool
}

// Visual is a diagram or chart the model drew, as Mermaid source, shown
// in place (visuals): a data chart natively, any other diagram by
// CrychicUI's diagram.Mermaid.
type Visual struct {
	Title   string
	Mermaid string
}

// BackgroundOutcome is how a background task ended.
type BackgroundOutcome int

const (
	OutcomeCompleted BackgroundOutcome = iota
	OutcomeFailed
	OutcomeCancelled
	OutcomeStopped
	OutcomeTimedOut
	OutcomeInterrupted
	OutcomeUnknown
	OutcomeStalled
)

// Marker is the label of a turn a package continued or a native module
// initiated: its English label, localized variants, optional fallback i18n
// key (defaulting to "turn_continued"), optional compact timestamp, and
// optional expandable instruction detail.
type Marker struct {
	Label       string
	Locales     map[string]string
	FallbackKey string
	Time        time.Time
	Detail      string
}

// CompactionState is where a context compaction is.
type CompactionState int

const (
	Compacted CompactionState = iota
	CompactionRunning
	CompactionQueued
	CompactionFailed
	CompactionCancelled
	CompactionUnneeded
	CompactionInterrupted
	CompactionUnsynced
)

// Compaction is a compaction turn: its state, the summary it wrote and,
// failed, the cause.
type Compaction struct {
	State   CompactionState
	Summary string
	Cause   string
	// Elapsed is how long the compaction ran, shown after its state.
	Elapsed time.Duration
}

// Changes is the files a turn edited, and which the user undid.
type Changes struct {
	Files  []ChangedFile
	Undone map[string]bool // by path; "" undid them all
}

// ChangedFile is an edited file: its path and line counts.
type ChangedFile struct {
	Path           string
	Added, Removed int
}

// RowState is the state text a tool row shows.
type RowState int

const (
	StateNone RowState = iota
	Denied
	StateInterrupted
	StateFailed // shown by color and the error line, without state text
	Pending     // awaiting approval
	NotExecuted
)

// Call is a tool call as the backend projected it: the label, icon and
// detail are already resolved from the tool's declaration.
type Call struct {
	// Publication identifies the result part even when ID names the tool call.
	Publication string
	// EarlyPreview exposes generated pictures inside a disclosure before delivery.
	EarlyPreview bool
	ID           string
	Name         string
	// Label is the tool's label from its declaration; LabelKey, used when
	// Label is empty, is the i18n key of a built-in tool's (tool_load_skill).
	Label, LabelKey string
	Icon            string // icons.ByName; "" falls back to settings-2
	// Detail is the captured execution content or path; Code draws it in mono.
	Detail string
	Code   bool
	Error  string
	State  RowState
	// Failed is reserved for internal tool faults. Denied, interrupted or
	// unexecuted calls use Warning. External diagnostics keep a plain row.
	Failed, Warning, Pending, Running bool
	// AwaitingModel marks a call of the latest returned batch while the run
	// waits for the model's next output: its row keeps the running sweep in
	// its settled color. The projection sets it; the view does not infer it.
	AwaitingModel bool
	// Standalone calls start their own block. Terminal calls belong to the
	// interaction area, for example a question or a plan review.
	Standalone, Terminal bool
	// ConfigureMCP offers the protected editor for a resolved server name.
	ConfigureMCP bool
	// Lines is how many lines a call's output holds and Hits how many
	// results a search found, when known: the row says them after its
	// detail.
	Lines, Hits uint64
	// Output is what expanding the row shows; nil rows have no caret.
	Output *Output
	// Background is the command the call sent to the background; nil for a
	// call that ran in place. Its outcome contributes to the row's status color.
	Background       *Background
	BackgroundDetail func() BackgroundDetail `json:"-"`
	// Load requests revision-scoped details when this disclosure first opens.
	DetailRevision string
	Load           func(apply func(*Output)) (cancel func()) `json:"-"`

	wrap   bool // view-only: the label wraps rather than truncates
	count  int  // view-only: the calls a tool's row stands for
	steady bool // view-only: the detail updates in place, without a transition
}

// Background is where a command that runs apart from its turn is: running,
// or ended with an outcome, and whether its result has reached the model.
type Background struct {
	Running bool
	// Outcome is how the command ended, once it is not running.
	Outcome BackgroundOutcome
	// Exit holds a recorded process exit code.
	Exit *int
	// Waiting is a result no turn has taken yet: it joins the next one.
	Waiting bool
	// Preview is the retained command output or diagnostic from the Host.
	Preview string
}

type BackgroundDetail struct {
	Output *Output
}

// Output is a call's result, one or more of its parts.
type Output struct {
	// Text is plain output; Command keeps only its last 100 lines.
	Text    string
	Command bool
	// Copy reads the complete retained command when Text is only a preview.
	Copy func(context.Context) `json:"-"`
	// AttachCards binds cards when this result reaches its open disclosure.
	AttachCards func() `json:"-"`
	// Paths lists the files a search or read touched.
	Paths []string
	Diff  *Diff
	Table *Table
	// Failure carries the diagnostic. ToolFailure mutes non-internal reasons.
	Failure     string
	ToolFailure bool
	Notices     []string
	// Publications are revision-bound links inside the open tool disclosure.
	Publications []File
	// Images are the pictures the tool returned, as thumbnails that open the
	// image viewer.
	Images []Image
}

// Diff is a file change preview.
type Diff struct {
	Path           string
	Added, Removed int
	Lines          []DiffLine
}

// Texts returns the lines before and after the change, for a diff
// viewer.
func (d *Diff) Texts() (old, new string) {
	var o, n strings.Builder
	for _, l := range d.Lines {
		if l.Op != '+' {
			o.WriteString(l.Text + "\n")
		}
		if l.Op != '-' {
			n.WriteString(l.Text + "\n")
		}
	}
	return o.String(), n.String()
}

// DiffLine is a line of a diff: Op is ' ', '+' or '-'.
type DiffLine struct {
	Op   byte
	Text string
}

// Table is tabular output.
type Table struct {
	Columns []string
	Rows    [][]string
}

// QuestionState is the state of a question the model asked.
type QuestionState int

const (
	QuestionPending    QuestionState = iota
	QuestionAnswered                 // answered, and the call returned
	QuestionAccepted                 // answered while the call still runs
	QuestionUnconsumed               // answered, but the run ended first
	QuestionCancelled
	QuestionDeclined
	QuestionInterrupted
	QuestionTimedOut
)

// Question is an ask_user call: its prompt, choices and answers.
type Question struct {
	CallID  string
	Prompt  string
	Options []string
	Multi   bool
	State   QuestionState
	Answers []string
}

// ChildStatus is a subagent session's status.
type ChildStatus int

const (
	ChildRunning ChildStatus = iota
	ChildCompleted
	ChildFailed
	ChildInterrupted
	ChildCancelled
	ChildQueued
	ChildStopping
	ChildContinued
)

// Child is one delegated execution. ID opens the session; Turn identifies
// this execution's transcript row even if the session is reused.
type Child struct {
	ID, Turn, Title string
	Bot             string
	Model, Effort   string
	Status          ChildStatus
	Error           string
	// Unsynced freezes animation while retaining the last accepted run status.
	Unsynced bool
	// Avatar is the avatar of the role it runs as (icons.Avatar), "" for
	// its identicon.
	Avatar string
}

// StepState is the state of a task step.
type StepState int

const (
	StepPending StepState = iota
	StepInProgress
	StepCompleted
	StepSkipped
	StepPaused
	StepBlocked
	StepFailed
)

// Step is a step of a task's progress.
type Step struct {
	Text  string
	State StepState
}

// Actions is what the transcript asks of the backend. Copying, search,
// selection and the image viewer are the view's own.
type Actions interface {
	// OpenChild opens a subagent's session.
	OpenChild(id string)
	// Retry runs a failed turn again.
	Retry(turn string)
	// ResumeLogin restores only this task's waiting model step after sign-in.
	ResumeLogin(turn string)
	// Fork starts a session from the conversation up to turn.
	Fork(turn string)
	// Rewind keeps turn and removes the later ones, once confirmed.
	Rewind(turn string)
	// Worktree creates a worktree to go on in.
	Worktree(turn string)
	// Export saves turn, or the conversation for "", as Markdown, HTML or an
	// image.
	Export(turn string, format ExportFormat)
	// Read reads the answer aloud, or stops it (reader).
	Read(turn, text string)
	// Edit opens a sent message's editor in its bubble: the backend marks
	// the turn Editing. SaveEdit replaces the turn with text; CancelEdit
	// closes the editor and restores the bubble.
	Edit(turn string)
	SaveEdit(turn, text string)
	CancelEdit(turn string)
	// OpenFile previews a file, using the image viewer for pictures.
	OpenFile(f File)
	// FileAction is a file card's menu: open it in another app, save it,
	// or ask the model to edit it.
	FileAction(f File, action FileAction)
	// ImageAction is the image viewer's Copy, Save or Open of a picture.
	ImageAction(a kit.ImageAction, im Image)
	// Undo reverts a turn's changes to path, or all of them for "", and Review
	// opens their review.
	Undo(turn, path string)
	Review(turn, path string)
	// LoadOlder asks for the page before the first turn.
	LoadOlder()
	// Quote adds a selection to the draft, quoted.
	Quote(text string)
	// Start begins a new conversation whose draft quotes a selection.
	Start(text string)
}

// ExportFormat is what a turn or conversation exports to.
type ExportFormat int

const (
	ExportMarkdown ExportFormat = iota
	ExportHTML
	ExportImage
)

// FileAction is an action of a file card's menu.
type FileAction int

const (
	OpenExternal FileAction = iota
	Download
	RequestEdit
	ExportDocumentHTML  // a published document as an HTML file
	ExportDocumentImage // a published document as a picture
	Reveal              // the file in the system's file manager
)

// Session is the conversation around its turns: its history paging, its
// connection, a diagnostic of what failed, and its usage. nil is a loaded,
// connected session at its start.
type Session struct {
	RenderTurnResult func(*ui.Context, string) `json:"-"`
	// MarkdownBlocks is local to this transcript, not shared by the window.
	MarkdownBlocks map[string]func(c *ui.Context, session, code string) bool `json:"-"`
	// ResolveImage belongs to the Node that owns this transcript, including child panes.
	ResolveImage       func(session string, image Image) Image                           `json:"-"`
	ResolveVideo       VideoResolver                                                     `json:"-"`
	ResolveViewerImage func(session string, image Image) ui.ImageSource                  `json:"-"`
	Embed              func(session, turn, dest, label string, image bool) (Embed, bool) `json:"-"`
	// OpenTurnLink routes Markdown links using the Node and turn that produced the reply.
	OpenTurnLink func(c *ui.Context, session, turn, link string) bool `json:"-"`
	// References overrides State's per-session reference bindings for this mounted transcript.
	References map[string][]Reference `json:"-"`
	// Older is how many turns come before the first one shown, 0 at the
	// start; LoadingOlder while the page before loads, OlderFailed when it
	// did not.
	Older        int
	LoadingOlder bool
	OlderFailed  bool
	// FillOnOpen fills a short viewport in the background while showing the tail.
	// Static views can show a history marker without a paging backend.
	FillOnOpen bool `json:"-"`
	// Loading is the first page loading: no turns to show yet.
	Loading bool
	// ReadOnly is a session the user cannot write to: Quote is disabled.
	ReadOnly bool
	// HideTurnMenus hides per-turn Fork/Rewind and More/Export menus in reply
	// footers (used for Bot/Squad desk discussions).
	HideTurnMenus bool
	// HideTurnChanges hides the per-turn edited-files review card (used for
	// Bot/Group desk chats without a git repository).
	HideTurnChanges bool
	// ReplyFooter, when non-nil, renders product-specific secondary metadata
	// at the end of each reply footer (always visible alongside the row).
	ReplyFooter func(c *ui.Context, turnID string, finished bool) `json:"-"`
	Connection  Connection
	Diagnostic  *Diagnostic
	Usage       *Usage
	// DefaultSpeaker, when non-empty, names the default assistant participant
	// (such as Sailry in a group chat, or the selected team/role in a Bot chat)
	// so replies without an explicit captured speaker still show an avatar and
	// name. Ordinary sessions leave it empty.
	DefaultSpeaker          string                            `json:"-"`
	DefaultSpeakerAvatar    func(c *ui.Context, size float32) `json:"-"`
	DefaultSpeakerAvatarKey string                            `json:"-"`
	// Speakers decides when a reply is headed by its speaker's avatar and
	// name. The zero value keeps a plain conversation plain even when it runs
	// as a role; a session with a DefaultSpeaker and no mode uses
	// SpeakersAlways.
	Speakers SpeakerMode `json:"-"`
}

// SpeakerMode is when a reply shows who answered. Mounted products choose
// it; the Chat page's own conversations keep SpeakersOff.
type SpeakerMode string

const (
	// SpeakersOff heads every reply with its status, time and divider only.
	// Replies where several members answer in turn still name each member.
	SpeakersOff SpeakerMode = ""
	// SpeakersAddressed heads a reply with its speaker when the reply names
	// one, as a group chat member answering an @mention does.
	SpeakersAddressed SpeakerMode = "addressed"
	// SpeakersAlways is SpeakersAddressed that falls back to the session's
	// DefaultSpeaker, so every reply of a Bot chat carries its identity.
	SpeakersAlways SpeakerMode = "always"
)

// speakerMode is the mode a session renders with.
func (s *Session) speakerMode() SpeakerMode {
	if s == nil {
		return SpeakersOff
	}
	if s.Speakers == SpeakersOff && s.DefaultSpeaker != "" {
		return SpeakersAlways
	}
	return s.Speakers
}

// Connection is the session's link to its host.
type Connection int

const (
	Connected Connection = iota
	Reconnecting
	Offline
)

// Diagnostic is a failure the session reports in detail: its heading, the
// fields of the error in order, and the raw message.
type Diagnostic struct {
	RecoveryHint string `json:",omitempty"`
	Title        string
	Fields       [][2]string
	Detail       string
}

// Usage is the session's metrics in the composer's context bar
// (conversation/usage): tokens, generation speed, estimated cost, cached
// tokens and turns, and how full the context window is (0 to 1).
type Usage struct {
	Tokens  int
	Speed   float64 // tokens a second
	Cost    float64 // USD
	Cached  int
	Turns   int
	Context float64
	// Window is the model's context window in tokens, which the context
	// ring's tooltip measures Context against; 0 where none is known.
	Window int
}

// Active reports a child that is still executing.
func (s ChildStatus) Active() bool { return s == ChildRunning || s == ChildStopping }

// Finished reports a child execution that ended with an outcome of its own.
func (s ChildStatus) Finished() bool {
	return s == ChildCompleted || s == ChildFailed || s == ChildInterrupted || s == ChildCancelled
}
