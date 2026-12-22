package botdesktop

import (
	"encoding/hex"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

// PaneKind identifies Bot and Bot-session surfaces hosted inside split panes.
const PaneKind panes.Kind = "bot"

// encodeBotPaneID encodes a Bot contact (or specific Bot child session) as a
// stable WorkspacePane ID. Delimiter "|" avoids collisions with contact keys
// such as "role:<id>" or "team:<id>".
func encodeBotPaneID(node protocol.NodeID, contactKey string, sessionID protocol.SessionID) string {
	base := node.String() + "|" + contactKey
	if sessionID != (protocol.SessionID{}) {
		return base + "|" + sessionID.String()
	}
	return base
}

func parseBotPaneID(id string) (node protocol.NodeID, contactKey string, sessionID protocol.SessionID, ok bool) {
	parts := strings.Split(id, "|")
	if len(parts) < 2 || len(parts) > 3 {
		return protocol.NodeID{}, "", protocol.SessionID{}, false
	}
	contactKey = strings.TrimSpace(parts[1])
	if contactKey == "" {
		return protocol.NodeID{}, "", protocol.SessionID{}, false
	}
	if rawNode := strings.TrimSpace(parts[0]); rawNode != "" {
		b, err := hex.DecodeString(rawNode)
		if err != nil || len(b) != len(node) {
			return protocol.NodeID{}, "", protocol.SessionID{}, false
		}
		copy(node[:], b)
	}
	if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
		parsedSess, err := protocol.ParseSessionID(parts[2])
		if err != nil {
			return protocol.NodeID{}, "", protocol.SessionID{}, false
		}
		sessionID = parsedSess
	}
	return node, contactKey, sessionID, true
}

// botPaneHost tracks live window controllers for Bot WorkspacePane callbacks
// without leaking global state across independent assemblies or tests.
type botPaneHost struct {
	mu    sync.RWMutex
	ctrls map[*shell.App]*controller
}

func newBotPaneHost() *botPaneHost {
	return &botPaneHost{ctrls: make(map[*shell.App]*controller)}
}

func (h *botPaneHost) attach(app *shell.App, ctrl *controller) {
	if h == nil || app == nil || ctrl == nil {
		return
	}
	h.mu.Lock()
	h.ctrls[app] = ctrl
	h.mu.Unlock()
}

func (h *botPaneHost) detach(app *shell.App, ctrl *controller) {
	if h == nil || app == nil {
		return
	}
	h.mu.Lock()
	if h.ctrls[app] == ctrl {
		delete(h.ctrls, app)
	}
	h.mu.Unlock()
}

func (h *botPaneHost) controllerFor(app *shell.App) *controller {
	if h == nil || app == nil {
		return nil
	}
	h.mu.RLock()
	ctrl := h.ctrls[app]
	h.mu.RUnlock()
	return ctrl
}

func (h *botPaneHost) workspacePane() shell.WorkspacePane {
	return shell.WorkspacePane{
		Kind: PaneKind,
		Icon: botIcon,
		Exists: func(a *shell.App, id string) bool {
			ctrl := h.controllerFor(a)
			if ctrl == nil || ctrl.closed {
				return false
			}
			_, contactKey, _, ok := parseBotPaneID(id)
			if !ok {
				return false
			}
			if _, found := ctrl.contactByKey[contactKey]; found {
				return true
			}
			return !ctrl.stateLoaded
		},
		Title: func(a *shell.App, c *ui.Context, id string) string {
			ctrl := h.controllerFor(a)
			if ctrl == nil {
				return i18n.T(c, "bot_page_title")
			}
			_, contactKey, sessionID, ok := parseBotPaneID(id)
			if !ok {
				return i18n.T(c, "bot_page_title")
			}
			ct, found := ctrl.contactByKey[contactKey]
			if !found {
				return i18n.T(c, "bot_page_title")
			}
			if sessionID != (protocol.SessionID{}) {
				if sess, ok := ctrl.sessions[sessionID]; ok {
					if title, _ := ctrl.botSessionTitle(c, ct, *sess); title != "" {
						return title
					}
				}
			}
			return contactDisplayName(c, ct)
		},
		HeaderTitle: func(a *shell.App, c *ui.Context, id string) {
			ctrl := h.controllerFor(a)
			if ctrl == nil || ctrl.closed {
				return
			}
			node, key, _, valid := parseBotPaneID(id)
			if ct, ok := ctrl.contactByKey[key]; valid && ok && node == ct.Node {
				renderContactTitle(c, ct)
			}
		},
		HeaderActions: func(a *shell.App, c *ui.Context, id string, size float32) {
			ctrl := h.controllerFor(a)
			if ctrl == nil || ctrl.closed {
				return
			}
			node, key, sessionID, valid := parseBotPaneID(id)
			ct, ok := ctrl.contactByKey[key]
			if !valid || !ok || node != ct.Node {
				return
			}
			conv := ctrl.mountPaneConversation(id, ct, sessionID)
			if conv.Header != nil {
				conv.Header(c, "")
			}
		},
		Render: func(a *shell.App, c *ui.Context, id string) {
			ctrl := h.controllerFor(a)
			if ctrl == nil || ctrl.closed {
				return
			}
			// SyncNativePages already published this frame before any pane mounted.
			_, contactKey, sessionID, ok := parseBotPaneID(id)
			if !ok {
				return
			}
			ct, found := ctrl.contactByKey[contactKey]
			if !found {
				kit.Result(c, kit.ResultProps{
					Icon:     botIcon,
					Title:    i18n.T(c, "bot_page_title"),
					SubTitle: i18n.T(c, "bot_sidebar_empty_hint"),
				}).Style(style.Grow(1), style.Justify(style.Center))
				return
			}
			conv := ctrl.mountPaneConversation(id, ct, sessionID)
			if conv.Render == nil {
				return
			}
			ui.Column().Key("bot-pane/"+id).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
				active := func() bool {
					a.Observe()
					host := a.ActiveWorkspacePane()
					if host.Kind != PaneKind {
						host = a.PanelTarget()
					}
					return host.Kind == PaneKind && host.ID == id
				}
				ui.Show(active, func() {
					for _, above := range ctrl.cfg.aboveChatSlots {
						ui.Dynamic(func() { above(c, ctrl.slotContext(ct)) })
					}
				})
				conv.Render(c)
				// Only the active pane owns the window's dialogs.
				ui.Show(active, func() { ctrl.renderContactProfile(c); ctrl.renderChannelDialog(c) })
			})
		},
		Close: func(a *shell.App, id string) {
			ctrl := h.controllerFor(a)
			if ctrl == nil {
				return
			}
			if conv, ok := ctrl.paneConversations[id]; ok {
				if conv.Close != nil {
					conv.Close()
				}
				delete(ctrl.paneConversations, id)
			}
		},
	}
}

func (p *controller) workspaceTarget() (panes.Target, bool) {
	if p == nil || p.closed {
		return panes.Target{}, false
	}
	ct, ok := p.selectedContact()
	if !ok || ct.Key == "" {
		return panes.Target{}, false
	}
	var activeSID protocol.SessionID
	if conv, found := p.conversations[convKey{node: ct.Node, key: ct.Key}]; found && conv.SelectedSession != nil {
		activeSID = conv.SelectedSession()
	} else if len(ct.Sessions) > 0 {
		activeSID = ct.SessionID
	}
	return panes.Target{Kind: PaneKind, ID: encodeBotPaneID(ct.Node, ct.Key, activeSID)}, true
}

func (p *controller) mountPaneConversation(paneID string, ct ContactView, pinnedSession protocol.SessionID) viewapi.Conversation {
	if mounted, ok := p.paneConversations[paneID]; ok {
		return mounted
	}
	if p.services.MountConversation == nil {
		return viewapi.Conversation{}
	}
	assoc, draft := p.deskAssociation(ct)
	if assoc == nil {
		return viewapi.Conversation{}
	}
	var renderCtx *ui.Context
	panelScope := string(PaneKind) + "-pane/" + paneID
	spec := viewapi.ConversationSpec{
		ResourcePanelScope: func() string { return panelScope },
		Node:               ct.Node,
		Match: func(s viewapi.Session) bool {
			return !p.historyDesk(s) && p.deskRecipient(s) == ct.Key
		},
		ReadOnlyHistory: func(s viewapi.Session) bool {
			return p.historyDesk(s) && p.deskRecipient(s) == ct.Key
		},
		Config:          func(c viewapi.SessionConfig) viewapi.SessionConfig { return c },
		Draft:           &draft,
		Association:     assoc,
		ProjectMentions: p.cfg.projectMentions,

		WelcomeTargetID:      encodeBotPaneID(ct.Node, ct.Key, protocol.SessionID{}),
		HideWelcomeShortcuts: true,
		HideModeControls:     true,
		HideModelControls:    ct.Kind != "bot",
		HideTurnMenus:        true,
		HideTurnChanges:      true,
		ExecutorMentions:     assoc.Kind != bot.SquadDeskAssociation,
		Prompts: func() []viewapi.ConversationPrompt {
			if renderCtx == nil {
				return nil
			}
			current, ok := p.contactByKey[ct.Key]
			if !ok {
				current = ct
			}
			for _, fn := range p.cfg.promptStarters {
				if prompts := fn(renderCtx, current); len(prompts) > 0 {
					return prompts
				}
			}
			return []viewapi.ConversationPrompt{
				{Label: i18n.T(renderCtx, "bot_prompt_summarize")},
				{Label: i18n.T(renderCtx, "bot_prompt_research")},
				{Label: i18n.T(renderCtx, "bot_prompt_plan")},
			}
		},
		Overview: func(c *ui.Context) *viewapi.ConversationOverview {
			current, ok := p.contactByKey[ct.Key]
			if !ok {
				current = ct
			}
			sctx := p.slotContext(current)
			// A split can have several sessions of the same contact. An
			// inspector mention belongs to the pane that opened this tab.
			sctx.Mention = func(kind, id string) {
				if conv := p.paneConversations[paneID]; conv.InsertMention != nil {
					conv.InsertMention(kind, id)
				}
			}
			return p.contactOverviewFor(c, sctx, p.paneConversations[paneID])
		},
		Identity: func() viewapi.ConversationIdentity {
			current, ok := p.contactByKey[ct.Key]
			if !ok {
				current = ct
			}
			return viewapi.ConversationIdentity{
				Name:        contactDisplayName(renderCtx, current),
				Description: current.Description,
				Avatar:      func(c *ui.Context, size float32) { renderContactAvatar(c, current, size, kit.BotIdle) },
			}
		},
		DefaultSpeaker: func() viewapi.ConversationIdentity {
			current, ok := p.contactByKey[ct.Key]
			if !ok {
				current = ct
			}
			return viewapi.ConversationIdentity{
				Name:   contactDisplayName(renderCtx, current),
				Avatar: func(c *ui.Context, size float32) { renderContactAvatar(c, current, size, kit.BotMotionOf(c)) },
			}
		},
		CanSend: func() bool {
			if p.closed || !p.connected() {
				return false
			}
			ready, _, _, _ := p.contactReadiness(ct)
			return ready
		},
		ComposerNotice: func(c *ui.Context) *viewapi.ComposerNotice { return p.contactComposerNotice(c, ct) },
		Permission: func() protocol.Permission {
			return p.contactPermission(ct.Key)
		},
		ComposerToolbar: func(c *ui.Context) {
			p.renderPermissionPicker(c, ct)
		},
		ComposerToolbarCompact: func(c *ui.Context) {
			p.renderPermissionPicker(c, ct)
		},
		ComposerPlaceholder: func(c *ui.Context) string {
			current, ok := p.contactByKey[ct.Key]
			if !ok {
				current = ct
			}
			name := strings.TrimSpace(current.Name)
			if name == "" {
				return ""
			}
			if current.Kind == "group" {
				return i18n.T(c, "bot_composer_placeholder_group", "name", name)
			}
			return i18n.T(c, "bot_composer_placeholder_bot", "name", name)
		},
	}
	mounted := p.mountDeskConversation(spec, ct.Key, true)
	if mounted.Render != nil && mounted.Close != nil {
		if pinnedSession != (protocol.SessionID{}) && mounted.FocusSession != nil {
			mounted.FocusSession(pinnedSession)
		}
		render := mounted.Render
		mounted.Render = func(c *ui.Context) {
			renderCtx = c
			ui.OnCleanup(func() {
				if renderCtx == c {
					renderCtx = nil
				}
			})
			render(c)
		}
		p.paneConversations[paneID] = mounted
	}
	return mounted
}
