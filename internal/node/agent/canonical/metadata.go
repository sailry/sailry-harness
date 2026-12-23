package canonical

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type Metadata struct {
	Input        *Input        `json:"input,omitempty"`
	Presentation *Presentation `json:"presentation,omitempty"`
	Execution    *Execution    `json:"execution,omitempty"`
	Context      *Context      `json:"context,omitempty"`
	State        *StateChanges `json:"state,omitempty"`
	Compaction   *Maintenance  `json:"compaction,omitempty"`
	Runtime      *Runtime      `json:"runtime,omitempty"`
}
type StateChanges struct {
	Session     map[string]json.RawMessage `json:"session,omitempty"`
	Application map[string]json.RawMessage `json:"application,omitempty"`
	User        map[string]json.RawMessage `json:"user,omitempty"`
}
type Input struct {
	ExternalSender *protocol.ConversationExternalSender `json:"external_sender,omitempty"`
	Turn           *protocol.TurnID                     `json:"turn,omitempty"`
	Source         *InputSource                         `json:"source,omitempty"`
	TextPart       *uint64                              `json:"text_part,omitempty"`
	CapabilityPart *uint64                              `json:"capability_part,omitempty"`
	NoticePart     *uint64                              `json:"notice_part,omitempty"`
	ContextPart    *uint64                              `json:"context_part,omitempty"`
	NoticeIDs      []string                             `json:"notice_ids,omitempty"`
	References     []protocol.ConversationReference     `json:"references,omitempty"`
	TurnOrigin     *protocol.TurnOrigin                 `json:"turn_origin,omitempty"`
}
type InputSource string

const (
	InputUser   InputSource = "user"
	InputParent InputSource = "parent"
	InputPlugin InputSource = "plugin"
	InputNotice InputSource = "notice"
)

type Presentation struct {
	// Speaker names the addressed responder whose actual reply this record carries.
	Speaker     string                               `json:"speaker,omitempty"`
	SpeakerRole *protocol.RoleID                     `json:"speaker_role,omitempty"`
	Groupings   map[string]protocol.ToolGrouping     `json:"groupings,omitempty"`
	Displays    map[string]protocol.ToolDisplay      `json:"displays,omitempty"`
	Tools       map[string]protocol.ToolPresentation `json:"tools,omitempty"`
	Delegations []string                             `json:"delegations,omitempty"`
	Failures    []ToolFailure                        `json:"failures,omitempty"`
}
type ToolFailure struct {
	Index   uint64               `json:"index"`
	ID      string               `json:"id"`
	Name    string               `json:"name"`
	Failure protocol.ToolFailure `json:"failure"`
	Message *string              `json:"message,omitempty"`
}
type ModelSource struct {
	ID             protocol.ProviderID           `json:"id"`
	Name           string                        `json:"name"`
	API            protocol.ConversationModelApi `json:"api"`
	Authentication protocol.Authentication       `json:"authentication"`
	Model          string                        `json:"model"`
}
type Execution struct {
	Purpose       *Purpose                                 `json:"purpose,omitempty"`
	Source        *ModelSource                             `json:"source,omitempty"`
	Media         *protocol.MediaKind                      `json:"media,omitempty"`
	Timing        *Timing                                  `json:"timing,omitempty"`
	Observation   *protocol.ConversationObservationRequest `json:"observation,omitempty"`
	Phases        *protocol.ConversationObservationPhases  `json:"phases,omitempty"`
	Retry         *protocol.ConversationRecoveryRetry      `json:"retry,omitempty"`
	ToolStarted   *ToolStarted                             `json:"tool_started,omitempty"`
	ContextTokens *uint64                                  `json:"context_tokens,omitempty"`
	// CacheProbe bills a synthetic request without measuring the session's context.
	CacheProbe bool `json:"cache_probe,omitempty"`
	// Preserve the projection policy used when this tool batch first entered history.
	CostAwareAdmission bool `json:"cost_aware_admission,omitempty"`
	// Freeze the smaller per-call preview limit on the originating reply only.
	ColdPreviewBytes uint32 `json:"cold_preview_bytes,omitempty"`
	// Only newly measured, valuable prefixes may use bounded extra tool space.
	HotPrefixReserve bool `json:"hot_prefix_reserve,omitempty"`
	// Allow this batch to wait for a checkpoint if its stored cost warrants it.
	FoldAtCompaction bool `json:"fold_at_compaction,omitempty"`
	// Keep one proven append-only miss from revoking a paid segment during replay.
	PreservePaidSegment bool `json:"preserve_paid_segment,omitempty"`
}
type Purpose string

const (
	PurposeMain       Purpose = "main"
	PurposeCompaction Purpose = "compaction"
	PurposeSearch     Purpose = "search"
)

type Timing struct {
	ElapsedUs    *uint64 `json:"elapsed_us,omitempty"`
	FirstTokenUs *uint64 `json:"first_token_us,omitempty"`
}
type ToolStarted struct {
	ID   *string `json:"id,omitempty"`
	Name string  `json:"name"`
}
type Context struct {
	Captured      bool             `json:"captured"`
	Title         *string          `json:"title,omitempty"`
	Policy        *string          `json:"policy,omitempty"`
	Environment   *string          `json:"environment,omitempty"`
	Personal      *string          `json:"personal,omitempty"`
	Guides        map[string]Guide `json:"guides,omitempty"`
	RemovedGuides []string         `json:"removed_guides,omitempty"`
	LoadedTools   *[]string        `json:"loaded_tools,omitempty"`
}
type Guide struct {
	Path     string `json:"path"`
	Revision string `json:"revision"`
	Content  string `json:"content"`
}
type Maintenance struct {
	LatestInstruction *string                                 `json:"latest_instruction,omitempty"`
	Failure           *protocol.ConversationCompactionFailure `json:"failure,omitempty"`
}
type Runtime struct {
	// CompactionInputAfter places a copied request before the retained
	// exchanges, immediately after the checkpoint covering this boundary.
	CompactionInputAfter string `json:"compaction_input_after,omitempty"`

	Created            *int64                       `json:"created,omitempty"`
	After              *string                      `json:"after,omitempty"`
	UserVisible        bool                         `json:"user_visible"`
	AgentVisible       bool                         `json:"agent_visible"`
	OutputLimitReached bool                         `json:"output_limit_reached"`
	Steer              bool                         `json:"steer"`
	TurnContext        bool                         `json:"turn_context"`
	Inference          *Inference                   `json:"inference,omitempty"`
	Notes              *OperationNotes              `json:"notes,omitempty"`
	Logs               []string                     `json:"logs,omitempty"`
	FileChanges        map[string]map[string]string `json:"file_changes,omitempty"`
}

func DefaultRuntime() Runtime { return Runtime{UserVisible: true, AgentVisible: true} }

type OperationNotes struct {
	EmptyResponse      bool     `json:"empty_response,omitempty"`
	DeliveredSubagent  *string  `json:"delivered_subagent,omitempty"`
	CancelledSubagents []string `json:"cancelled_subagents,omitempty"`
	// TurnLimit marks a child turn ended by its role's action limit.
	TurnLimit bool           `json:"turn_limit,omitempty"`
	Context   *PromptContext `json:"context,omitempty"`
}
type PromptContext struct {
	// LongTaskDirective binds an isolated runtime instruction to its exact
	// text. Rewritten or mixed context must retain the ordinary message role.
	LongTaskDirective string            `json:"long_task_directive,omitempty"`
	State             string            `json:"state"`
	Parts             map[string]string `json:"parts,omitempty"`
	Retained          []string          `json:"retained,omitempty"`
}

func LongTaskDirectiveDigest(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:])
}

type Inference struct {
	Provider        string  `json:"provider"`
	RequestedModel  string  `json:"requested_model"`
	ResolvedModel   *string `json:"resolved_model,omitempty"`
	ProviderSession *string `json:"provider_session,omitempty"`
	// ReplayPrefix is the digest of the request that produced bound reasoning.
	ReplayPrefix string `json:"replay_prefix,omitempty"`
	// Persistent holds stateless Responses items for this turn only.
	Persistent *PersistentReplay `json:"persistent,omitempty"`
}

// PersistentReplay retains the original order, phases and server clock.
// Message text, tool arguments and encrypted reasoning come from the
// authorized projection at replay time.
type PersistentReplay struct {
	Scope    string          `json:"scope"`
	Deadline string          `json:"deadline"`
	Prefix   string          `json:"prefix"`
	Count    int             `json:"count"`
	Output   json.RawMessage `json:"output"`
}
