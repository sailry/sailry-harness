package botdesktop

import (
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

// PageID is the stable navigation ID for the Harness Bot & Group workspace.
const PageID shell.Page = "page:bot"

// botIcon identifies the Bot workspace using the shared Sailry Bot mascot silhouette.
var botIcon = icons.Bot

var linkPrioritySeq atomic.Int64

// Register returns a shell.Module that installs the native Bot & Group
// workspace page, its embedded locales, and the sailry-bot:// deep-link scheme.
// Calling Register again on the same Assembly (for example when a product
// layers options on top of desktop.HarnessModules()) replaces the prior PageID
// entry cleanly without duplicating locales or panicking on link registration.
func Register(opts ...Option) shell.Module {
	cfg := defaultConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return func(assembly *shell.Assembly) {
		router := &botLinkRouter{cfg: cfg}
		paneHost := newBotPaneHost()
		page := shell.NativePage{
			Page:     PageID,
			HideRail: cfg.sidebarEmbed,
			Feature: shell.Feature{
				ID:            string(PageID),
				Icon:          botIcon,
				Label:         "bot_page_title",
				DefaultPinned: true,
			},
			BindWindow: func(window shell.WindowContext) shell.WindowBinding {
				services, ok := viewapi.WindowServices(window.Context)
				if !ok {
					return shell.WindowBinding{}
				}
				ctrl := newController(window.Context, services, window.Visible, cfg, router)
				ctrl.paneHost = paneHost
				ctrl.windowApp = window.App
				paneHost.attach(window.App, ctrl)
				binding := shell.WindowBinding{
					OpenSession:     ctrl.openSession,
					OpenSubview:     ctrl.handleDeepLink,
					RailUnread:      ctrl.railUnread,
					Render:          ctrl.render,
					Slots:           ctrl.slots,
					Sync:            ctrl.sync,
					Close:           ctrl.close,
					WorkspaceTarget: ctrl.workspaceTarget,
				}
				if cfg.sidebarEmbed {
					binding.SidebarSections = ctrl.sidebarSections
					binding.WelcomeTargets = ctrl.welcomeTargets
				}
				return binding
			},
			Render: func(c *ui.Context, _ *shell.App) {
				kit.Result(c, kit.ResultProps{
					Icon:     botIcon,
					Title:    i18n.T(c, "bot_page_title"),
					SubTitle: i18n.T(c, "bot_sidebar_empty_hint"),
				}).Grow(1).Justify(ui.Center)
			},
		}
		if idx := slices.IndexFunc(assembly.WorkspacePages, func(p shell.NativePage) bool { return p.Page == PageID }); idx >= 0 {
			router.register(assembly, int(linkPrioritySeq.Add(1)))
			assembly.WorkspacePages[idx] = page
			assembly.SetWorkspacePane(paneHost.workspacePane())
			return
		}
		router.register(assembly, 0)
		assembly.RegisterMarkdownBlock("sailry-ask", renderBotAskMarkdownBlock)
		if !assembly.HasWorkspacePane(PaneKind) {
			assembly.RegisterWorkspacePane(paneHost.workspacePane())
		}
		assembly.WorkspacePages = append(assembly.WorkspacePages, page)
		assembly.Locales = append(assembly.Locales, Locales)
	}
}

type botLinkRouter struct {
	cfg   config
	mu    sync.RWMutex
	ctrls []*controller
}

func parseBotSchemeKey(rawURL string) (kind, id, key string, ok bool) {
	trimmed := strings.TrimSpace(rawURL)
	scheme, rest, hasScheme := strings.Cut(trimmed, "://")
	if !hasScheme || !strings.EqualFold(scheme, "sailry-bot") {
		return "", "", "", false
	}
	rest = strings.TrimPrefix(rest, "/")
	kind, id, ok = strings.Cut(rest, "/")
	if !ok {
		return "", "", "", false
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	id = strings.TrimSpace(id)
	if slash := strings.IndexByte(id, '/'); slash >= 0 {
		id = id[:slash]
	}
	if kind == "" || id == "" {
		return "", "", "", false
	}
	key = bot.NormalizeContactKey(kind + ":" + id)
	if key == "" {
		return "", "", "", false
	}
	return kind, id, key, true
}

func (r *botLinkRouter) lookupContact(node protocol.NodeID, key string) (ContactView, bool) {
	r.mu.RLock()
	ctrls := slices.Clone(r.ctrls)
	r.mu.RUnlock()
	if len(ctrls) == 0 {
		return ContactView{}, false
	}
	for i := len(ctrls) - 1; i >= 0; i-- {
		ctrl := ctrls[i]
		if ctrl == nil {
			continue
		}
		if node != (protocol.NodeID{}) && ctrl.activeNode() != node {
			continue
		}
		if ct, ok := ctrl.contactByKey[key]; ok {
			return ct, true
		}
	}
	for i := len(ctrls) - 1; i >= 0; i-- {
		ctrl := ctrls[i]
		if ctrl == nil {
			continue
		}
		if ct, ok := ctrl.contactByKey[key]; ok {
			return ct, true
		}
	}
	return ContactView{}, false
}

func (r *botLinkRouter) register(assembly *shell.Assembly, priority int) {
	if assembly == nil {
		return
	}
	assembly.RegisterLinkSchemeWithPriority(priority, shell.LinkSchemeSpec{
		Scheme:    "sailry-bot",
		Clickable: false,
		Decorate: func(_ *ui.Context, node protocol.NodeID, dest string) (shell.LinkDecoration, bool) {
			kind, id, key, ok := parseBotSchemeKey(dest)
			if !ok {
				return shell.LinkDecoration{NonInteractive: true, HideTooltip: true}, true
			}
			ct, found := r.lookupContact(node, key)
			var draw func(p *ui.Painter, rect ui.Rect)
			switch {
			case found && ct.Kind == "group":
				teamID := ct.ID
				members := slices.Clone(ct.MemberAvatars)
				draw = func(p *ui.Painter, rect ui.Rect) {
					kit.DrawSquadAvatar(p, rect, teamID, members)
				}
			case found:
				avatar := ct.Icon
				if avatar == "" {
					avatar = kit.BotAvatarFor(ct.ID)
				}
				draw = func(p *ui.Painter, rect ui.Rect) {
					kit.DrawBotAvatar(p, rect, avatar)
				}
			case kind == "team":
				teamID := id
				draw = func(p *ui.Painter, rect ui.Rect) {
					kit.DrawSquadAvatar(p, rect, teamID, nil)
				}
			default:
				avatar := kit.BotAvatarFor(id)
				draw = func(p *ui.Painter, rect ui.Rect) {
					kit.DrawBotAvatar(p, rect, avatar)
				}
			}
			tip := ""
			if found {
				tip = strings.TrimSpace(ct.Description)
			}
			return shell.LinkDecoration{
				Draw:           draw,
				Tooltip:        tip,
				HideTooltip:    tip == "",
				NonInteractive: true,
			}, true
		},
	})
}

func (r *botLinkRouter) attach(ctrl *controller) {
	r.mu.Lock()
	r.ctrls = append(r.ctrls, ctrl)
	r.mu.Unlock()
}

func (r *botLinkRouter) detach(ctrl *controller) {
	r.mu.Lock()
	if idx := slices.Index(r.ctrls, ctrl); idx >= 0 {
		r.ctrls = slices.Delete(r.ctrls, idx, idx+1)
	}
	r.mu.Unlock()
}

type convKey struct {
	node protocol.NodeID
	key  string
}

type roleMeta struct {
	Skills      []string
	Model       string
	Description string
}

type teamMeta struct {
	Model        string
	Description  string
	Lead         *protocol.RoleID
	Members      []protocol.RoleID
	MemberModels map[protocol.RoleID]string
}

type contactMemoryRead struct {
	node     protocol.NodeID
	target   string
	revision uint64
	cancel   context.CancelFunc
	done     bool
	failed   bool
	entries  []viewapi.MemorySummary
}

type controller struct {
	ctx              context.Context
	cancel           context.CancelFunc
	services         viewapi.Services
	visible          func() bool
	cfg              config
	router           *botLinkRouter
	paneHost         *botPaneHost
	windowApp        *shell.App
	pendingInspector string
	unsubscribe      func()
	closed           bool

	sidebarQuery    string
	sidebarSort     int // 0=updated, 1=created, 2=name
	sidebarArchived bool
	selectedNode    protocol.NodeID
	selectedKey     string
	profileKey      string

	contacts     []ContactView
	contactByKey map[string]ContactView
	sessions     map[protocol.SessionID]viewapi.Session
	roleDetails  map[string]roleMeta
	teamDetails  map[string]teamMeta
	memoryRev    uint64

	// Node-backed bot module state (permissions + IM channels + statuses).
	stateNode          protocol.NodeID
	stateLoaded        bool
	stateLoading       bool
	stateRetryAt       time.Time
	contactPermissions map[string]protocol.Permission
	pinnedContacts     map[string]int64
	channels           []bot.ChannelConfig
	channelStatuses    []bot.IMChannelStatus
	builtinDrivers     []bot.ChannelDriver

	conversations     map[convKey]viewapi.Conversation
	paneConversations map[string]viewapi.Conversation
	sessionPreviews   map[protocol.SessionID]sessionPreviewEntry
	previewNode       protocol.NodeID
	previewWanted     map[protocol.SessionID]sessionPreviewVersion
	previewRead       *sessionPreviewRead
	contactMemories   *contactMemoryRead
	pageLifetime      uint64
}

func newController(parent context.Context, services viewapi.Services, visible func() bool, cfg config, router *botLinkRouter) *controller {
	ctx, cancel := context.WithCancel(parent)
	ctrl := &controller{
		ctx:                ctx,
		cancel:             cancel,
		services:           services,
		visible:            visible,
		cfg:                cfg,
		router:             router,
		selectedNode:       services.Node,
		contactByKey:       make(map[string]ContactView),
		sessions:           make(map[protocol.SessionID]viewapi.Session),
		roleDetails:        make(map[string]roleMeta),
		teamDetails:        make(map[string]teamMeta),
		contactPermissions: make(map[string]protocol.Permission),
		pinnedContacts:     make(map[string]int64),
		builtinDrivers:     slices.Clone(bot.ChannelDrivers),
		conversations:      make(map[convKey]viewapi.Conversation),
		paneConversations:  make(map[string]viewapi.Conversation),
	}
	if router != nil {
		router.attach(ctrl)
	}
	attachBotAskController(ctrl)
	if services.OnChange != nil {
		ctrl.unsubscribe = services.OnChange(func() {
			ctrl.invalidate()
		})
	}
	return ctrl
}

func (p *controller) invalidate() {
	if p.services.Wake != nil {
		p.services.Wake()
	}
}

func (p *controller) close() {
	if p.closed {
		return
	}
	p.closed = true
	p.resetSessionPreviews()
	if p.router != nil {
		p.router.detach(p)
	}
	if p.paneHost != nil {
		p.paneHost.detach(p.windowApp, p)
	}
	detachBotAskController(p)
	if p.unsubscribe != nil {
		p.unsubscribe()
		p.unsubscribe = nil
	}
	p.clearContactMemories()
	for _, conv := range p.conversations {
		if conv.Close != nil {
			conv.Close()
		}
	}
	clear(p.conversations)
	for _, conv := range p.paneConversations {
		if conv.Close != nil {
			conv.Close()
		}
	}
	clear(p.paneConversations)
	p.cancel()
}

func (p *controller) activeNode() protocol.NodeID {
	if p.selectedNode != (protocol.NodeID{}) {
		return p.selectedNode
	}
	return p.services.Node
}

func (p *controller) connected() bool {
	return p.services.Connected != nil && p.services.Connected()
}

func (p *controller) contactBadge(c *ui.Context, ct ContactView) SidebarBadge {
	var badge SidebarBadge
	if c == nil {
		return badge
	}
	for _, dec := range p.cfg.sidebarDecorators {
		b := dec(c, ct)
		badge.WaitingCount += b.WaitingCount
		badge.Running = badge.Running || b.Running
		badge.Failed = badge.Failed || b.Failed
		if b.Trailing != nil {
			badge.Trailing = b.Trailing
		}
	}
	return badge
}

func (p *controller) railUnread(c *ui.Context) int {
	n := 0
	for _, ct := range p.contacts {
		badge := p.contactBadge(c, ct)
		if ct.Unread || badge.WaitingCount > 0 || badge.Failed {
			n++
		}
	}
	return n
}

func (p *controller) sync() {
	if p.closed {
		return
	}
	p.rebuildCatalog()
	if active := p.activeNode(); active != p.stateNode {
		p.stateNode = active
		p.stateLoaded = false
		p.stateRetryAt = time.Time{}
		clear(p.pinnedContacts)
	}
	if !p.stateLoaded && !p.stateLoading && p.connected() && !time.Now().Before(p.stateRetryAt) {
		p.refreshBotState()
	}
	if p.selectedKey == "" && len(p.contacts) > 0 {
		p.selectedNode = p.contacts[0].Node
		p.selectedKey = p.contacts[0].Key
	} else if p.selectedKey != "" {
		if _, ok := p.contactByKey[p.selectedKey]; !ok && len(p.contacts) > 0 {
			p.selectedNode = p.contacts[0].Node
			p.selectedKey = p.contacts[0].Key
		}
	}
	p.syncContactMemories()
}

func resolveModelDisplayName(snap *protocol.Snapshot, rm *protocol.RoleModel) string {
	if rm == nil {
		return ""
	}
	modelID := strings.TrimSpace(rm.Model)
	if modelID == "" {
		return ""
	}
	if snap != nil {
		for _, prov := range snap.Providers {
			if prov.ID != rm.Provider {
				continue
			}
			for _, m := range prov.Models {
				if m.ID == modelID && m.DisplayName != nil && strings.TrimSpace(*m.DisplayName) != "" {
					return strings.TrimSpace(*m.DisplayName)
				}
			}
		}
		for _, prov := range snap.Providers {
			for _, m := range prov.Models {
				if m.ID == modelID && m.DisplayName != nil && strings.TrimSpace(*m.DisplayName) != "" {
					return strings.TrimSpace(*m.DisplayName)
				}
			}
		}
	}
	if _, rest, ok := strings.Cut(modelID, "/"); ok && strings.TrimSpace(rest) != "" {
		return strings.TrimSpace(rest)
	}
	return modelID
}

func (p *controller) rebuildCatalog() {
	defer p.refreshSessionPreviews()
	nodeID := p.activeNode()
	var snap *protocol.Snapshot
	if p.services.Snapshot != nil {
		snap, _ = p.services.Snapshot(nodeID)
	}
	clear(p.contacts)
	p.contacts = p.contacts[:0]
	clear(p.contactByKey)
	clear(p.sessions)
	clear(p.roleDetails)
	clear(p.teamDetails)
	if snap == nil {
		return
	}
	p.memoryRev = snap.MemoryRevision

	roleByID := make(map[protocol.RoleID]protocol.RoleProfile, len(snap.Roles))
	for _, r := range snap.Roles {
		roleByID[r.ID] = r
		key := "role:" + r.ID.String()
		model := ""
		if r.Model != nil {
			model = r.Model.Model
		}
		skills := slices.Clone(r.Skills)
		for _, skill := range r.BotSkills {
			if skill.Enabled != nil && !*skill.Enabled {
				continue
			}
			if name := cmp.Or(skill.Name, skill.ID); name != "" && !slices.Contains(skills, name) {
				skills = append(skills, name)
			}
		}
		p.roleDetails[key] = roleMeta{
			Skills:      skills,
			Model:       model,
			Description: strings.TrimSpace(r.Description),
		}
	}

	type deskActivity struct {
		last          int64
		creationOrder uint64
		current       *viewapi.Session
		sessions      []viewapi.Session
		archived      []viewapi.Session
		replying      bool
	}
	desks := make(map[string]deskActivity)
	for i := range snap.Sessions {
		s := snap.Sessions[i]
		p.sessions[s.ID] = s
		if s.Project != nil || s.Delegation != nil {
			continue
		}
		target := p.deskRecipient(s)
		if target == "" {
			continue
		}
		info := desks[target]
		if s.CreationOrder > info.creationOrder {
			info.creationOrder = s.CreationOrder
		}
		if !s.Archived {
			info.sessions = append(info.sessions, s)
			if info.current == nil || s.CreationOrder > info.current.CreationOrder {
				cp := s
				info.current = &cp
			}
		} else {
			info.archived = append(info.archived, s)
		}
		if run := s.Activity.Run; run != nil {
			if !s.Archived && (run.Status == protocol.ConversationStatusRunning || run.Status == protocol.ConversationStatusQueued) {
				info.replying = true
			}
			if run.StartedMs != nil {
				info.last = max(info.last, *run.StartedMs)
			}
			if run.FinishedMs != nil {
				info.last = max(info.last, *run.FinishedMs)
			}
		}
		desks[target] = info
	}
	for target, info := range desks {
		sortByActivity := func(a, b viewapi.Session) int {
			la, lb := sessionLastActivity(a), sessionLastActivity(b)
			if la != lb {
				return cmp.Compare(lb, la)
			}
			return cmp.Compare(b.CreationOrder, a.CreationOrder)
		}
		slices.SortFunc(info.sessions, sortByActivity)
		slices.SortFunc(info.archived, sortByActivity)
		desks[target] = info
	}

	for _, r := range snap.Roles {
		key := "role:" + r.ID.String()
		icon := ""
		if r.Appearance != nil {
			icon = r.Appearance.Icon
		}
		c := ContactView{
			Key:         key,
			ID:          r.ID.String(),
			Kind:        "bot",
			Name:        strings.TrimSpace(r.Name),
			ModelName:   resolveModelDisplayName(snap, r.Model),
			Icon:        icon,
			Description: strings.TrimSpace(r.Description),
			Node:        nodeID,
		}
		if desk, found := desks[key]; found {
			c.LastActivity = desk.last
			c.CreationOrder = desk.creationOrder
			c.Replying = desk.replying
			c.Sessions = desk.sessions
			c.ArchivedSessions = desk.archived
			if desk.current != nil {
				p.applySessionMeta(&c, *desk.current)
			}
		}
		if pinnedAt, ok := p.pinnedContacts[key]; ok {
			c.Pinned = true
			c.PinnedAt = pinnedAt
		}
		p.contacts = append(p.contacts, c)
		p.contactByKey[key] = c
	}

	for _, t := range snap.Teams {
		key := "team:" + t.ID.String()
		meta := teamMeta{
			Description:  strings.TrimSpace(t.Description),
			Lead:         t.Lead,
			Members:      slices.Clone(t.Members),
			MemberModels: make(map[protocol.RoleID]string, len(t.Members)),
		}
		if t.Model != nil {
			meta.Model = strings.TrimSpace(t.Model.Model)
		}
		var avatars []string
		var members []MemberView
		for _, mid := range t.Members {
			role, ok := roleByID[mid]
			if !ok {
				continue
			}
			icon := ""
			if role.Appearance != nil {
				icon = role.Appearance.Icon
			}
			if icon == "" {
				icon = kit.BotAvatarFor(role.ID.String())
			}
			avatars = append(avatars, icon)
			if ov, ok := t.MemberModels[mid]; ok && strings.TrimSpace(ov.Model) != "" {
				meta.MemberModels[mid] = strings.TrimSpace(ov.Model)
			} else if role.Model != nil && strings.TrimSpace(role.Model.Model) != "" {
				meta.MemberModels[mid] = strings.TrimSpace(role.Model.Model)
			}
			members = append(members, MemberView{
				Key:         "role:" + role.ID.String(),
				ID:          role.ID.String(),
				Name:        strings.TrimSpace(role.Name),
				Icon:        icon,
				Description: strings.TrimSpace(role.Description),
			})
		}
		p.teamDetails[key] = meta
		c := ContactView{
			Key:           key,
			ID:            t.ID.String(),
			Kind:          "group",
			Name:          strings.TrimSpace(t.Name),
			ModelName:     resolveModelDisplayName(snap, t.Model),
			Description:   strings.TrimSpace(t.Description),
			MemberAvatars: avatars,
			Members:       members,
			Node:          nodeID,
		}
		if desk, found := desks[key]; found {
			c.LastActivity = desk.last
			c.CreationOrder = desk.creationOrder
			c.Replying = desk.replying
			c.Sessions = desk.sessions
			c.ArchivedSessions = desk.archived
			if desk.current != nil {
				p.applySessionMeta(&c, *desk.current)
			}
		}
		if pinnedAt, ok := p.pinnedContacts[key]; ok {
			c.Pinned = true
			c.PinnedAt = pinnedAt
		}
		p.contacts = append(p.contacts, c)
		p.contactByKey[key] = c
	}

	if len(snap.Roles) > 0 {
		key := bot.DefaultGroupContactKey
		meta := teamMeta{
			Members:      make([]protocol.RoleID, 0, len(snap.Roles)),
			MemberModels: make(map[protocol.RoleID]string, len(snap.Roles)),
		}
		avatars := make([]string, 0, len(snap.Roles))
		members := make([]MemberView, 0, len(snap.Roles))
		for _, role := range snap.Roles {
			meta.Members = append(meta.Members, role.ID)
			icon := ""
			if role.Appearance != nil {
				icon = role.Appearance.Icon
			}
			if icon == "" {
				icon = kit.BotAvatarFor(role.ID.String())
			}
			avatars = append(avatars, icon)
			if role.Model != nil && strings.TrimSpace(role.Model.Model) != "" {
				meta.MemberModels[role.ID] = strings.TrimSpace(role.Model.Model)
			}
			members = append(members, MemberView{
				Key:         "role:" + role.ID.String(),
				ID:          role.ID.String(),
				Name:        strings.TrimSpace(role.Name),
				Icon:        icon,
				Description: strings.TrimSpace(role.Description),
			})
		}
		p.teamDetails[key] = meta
		c := ContactView{
			Key:           key,
			ID:            bot.DefaultGroupID,
			Kind:          "group",
			Name:          i18n.In("en", "team_default"),
			MemberAvatars: avatars,
			Members:       members,
			Node:          nodeID,
			Builtin:       true,
		}
		if desk, found := desks[key]; found {
			c.LastActivity = desk.last
			c.CreationOrder = desk.creationOrder
			c.Replying = desk.replying
			c.Sessions = desk.sessions
			c.ArchivedSessions = desk.archived
			if desk.current != nil {
				p.applySessionMeta(&c, *desk.current)
			}
		}
		if pinnedAt, ok := p.pinnedContacts[key]; ok {
			c.Pinned = true
			c.PinnedAt = pinnedAt
		}
		p.contacts = append(p.contacts, c)
		p.contactByKey[key] = c
	}

	slices.SortFunc(p.contacts, func(a, b ContactView) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(b.LastActivity, a.LastActivity); c != 0 {
			return c
		}
		if a.Pinned && b.Pinned {
			if c := cmp.Compare(b.PinnedAt, a.PinnedAt); c != 0 {
				return c
			}
		}
		if a.Kind != b.Kind {
			if a.Kind == "bot" {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	for ck, conv := range p.conversations {
		if ck.node != nodeID {
			continue
		}
		if _, exists := p.contactByKey[ck.key]; !exists {
			if conv.Close != nil {
				conv.Close()
			}
			delete(p.conversations, ck)
		}
	}
}

func (p *controller) applySessionMeta(c *ContactView, s viewapi.Session) {
	if s.ID == (protocol.SessionID{}) {
		return
	}
	c.SessionID = s.ID
	c.SessionTitle = strings.TrimSpace(s.Activity.Title)
	if run := s.Activity.Run; run != nil {
		if run.StartedMs != nil {
			c.LastActivity = max(c.LastActivity, *run.StartedMs)
		}
		if run.FinishedMs != nil {
			c.LastActivity = max(c.LastActivity, *run.FinishedMs)
		}
		if run.Status == protocol.ConversationStatusRunning || run.Status == protocol.ConversationStatusQueued {
			c.Replying = true
		}
	}
	c.Unread = s.Activity.Attention.Unread
	if !c.Unread && p.services.Unread != nil {
		c.Unread = p.services.Unread(s.ID.String()) > 0
	}
	c.SessionFP = previewFingerprint(s)
}

func (p *controller) deskRecipient(s viewapi.Session) string {
	a := s.Association
	if a == nil || a.Namespace != p.cfg.namespace || a.Members != nil || s.Project != nil ||
		s.Delegation != nil || s.Config.Resource != nil || s.Config.Assistant != nil {
		return ""
	}
	switch a.Kind {
	case bot.BotDeskAssociation:
		if len(s.Roles.Profiles) == 1 && s.Roles.Team == nil && s.Roles.Profiles[0].ID.String() == a.ID {
			return "role:" + a.ID
		}
	case bot.SquadDeskAssociation:
		if a.ID == bot.DefaultGroupID && s.Roles.Team == nil && s.Roles.Execution == protocol.ConversationExecutionTeam {
			return bot.DefaultGroupContactKey
		}
		if s.Roles.Team != nil && s.Roles.Team.ID.String() == a.ID {
			return "team:" + a.ID
		}
	}
	return ""
}

func (p *controller) selectedContact() (ContactView, bool) {
	if p.selectedKey == "" {
		return ContactView{}, false
	}
	c, ok := p.contactByKey[p.selectedKey]
	return c, ok
}

func (p *controller) selectSidebarContact(ct ContactView, session protocol.SessionID) {
	if session == (protocol.SessionID{}) {
		p.selectContact(ct.Node, ct.Key)
	} else {
		p.selectContactSession(ct.Node, ct.Key, session)
	}
	if p.cfg.openInspectorOnSelect {
		p.pendingInspector = p.panelScope()
	}
}

func (p *controller) selectContact(node protocol.NodeID, key string) {
	if node != (protocol.NodeID{}) {
		p.selectedNode = node
	}
	p.selectedKey = key
	if p.services.OpenPage != nil && (p.visible == nil || !p.visible()) {
		p.services.OpenPage(string(PageID))
	}
	p.invalidate()
}

func (p *controller) selectContactSession(node protocol.NodeID, key string, sessionID protocol.SessionID) {
	p.selectContact(node, key)
	ct, ok := p.contactByKey[key]
	if !ok {
		return
	}
	conv := p.mountConversation(ct)
	if sessionID != (protocol.SessionID{}) && conv.FocusSession != nil {
		conv.FocusSession(sessionID)
	}
	p.invalidate()
}

func (p *controller) startNewContactSession(node protocol.NodeID, key string) {
	p.selectContact(node, key)
	ct, ok := p.contactByKey[key]
	if !ok {
		return
	}
	conv := p.mountConversation(ct)
	if conv.StartNewSession != nil {
		conv.StartNewSession()
	}
	p.invalidate()
}

func (p *controller) openSession(node, sessionID string) bool {
	if p == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	var targetNode protocol.NodeID
	if node != "" {
		raw, err := hex.DecodeString(node)
		if err != nil || len(raw) != len(targetNode) {
			return false
		}
		copy(targetNode[:], raw)
	} else if p.services.Node != (protocol.NodeID{}) {
		targetNode = p.services.Node
	} else {
		targetNode = p.activeNode()
	}
	if p.services.Snapshot != nil {
		if snap, ok := p.services.Snapshot(targetNode); ok && snap != nil {
			for i := range snap.Sessions {
				s := snap.Sessions[i]
				if s.ID.String() != sessionID {
					continue
				}
				if key := p.deskRecipient(s); key != "" {
					p.selectedNode = targetNode
					p.rebuildCatalog()
					p.selectContactSession(targetNode, key, s.ID)
					return true
				}
				return false
			}
		}
	}
	if sid, err := protocol.ParseSessionID(sessionID); err == nil {
		if s, ok := p.sessions[sid]; ok {
			if key := p.deskRecipient(s); key != "" {
				p.selectContactSession(targetNode, key, sid)
				return true
			}
		}
	}
	return false
}

func (p *controller) postToast(outcome kit.Outcome, msg string) {
	if p == nil || strings.TrimSpace(msg) == "" || p.services.Post == nil {
		return
	}
	p.services.Post(func(c *ui.Context) {
		if c != nil {
			kit.Toast(c, outcome, msg)
		}
	})
}

func (p *controller) fillContactPrompt(node protocol.NodeID, contactKey, text string) bool {
	if node == (protocol.NodeID{}) {
		node = p.activeNode()
	}
	contactKey = strings.TrimSpace(contactKey)
	if contactKey == "" {
		contactKey = p.selectedKey
	}
	if contactKey == "" {
		return false
	}
	ct, exists := p.contactByKey[contactKey]
	if !exists {
		return false
	}
	if contactKey != p.selectedKey {
		p.selectContact(node, contactKey)
	}
	conv, ok := p.conversations[convKey{node: node, key: contactKey}]
	if !ok {
		conv = p.mountConversation(ct)
	}
	if conv.FillPrompt != nil {
		return conv.FillPrompt(text)
	}
	return false
}

func (p *controller) sendContactPrompt(node protocol.NodeID, contactKey, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	if node == (protocol.NodeID{}) {
		node = p.activeNode()
	}
	contactKey = strings.TrimSpace(contactKey)
	if contactKey == "" {
		contactKey = p.selectedKey
	}
	if contactKey == "" {
		return false
	}
	ct, exists := p.contactByKey[contactKey]
	if !exists {
		return false
	}
	if contactKey != p.selectedKey {
		p.selectContact(node, contactKey)
	}
	conv, ok := p.conversations[convKey{node: node, key: contactKey}]
	if !ok {
		conv = p.mountConversation(ct)
	}
	if conv.SendMessage != nil && conv.SendMessage(viewapi.SendMessageRequest{Text: text}) {
		return true
	}
	if ct.SessionID != (protocol.SessionID{}) && p.services.SendMessage != nil {
		if p.services.SendMessage(node, ct.SessionID, viewapi.SendMessageRequest{Text: text}) {
			return true
		}
	}
	if conv.FillPrompt != nil {
		return conv.FillPrompt(text)
	}
	return false
}

func (p *controller) slotContext(contact ContactView) SlotContext {
	return SlotContext{
		Node:          p.activeNode(),
		CanWrite:      p.connected(),
		Services:      p.services,
		Contact:       contact,
		SelectContact: p.selectContact,
		OpenProfile:   p.showContactProfile,
		Mention: func(kind, id string) {
			if conv, ok := p.conversations[convKey{node: contact.Node, key: contact.Key}]; ok && conv.InsertMention != nil {
				conv.InsertMention(kind, id)
			}
		},
		FillContactPrompt: p.fillContactPrompt,
		SendContactPrompt: p.sendContactPrompt,
		OpenMemory:        p.services.OpenMemory,
		Invalidate:        p.invalidate,
	}
}

func (p *controller) handleDeepLink(rawURL string) bool {
	contact, _ := p.selectedContact()
	ctx := p.slotContext(contact)
	for _, fn := range p.cfg.deepLinkHandlers {
		if fn(ctx, rawURL) {
			return true
		}
	}
	_, _, key, ok := parseBotSchemeKey(rawURL)
	if !ok {
		return false
	}
	if _, found := p.contactByKey[key]; !found {
		return false
	}
	p.showContactProfile(key)
	return true
}

func (p *controller) panelScope() string {
	contact, ok := p.selectedContact()
	if !ok {
		return ""
	}
	return "bot:" + contact.Node.String() + ":" + contact.Key
}

func (p *controller) slots() shell.WorkspaceSlots {
	contact, hasContact := p.selectedContact()
	mounted := p.conversations[convKey{node: contact.Node, key: contact.Key}]
	draft := hasContact && mounted.SelectedSession != nil && mounted.SelectedSession() == (protocol.SessionID{})
	minNavigation := float32(252)
	if p.cfg.sidebarEmbed {
		// The project and contact pages share the same navigation column.
		minNavigation = shell.NavMin
	}
	return shell.WorkspaceSlots{
		PreferenceKey:       "bot-workspace",
		HideHeader:          draft,
		ConversationHeader:  true,
		MinNavigationWidth:  minNavigation,
		MinDetailsWidth:     360,
		DefaultDetailsRatio: 0.35,
		PanelScope:          p.panelScope,
		Navigation: func(c *ui.Context) {
			p.renderSidebar(c)
		},
		Title: func(c *ui.Context) {
			if !hasContact {
				return
			}
			renderContactTitle(c, contact)
		},
		Header: func(c *ui.Context) {
			if !hasContact {
				return
			}
			ui.Row(c.Key("bot-header")).Shrink(0).AlignItems(ui.Center).Gap(6).Children(func() {
				sctx := p.slotContext(contact)
				for _, action := range p.cfg.headerActions {
					action(c, sctx)
				}
				if conv, ok := p.conversations[convKey{node: contact.Node, key: contact.Key}]; ok && conv.Header != nil {
					conv.Header(c.Key(contact.Key), "")
				}
			})
		},
	}
}

func renderContactTitle(c *ui.Context, contact ContactView) {
	ui.Row(c.Key("bot-title")).AlignItems(ui.Center).Gap(8).Shrink(1).MinWidth(0).Children(func() {
		renderContactAvatar(c, contact, 26, kit.BotIdle)
		ui.Text(c.Key("name"), contact.Name).FontSize(kit.RowFont).
			TextColor(theme.Of(c).Foreground).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
	})
}

func (p *controller) render(c *ui.Context) {
	contact, ok := p.selectedContact()
	ui.Column(c.Key("bot-page")).Fill().Children(func() {
		if !ok {
			kit.Result(c, kit.ResultProps{
				Icon:     botIcon,
				Title:    i18n.T(c, "bot_sidebar_empty"),
				SubTitle: i18n.T(c, "bot_sidebar_empty_hint"),
			}).Grow(1).Justify(ui.Center)
		} else {
			sctx := p.slotContext(contact)
			for _, above := range p.cfg.aboveChatSlots {
				above(c, sctx)
			}
			conv := p.mountConversation(contact)
			if conv.Render != nil {
				conv.Render(c)
			}
		}
		// The conversation has now published the overview for this frame.
		if key := p.pendingInspector; key != "" {
			p.pendingInspector = ""
			if p.windowApp != nil && key == p.panelScope() && p.windowApp.RevealOverview(key) {
				c.Invalidate()
			}
		}
		p.renderContactProfile(c)
		p.renderChannelDialog(c)
	})
}

func (p *controller) callBotAction(action string, input any, done func(json.RawMessage, error)) {
	if p.services.PrepareOn == nil || p.services.ExecuteOn == nil || p.services.Async == nil || p.services.Post == nil {
		return
	}
	rawInput := json.RawMessage(`{}`)
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			if done != nil {
				done(nil, err)
			}
			return
		}
		rawInput = b
	}
	nodeID := p.activeNode()
	services := p.services
	ctx := p.ctx
	services.Async(func() {
		req, err := services.PrepareOn(nodeID, protocol.Command{
			Kind: "call_native_module",
			Data: &protocol.NativeModuleCall{
				Module:   bot.ModuleID,
				Scope:    protocol.NativeModuleScopeProfile,
				Action:   action,
				Input:    rawInput,
				ReadOnly: action == "get_state" || action == "start_channel_qr" || action == "poll_channel_qr",
			},
		})
		if err != nil {
			services.Post(func(*ui.Context) {
				if !p.closed && done != nil {
					done(nil, err)
				}
			})
			return
		}
		out, err := services.ExecuteOn(ctx, nodeID, req)
		var payload json.RawMessage
		if err == nil && out.Data != nil {
			switch v := out.Data.(type) {
			case *protocol.NativeModuleResult:
				if v != nil {
					payload = v.Output
				}
			case protocol.NativeModuleResult:
				payload = v.Output
			case json.RawMessage:
				payload = v
			default:
				if b, merr := json.Marshal(out.Data); merr == nil {
					var wrapped protocol.NativeModuleResult
					if json.Unmarshal(b, &wrapped) == nil && len(wrapped.Output) > 0 {
						payload = wrapped.Output
					} else {
						payload = b
					}
				}
			}
		}
		services.Post(func(*ui.Context) {
			if !p.closed && done != nil {
				done(payload, err)
			}
		})
	})
}

func (p *controller) refreshBotState() {
	nodeID := p.activeNode()
	p.stateNode = nodeID
	p.stateLoading = true
	p.callBotAction("get_state", nil, func(raw json.RawMessage, err error) {
		p.stateLoading = false
		if p.activeNode() != nodeID {
			return
		}
		if err != nil {
			p.stateRetryAt = time.Now().Add(5 * time.Second)
			return
		}
		var snap bot.StateSnapshot
		if json.Unmarshal(raw, &snap) != nil {
			p.stateRetryAt = time.Now().Add(5 * time.Second)
			return
		}
		p.stateLoaded = true
		p.stateRetryAt = time.Time{}
		if snap.ContactPermissions != nil {
			p.contactPermissions = snap.ContactPermissions
		}
		if snap.PinnedContacts != nil {
			p.pinnedContacts = snap.PinnedContacts
		} else {
			p.pinnedContacts = make(map[string]int64)
		}
		p.channels = snap.Channels
		p.channelStatuses = snap.ChannelStatuses
		if len(snap.BuiltinDrivers) > 0 {
			p.builtinDrivers = snap.BuiltinDrivers
		}
		p.rebuildCatalog()
		p.invalidate()
	})
}

func (p *controller) toggleContactPinned(contactKey string) {
	if p == nil || contactKey == "" {
		return
	}
	_, currentlyPinned := p.pinnedContacts[contactKey]
	nextPinned := !currentlyPinned
	if p.pinnedContacts == nil {
		p.pinnedContacts = make(map[string]int64)
	}
	if nextPinned {
		p.pinnedContacts[contactKey] = time.Now().UnixMilli()
	} else {
		delete(p.pinnedContacts, contactKey)
	}
	p.rebuildCatalog()
	p.invalidate()
	p.callBotAction("set_pinned", map[string]any{
		"target": contactKey,
		"pinned": nextPinned,
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			p.refreshBotState()
		}
	})
}
