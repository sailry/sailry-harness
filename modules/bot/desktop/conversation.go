package botdesktop

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

func (p *controller) contactPermission(target string) protocol.Permission {
	if perm, ok := p.contactPermissions[target]; ok &&
		(perm == protocol.PermissionAsk || perm == protocol.PermissionSmart || perm == protocol.PermissionFull) {
		return perm
	}
	return protocol.PermissionSmart
}

func (p *controller) setContactPermission(target string, perm protocol.Permission) {
	if p.contactPermissions == nil {
		p.contactPermissions = make(map[string]protocol.Permission)
	}
	p.contactPermissions[target] = perm
	p.publish()
	p.invalidate()
	p.callBotAction("set_permission", map[string]any{
		"target":     target,
		"permission": perm,
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			p.refreshBotState()
		}
	})
}

func (p *controller) teamHasModel(meta teamMeta) bool {
	if strings.TrimSpace(meta.Model) != "" {
		return true
	}
	var speaker protocol.RoleID
	if meta.Lead != nil {
		speaker = *meta.Lead
	} else if len(meta.Members) == 1 {
		speaker = meta.Members[0]
	}
	if speaker == (protocol.RoleID{}) {
		return false
	}
	if strings.TrimSpace(meta.MemberModels[speaker]) != "" {
		return true
	}
	if role, ok := p.roleDetails["role:"+speaker.String()]; ok && strings.TrimSpace(role.Model) != "" {
		return true
	}
	return false
}

func (p *controller) contactComposerNotice(c *ui.Context, ct ContactView) *viewapi.ComposerNotice {
	// Single Bots use the composer's model picker and empty-catalog setup.
	// Groups hide those controls and still need the roster editor.
	if ct.Kind == "bot" {
		return nil
	}
	ready, msgKey, actionKey, editorKind := p.contactReadiness(ct)
	if ready || msgKey == "" {
		return nil
	}
	notice := &viewapi.ComposerNotice{
		Text:    i18n.T(c, msgKey),
		Warning: true, ModelHint: actionKey == "bot_choose_model",
	}
	if p.services.OpenRosterEditor != nil && ct.ID != "" && actionKey != "" {
		notice.ActionLabel = i18n.T(c, actionKey)
		notice.OnAction = func() {
			p.services.OpenRosterEditor(ct.Node, editorKind, ct.ID)
		}
	}
	return notice
}

func (p *controller) contactReadiness(ct ContactView) (bool, string, string, string) {
	if ct.Kind == "bot" {
		meta, ok := p.roleDetails[ct.Key]
		if !ok {
			return true, "", "", ""
		}
		if strings.TrimSpace(meta.Model) == "" {
			return false, "bot_model_needed", "bot_choose_model", "bot"
		}
		return true, "", "", ""
	}
	meta, ok := p.teamDetails[ct.Key]
	if !ok {
		return true, "", "", ""
	}
	if ct.Key == bot.DefaultGroupContactKey {
		if len(meta.Members) == 0 {
			return false, "bot_group_members_needed", "bot_card_group_settings", "group"
		}
		return true, "", "", ""
	}
	if len(meta.Members) == 0 {
		return false, "bot_group_members_needed", "bot_card_group_settings", "group"
	}
	if len(meta.Members) > 1 && meta.Lead == nil {
		return false, "bot_group_lead_needed", "bot_group_choose_lead", "group"
	}
	if !p.teamHasModel(meta) {
		return false, "bot_group_model_needed", "bot_choose_model", "group"
	}
	return true, "", "", ""
}

func (p *controller) deskAssociation(ct ContactView) (*viewapi.ConversationAssociation, viewapi.ConversationDraft) {
	assoc := &viewapi.ConversationAssociation{Namespace: p.cfg.namespace}
	var draft viewapi.ConversationDraft
	if ct.Kind == "group" {
		if ct.ID == bot.DefaultGroupID {
			assoc.Kind = bot.SquadDeskAssociation
			assoc.ID = bot.DefaultGroupID
			assoc.RequestedDirectory = "team"
			draft.DefaultTeam = true
			draft.Association = assoc
			return assoc, draft
		}
		teamID, err := protocol.ParseTeamID(ct.ID)
		if err != nil {
			return nil, draft
		}
		assoc.Kind = bot.SquadDeskAssociation
		assoc.ID = teamID.String()
		assoc.RequestedDirectory = "team"
		draft.Team = teamID
		draft.Association = assoc
		return assoc, draft
	}
	roleID, err := protocol.ParseRoleID(ct.ID)
	if err != nil {
		return nil, draft
	}
	assoc.Kind = bot.BotDeskAssociation
	assoc.ID = roleID.String()
	assoc.RequestedDirectory = "role"
	draft.Role = roleID
	draft.Association = assoc
	return assoc, draft
}

func (p *controller) contactSpeaker(c *ui.Context, ct ContactView) viewapi.ConversationIdentity {
	if current, ok := p.contactByKey[ct.Key]; ok {
		ct = current
	}
	avatar := ContactView{Kind: ct.Kind, ID: ct.ID, Icon: ct.Icon, MemberAvatars: ct.MemberAvatars}
	var key string
	switch {
	case ct.Kind == "group" && len(ct.MemberAvatars) != 0:
		// SquadAvatarMoving displays the first three members.
		key = fmt.Sprintf("members:%q", ct.MemberAvatars[:min(3, len(ct.MemberAvatars))])
	case ct.Kind == "group":
		key = "team:" + ct.ID
	case ct.Icon == "":
		key = "default:" + ct.ID
	default:
		key = "icon:" + ct.Icon
	}
	return viewapi.ConversationIdentity{
		Name:      contactDisplayName(c, ct),
		AvatarKey: key,
		Avatar:    func(c *ui.Context, size float32) { renderContactAvatar(c, avatar, size, kit.BotMotionOf(c)) },
	}
}

func (p *controller) configureDeskHistory(spec *viewapi.ConversationSpec, contact string) {
	spec.Match = func(s viewapi.Session) bool {
		return !p.historyDesk(s) && p.deskRecipient(s) == contact
	}
	history := func(s viewapi.Session) bool {
		return p.historyDesk(s) && p.deskRecipient(s) == contact
	}
	if spec.Association.Kind == bot.BotDeskAssociation {
		spec.WritableHistory = history
	} else {
		spec.ReadOnlyHistory = history
	}
}

func (p *controller) mountConversation(ct ContactView) viewapi.Conversation {
	key := convKey{node: ct.Node, key: ct.Key}
	if mounted, ok := p.conversations[key]; ok {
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
	panelScope := "bot:" + ct.Node.String() + ":" + ct.Key
	spec := viewapi.ConversationSpec{
		ResourcePanelScope: func() string { return panelScope },
		Node:               ct.Node,
		Config:             func(c viewapi.SessionConfig) viewapi.SessionConfig { return c },
		Draft:              &draft,
		Association:        assoc,
		ProjectMentions:    p.cfg.projectMentions,

		WelcomeTargetID:      welcomeTargetID(ct),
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
			return p.contactOverview(c, current)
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
			return p.contactSpeaker(renderCtx, ct)
		},
		CanSend: func() bool {
			if p.closed || !p.connected() || p.selectedKey != ct.Key {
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

	mounted := p.mountDeskConversation(spec, ct.Key, false)
	if mounted.Render != nil && mounted.Close != nil {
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
		p.conversations[key] = mounted
	}
	return mounted
}

type permissionOption struct {
	value    protocol.Permission
	labelKey string
	descKey  string
	icon     *ui.SVG
	tint     [2]style.Color
	warning  bool
}

var permissionOptions = []permissionOption{
	{
		value:    protocol.PermissionAsk,
		labelKey: "composer_permission_ask",
		descKey:  "composer_permission_ask_description",
		icon:     icons.ShieldQuestion,
	},
	{
		value:    protocol.PermissionSmart,
		labelKey: "composer_permission_smart",
		descKey:  "composer_permission_smart_description",
		icon:     icons.ShieldCheck,
		tint:     theme.Tints[0],
	},
	{
		value:    protocol.PermissionFull,
		labelKey: "composer_permission_full",
		descKey:  "composer_permission_full_description",
		icon:     icons.ShieldAlert,
		tint:     theme.Tints[3],
		warning:  true,
	},
}

func (p *controller) renderPermissionPicker(c *ui.Context, ct ContactView) {
	type state struct {
		permission protocol.Permission
		connected  bool
	}
	ui.DynamicOn(func() state { p.observe(); return state{p.contactPermission(ct.Key), p.connected()} }, func(state) { p.permissionButton(c, ct) })
}
func (p *controller) permissionButton(c *ui.Context, ct ContactView) {
	current := p.contactPermission(ct.Key)
	active := permissionOptions[1]
	for _, opt := range permissionOptions {
		if opt.value == current {
			active = opt
			break
		}
	}
	label := i18n.T(c, active.labelKey)
	ink := func() style.Color {
		pal := theme.Of(c)
		if active.warning {
			return pal.Warning
		}
		return pal.Foreground
	}
	disabled := !p.connected()
	menuID := fmt.Sprintf("bot-permission-%p-%s-%s", p, ct.Node.String(), ct.Key)
	kit.MenuButton(c, menuID, func(b ui.Element) {
		if disabled {
			ui.Watch(func() bool { return kit.MenuOpen(c, menuID) }, func(open, _ bool) {
				if open {
					kit.OpenMenu(c, menuID, false)
				}
			})
		}
		kit.Tooltip(c, kit.MenuGhostLook(c, b.Disabled(disabled), menuID).
			Label(label).Style(style.Width(32), style.Height(32), style.Radius(16), style.TextColor(ink), style.Shrink(0)).
			Children(func() {
				ui.Icon(active.icon).Style(style.FontSize(16))
			}), label)
	}, func(menu *kit.Menu) {
		for _, opt := range permissionOptions {
			item := menu.Item(i18n.T(c, opt.labelKey)).
				Description(i18n.T(c, opt.descKey)).
				Icon(opt.icon).
				Tint(opt.tint).
				Checked(opt.value == current).
				Disabled(disabled)
			if opt.warning {
				item.Warning()
			}
			if item.Chosen() {
				p.setContactPermission(ct.Key, opt.value)
			}
		}
	}, kit.MenuOptions{At: style.AnchorTopStart, Self: style.AnchorBottomStart, CheckRight: true}).Key("bot-permission")
}
