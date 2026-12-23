package botnode

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/toolapi"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

// ModuleID is the stable native Node module ID for Harness modules/bot.
const ModuleID = bot.ModuleID

type module struct {
	cfg config
}

// Module returns the Harness native Node module for Bot & Group workspaces,
// external IM channels, and product extension hooks.
func Module(opts ...Option) moduleapi.Module {
	cfg := defaultConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return module{cfg: cfg}
}

var (
	_ moduleapi.Module                      = module{}
	_ moduleapi.DiscussionToolProvider      = module{}
	_ moduleapi.DirectoryDiscussionProvider = module{}
	_ moduleapi.ModelContextProvider        = module{}
	_ moduleapi.TurnCompletionObserver      = module{}
	_ moduleapi.ModuleServiceProvider       = module{}
)

func (m module) ID() string                    { return ModuleID }
func (m module) ReplacesPlugins() []string     { return nil }
func (m module) ProvidesDiscussionTools() bool { return true }

func (m module) DirectoryDiscussions() []contract.DirectoryDiscussion {
	return []contract.DirectoryDiscussion{
		{
			Namespace:             m.cfg.namespace,
			Kind:                  bot.BotDeskAssociation,
			Directory:             contract.DirectoryRole,
			ReadOnlyHistory:       true,
			ResumeHistoryOnSend:   true,
			FullConversationTools: true,
			ResolveTaskOwner:      m.cfg.resolveTaskOwner,
		},
		{
			Namespace:             m.cfg.namespace,
			Kind:                  bot.SquadDeskAssociation,
			Directory:             contract.DirectoryTeam,
			ReadOnlyHistory:       true,
			FullConversationTools: true,
			ResolveTaskOwner:      m.cfg.resolveTaskOwner,
			ResolveGroupTaskOwner: m.cfg.resolveGroupOwner,
		},
	}
}

func (m module) Catalog() []moduleapi.ToolMeta {
	var metas []moduleapi.ToolMeta
	for _, tc := range m.cfg.toolContributors {
		metas = append(metas, tc.Catalog()...)
	}
	return metas
}

func (m module) OpenModuleService(ctx context.Context, profilePath string) (moduleapi.ModuleService, error) {
	return openBotService(ctx, profilePath, m.cfg)
}

func (m module) ToolsForTurn(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation) ([]toolapi.Tool, error) {
	contact, ok, err := m.resolveLiveContact(ctx, host, inv)
	if err != nil || !ok {
		return nil, err
	}
	var tools []toolapi.Tool
	for _, tc := range m.cfg.toolContributors {
		contributed, err := tc.ToolsForContact(ctx, host, inv, contact)
		if err != nil {
			return nil, err
		}
		tools = append(tools, contributed...)
	}
	return tools, nil
}

func (m module) ModelContextForTurn(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation) ([]string, error) {
	contact, ok, err := m.resolveLiveContact(ctx, host, inv)
	if err != nil || !ok {
		return nil, err
	}
	parts := []string{basePromptForContact(contact)}
	for _, contributor := range m.cfg.promptContributors {
		extra, err := contributor(ctx, host, inv, contact)
		if err != nil {
			return nil, err
		}
		for _, part := range extra {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
	}
	return parts, nil
}

func (m module) OnTurnCompleted(ctx context.Context, host moduleapi.Host, ev moduleapi.TurnCompletionEvent) {
	if host == nil || ev.Turn == (protocol.TurnID{}) {
		return
	}
	for _, obs := range m.cfg.turnCompletionObs {
		obs(ctx, host, ev)
	}
	if strings.TrimSpace(ev.ReplyText) == "" {
		return
	}
	svc, ok := botServiceFor(host)
	if !ok || svc == nil || svc.store == nil {
		return
	}
	svc.admissionMu.Lock()
	ch, receipt, found, err := svc.store.FindReceiptByTurn(ev.Turn)
	svc.admissionMu.Unlock()
	if err != nil || !found {
		return
	}
	reply := ev.ReplyText
	for _, fn := range m.cfg.imReplyFormatters {
		if formatted := fn(ctx, host, reply); strings.TrimSpace(formatted) != "" {
			reply = formatted
		}
	}
	formatted := FormatIMPlainText(reply)
	if formatted == "" {
		return
	}
	_, queued, err := svc.store.QueueTurnReplyEffect(ch, receipt, ev.Turn, formatted)
	if err != nil || !queued {
		return
	}
	if svc.im != nil {
		svc.im.refresh()
	}
}

func (m module) matchesAssociation(a *protocol.ConversationAssociation) bool {
	return a != nil && a.Namespace == m.cfg.namespace &&
		(a.Kind == bot.BotDeskAssociation || a.Kind == bot.SquadDeskAssociation)
}

func (m module) turnOriginAllowed(inv *contract.AgentInvocation) bool {
	if inv == nil || inv.Run.TurnOrigin == nil {
		return true
	}
	if IsExternalChannelTurn(inv) {
		return true
	}
	for _, matcher := range m.cfg.turnOriginMatchers {
		if matcher(inv) {
			return true
		}
	}
	return false
}

// ResolveLiveContact revalidates the current speaker against the live directory
// for product operations that outlive tool discovery.
func ResolveLiveContact(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation, namespace string, allow TurnOriginMatcher) (ContactInfo, bool, error) {
	cfg := defaultConfig()
	WithAssociationNamespace(namespace)(&cfg)
	if allow != nil {
		WithTurnOriginMatcher(allow)(&cfg)
	}
	return (module{cfg: cfg}).resolveLiveContact(ctx, host, inv)
}

func (m module) resolveLiveContact(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation) (ContactInfo, bool, error) {
	if inv == nil || host == nil {
		return ContactInfo{}, false, nil
	}
	s := inv.Session
	a := s.Association
	if !m.matchesAssociation(a) {
		return ContactInfo{}, false, nil
	}
	if a.Members != nil || a.Channel != nil ||
		s.Archived || s.Project != nil || s.ProjectTask != nil || s.Delegation != nil || inv.ProjectTask != nil ||
		!m.turnOriginAllowed(inv) ||
		s.Config.Resource != nil || s.Config.Assistant != nil || inv.Turn.Config.Resource != nil || inv.Turn.Config.Assistant != nil {
		return ContactInfo{}, false, nil
	}
	roles := inv.Turn.Roles
	if a.Kind == bot.BotDeskAssociation {
		if roles.Team != nil || len(roles.Profiles) != 1 || roles.Profiles[0].ID.String() != a.ID {
			return ContactInfo{}, false, nil
		}
		all, err := host.ListRoles(ctx)
		if err != nil {
			return ContactInfo{}, false, err
		}
		if slices.ContainsFunc(all, func(r protocol.RoleProfile) bool { return r.ID.String() == a.ID }) {
			key := "role:" + a.ID
			return ContactInfo{
				Key:         key,
				Kind:        "bot",
				ID:          a.ID,
				Speaker:     key,
				IsGroupLead: true,
			}, true, nil
		}
		return ContactInfo{}, false, nil
	}
	// Group (SquadDeskAssociation)
	if a.ID == bot.DefaultGroupID {
		if roles.Team != nil || roles.Execution != protocol.ConversationExecutionTeam {
			return ContactInfo{}, false, nil
		}
		allRoles, err := host.ListRoles(ctx)
		if err != nil {
			return ContactInfo{}, false, err
		}
		if len(allRoles) == 0 {
			return ContactInfo{}, false, nil
		}
		speaker := ""
		if roles.SelectedRole != (protocol.RoleID{}) {
			if !slices.ContainsFunc(allRoles, func(r protocol.RoleProfile) bool { return r.ID == roles.SelectedRole }) {
				return ContactInfo{}, false, nil
			}
			speaker = "role:" + roles.SelectedRole.String()
		}
		return ContactInfo{
			Key:           bot.DefaultGroupContactKey,
			Kind:          "group",
			ID:            bot.DefaultGroupID,
			Speaker:       speaker,
			IsGroupLead:   true,
			GroupObserver: roles.GroupObserver,
		}, true, nil
	}
	if roles.Team == nil || roles.Team.ID.String() != a.ID {
		return ContactInfo{}, false, nil
	}
	all, err := host.ListTeams(ctx)
	if err != nil {
		return ContactInfo{}, false, err
	}
	for _, team := range all {
		if team.ID.String() != a.ID {
			continue
		}
		if (team.Lead != nil && roles.SelectedRole == (protocol.RoleID{})) ||
			(roles.SelectedRole != (protocol.RoleID{}) && !slices.Contains(team.Members, roles.SelectedRole)) {
			return ContactInfo{}, false, nil
		}
		speaker := ""
		if roles.SelectedRole != (protocol.RoleID{}) {
			speaker = "role:" + roles.SelectedRole.String()
		}
		isLead := team.Lead == nil || *team.Lead == roles.SelectedRole
		return ContactInfo{
			Key:           "team:" + a.ID,
			Kind:          "group",
			ID:            a.ID,
			Speaker:       speaker,
			IsGroupLead:   isLead,
			GroupObserver: roles.GroupObserver,
		}, true, nil
	}
	return ContactInfo{}, false, nil
}

// ExternalChannelOrigin returns the TurnOrigin label for an inbound IM channel turn.
func ExternalChannelOrigin(pkg string) moduleapi.TurnOrigin {
	label := "Channel"
	if trimmed := strings.TrimSpace(pkg); trimmed != "" {
		label = "Channel:" + trimmed
	}
	return moduleapi.TurnOrigin{Label: label}
}

// IsExternalChannelTurn reports whether inv was initiated by an external IM
// channel managed by Harness modules/bot.
func IsExternalChannelTurn(inv *contract.AgentInvocation) bool {
	if inv == nil || inv.Run.TurnOrigin == nil {
		return false
	}
	return inv.Run.TurnOrigin.Module == ModuleID && strings.HasPrefix(inv.Run.TurnOrigin.Label, "Channel")
}

// ContactExecutionPermission returns the configured execution permission
// (ask/smart/full) for a Bot or Group contact on host.
func ContactExecutionPermission(host moduleapi.Host, target string) protocol.Permission {
	if svc, ok := botServiceFor(host); ok && svc != nil {
		return svc.contactExecutionPermission(context.Background(), target)
	}
	return protocol.PermissionSmart
}

// DefaultDirectorySession finds the default available local discussion without
// creating one. Older module hosts support a single active discussion.
func DefaultDirectorySession(ctx context.Context, host moduleapi.Host, namespace, kind, identity string) (protocol.SessionID, error) {
	if h, ok := host.(interface {
		DefaultDirectorySession(context.Context, string, string, string) (protocol.SessionID, error)
	}); ok {
		return h.DefaultDirectorySession(ctx, namespace, kind, identity)
	}
	return host.LatestDirectorySession(ctx, namespace, kind, identity)
}

// EnsureContactSession returns the default Bot or Group desk session for target
// ("role:<uuid>" or "team:<uuid>"), creating one via the registered "bot"
// module host if none exists yet.
func EnsureContactSession(ctx context.Context, host moduleapi.Host, target string) (protocol.SessionID, error) {
	svc, ok := botServiceFor(host)
	if !ok || svc == nil {
		return protocol.SessionID{}, errors.New("bot service is not registered on host")
	}
	return svc.ensureContactSession(ctx, host, target)
}

// PostExternalMessage posts an external-sender delivery into a Bot/Group
// contact session using the registered "bot" module host.
func PostExternalMessage(ctx context.Context, host moduleapi.Host, post moduleapi.TaskDeliveryPost) (bool, error) {
	svc, ok := botServiceFor(host)
	if !ok || svc == nil {
		return false, errors.New("bot service is not registered on host")
	}
	botHost := svc.host
	if botHost == nil {
		botHost = host
	}
	if botHost == nil {
		return false, errors.New("bot host is unavailable")
	}
	return botHost.PostTaskDelivery(ctx, post)
}

// QueueContactTurn queues a turn into a Bot/Group contact session using the
// registered "bot" module host.
func QueueContactTurn(ctx context.Context, host moduleapi.Host, req moduleapi.ModuleTurn) (protocol.TurnID, error) {
	svc, ok := botServiceFor(host)
	if !ok || svc == nil {
		return protocol.TurnID{}, errors.New("bot service is not registered on host")
	}
	botHost := svc.host
	if botHost == nil {
		botHost = host
	}
	if botHost == nil {
		return protocol.TurnID{}, errors.New("bot host is unavailable")
	}
	return botHost.QueueModuleTurn(ctx, req)
}

// HasContactDispatchApproval checks the Bot module's own grant before queuing
// a dispatch request. Harness must still authorize the actual tool invocation.
func HasContactDispatchApproval(ctx context.Context, host moduleapi.Host, project protocol.ProjectID) (bool, error) {
	svc, ok := botServiceFor(host)
	if !ok || svc == nil || svc.host == nil || project == (protocol.ProjectID{}) {
		return false, nil
	}
	grants, err := svc.host.ListStandingApprovals(ctx, &project)
	if err != nil {
		return false, err
	}
	now := svc.host.Now().UnixMilli()
	return slices.ContainsFunc(grants, func(g protocol.StandingApproval) bool {
		return g.Module == ModuleID && g.Operation == protocol.ToolOperationStartProjectTask && g.Active(now) && (g.Scope.Project == nil || *g.Scope.Project == project)
	}), nil
}
