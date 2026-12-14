// Package botnode provides Harness's native Node module for generic Bot & Group
// workspaces, external IM channels, and product extension hooks.
package botnode

import (
	"context"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

// ContactInfo describes the active Bot or Group contact in a native discussion.
type ContactInfo struct {
	// Key is the canonical contact key ("role:<uuid>" or "team:<uuid>").
	Key string
	// Kind is "bot" for a 1-on-1 Bot desk or "group" for a multi-Bot Group desk.
	Kind string
	// ID is the bare role or team UUID string.
	ID string
	// Speaker is the active speaker role key ("role:<uuid>") when speaking in a group.
	Speaker string
	// IsGroupLead is true for 1-on-1 Bot chats and for the coordinator/lead of a group.
	IsGroupLead bool
	// GroupObserver is true when multiple group members are replying and this
	// speaker is an observer rather than the action owner.
	GroupObserver bool
}

// PromptContributor injects additional transient system prompt sections for a
// Bot or Group conversation turn (for example, Sailry Code's project-task
// dispatch rules and project charter summary).
type PromptContributor func(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation, contact ContactInfo) ([]string, error)

// ToolContributor registers additional native tools for Bot/Group turns.
type ToolContributor interface {
	Catalog() []moduleapi.ToolMeta
	ToolsForContact(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation, contact ContactInfo) ([]toolapi.Tool, error)
}

// MentionCandidate describes one @ or # mention target contributed by a product module.
type MentionCandidate struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// MentionProvider returns additional mention candidates for a Bot/Group contact.
type MentionProvider func(ctx context.Context, host moduleapi.Host, contact ContactInfo) ([]MentionCandidate, error)

// PermissionProvider overrides or supplies the execution permission for a contact target.
type PermissionProvider func(ctx context.Context, host moduleapi.Host, target string) (protocol.Permission, bool)

// IMReplyFormatter optionally enriches or transforms a Bot reply before it is
// converted to plain text and sent to an external IM channel.
type IMReplyFormatter func(ctx context.Context, host moduleapi.Host, replyText string) string

// IMCommandHandler optionally intercepts an authenticated owner IM command
// (such as a numeric approval or task review shortcut) before it is queued as a
// normal conversation turn. Returning handled=true sends replyText directly.
type IMCommandHandler func(ctx context.Context, host moduleapi.Host, channel bot.ChannelConfig, session protocol.SessionID, text string) (handled bool, replyText string, err error)

// TurnOriginMatcher reports whether an invocation's TurnOrigin is authorized to
// run inside a Bot/Group contact conversation.
type TurnOriginMatcher func(inv *contract.AgentInvocation) bool

// TurnCompletionObserver receives completed-turn notifications observed by
// modules/bot (for example turns queued via QueueContactTurn).
type TurnCompletionObserver func(ctx context.Context, host moduleapi.Host, ev moduleapi.TurnCompletionEvent)

// Option configures the Harness Bot Node module.
type Option func(*config)

type config struct {
	namespace           string
	promptContributors  []PromptContributor
	toolContributors    []ToolContributor
	mentionProviders    []MentionProvider
	permissionProviders []PermissionProvider
	imReplyFormatters   []IMReplyFormatter
	imCommandHandlers   []IMCommandHandler
	turnOriginMatchers  []TurnOriginMatcher
	turnCompletionObs   []TurnCompletionObserver
	channelAdapters     []moduleapi.ChannelAdapter
	resolveTaskOwner    func(protocol.ProjectTaskOwnerSelection, protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error)
	resolveGroupOwner   func(contract.GroupTaskAssignment) (protocol.ProjectTaskOwnerSelection, error)
}

func defaultConfig() config {
	return config{
		namespace: bot.DefaultAssociationNamespace,
	}
}

// WithAssociationNamespace overrides the native discussion namespace owned by
// modules/bot (default: "sailry-bot"). Products migrating from an earlier
// namespace (such as "sailry-code") may set it to preserve existing profiles.
func WithAssociationNamespace(ns string) Option {
	return func(c *config) {
		if trimmed := strings.TrimSpace(ns); trimmed != "" {
			c.namespace = trimmed
		}
	}
}

// WithPromptContributor appends a product prompt contributor for Bot/Group turns.
func WithPromptContributor(fn PromptContributor) Option {
	return func(c *config) {
		if fn != nil {
			c.promptContributors = append(c.promptContributors, fn)
		}
	}
}

// WithToolContributor appends a product tool contributor for Bot/Group turns.
func WithToolContributor(tc ToolContributor) Option {
	return func(c *config) {
		if tc != nil {
			c.toolContributors = append(c.toolContributors, tc)
		}
	}
}

// WithMentionProvider appends a mention candidate provider for Bot/Group contacts.
func WithMentionProvider(fn MentionProvider) Option {
	return func(c *config) {
		if fn != nil {
			c.mentionProviders = append(c.mentionProviders, fn)
		}
	}
}

// WithPermissionProvider appends a permission override/lookup hook.
func WithPermissionProvider(fn PermissionProvider) Option {
	return func(c *config) {
		if fn != nil {
			c.permissionProviders = append(c.permissionProviders, fn)
		}
	}
}

// WithTaskOwnerResolver sets optional project-task owner resolution hooks on
// the Bot/Group DirectoryDiscussions registered by modules/bot.
func WithTaskOwnerResolver(
	contactFn func(protocol.ProjectTaskOwnerSelection, protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error),
	groupFn func(contract.GroupTaskAssignment) (protocol.ProjectTaskOwnerSelection, error),
) Option {
	return func(c *config) {
		c.resolveTaskOwner = contactFn
		c.resolveGroupOwner = groupFn
	}
}

// WithChannelAdapter registers one or more external ChannelAdapters on the BotService.
func WithChannelAdapter(adapters ...moduleapi.ChannelAdapter) Option {
	return func(c *config) {
		for _, a := range adapters {
			if a != nil {
				c.channelAdapters = append(c.channelAdapters, a)
			}
		}
	}
}

// WithIMReplyFormatter appends an optional formatter applied to IM turn replies
// before plain-text sanitization and outbound IM delivery.
func WithIMReplyFormatter(fn IMReplyFormatter) Option {
	return func(c *config) {
		if fn != nil {
			c.imReplyFormatters = append(c.imReplyFormatters, fn)
		}
	}
}

// WithIMCommandHandler appends an optional handler for authenticated owner IM
// commands before normal Bot conversation admission.
func WithIMCommandHandler(fn IMCommandHandler) Option {
	return func(c *config) {
		if fn != nil {
			c.imCommandHandlers = append(c.imCommandHandlers, fn)
		}
	}
}

// WithTurnOriginMatcher appends an optional turn-origin predicate admitted on
// Bot/Group contact conversations.
func WithTurnOriginMatcher(fn TurnOriginMatcher) Option {
	return func(c *config) {
		if fn != nil {
			c.turnOriginMatchers = append(c.turnOriginMatchers, fn)
		}
	}
}

// WithTurnCompletionObserver appends an observer invoked when modules/bot
// receives OnTurnCompleted for a Bot/Group conversation turn.
func WithTurnCompletionObserver(fn TurnCompletionObserver) Option {
	return func(c *config) {
		if fn != nil {
			c.turnCompletionObs = append(c.turnCompletionObs, fn)
		}
	}
}
