package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	loadBotSkillTool         = "load_bot_skill"
	readBotSkillResourceTool = "read_bot_skill_resource"
)

// Static schemas with NO dynamic enum keep Prompt Cache Breakpoint #1 (tools[])
// 100% byte-identical across speaker switches and skill edits.
const (
	loadBotSkillSchema         = `{"type":"object","additionalProperties":false,"required":["skill"],"properties":{"skill":{"type":"string","description":"The skill id listed in <bot-skills>."}}}`
	readBotSkillResourceSchema = `{"type":"object","additionalProperties":false,"required":["skill","path"],"properties":{"skill":{"type":"string","description":"The skill id listed in <bot-skills>."},"path":{"type":"string","description":"Normalized relative resource path listed by load_bot_skill."}}}`
)

func isBotSkillToolName(name string) bool {
	if !skillsEnabled {
		return false
	}
	return name == loadBotSkillTool || name == readBotSkillResourceTool
}

// isMultiSpeakerDiscussion reports whether a discussion session can switch
// speakers across turns. In those sessions, per-speaker role instructions and
// Bot-private skill catalogs belong in the turn-scoped discussion_identity part
// rather than system[] so Prompt Cache Breakpoint #2 stays invariant across
// speaker switches.
func isMultiSpeakerDiscussion(inv *store.AgentInvocation) bool {
	if inv == nil || !store.DiscussionOnly(inv.Session) {
		return false
	}
	if inv.Session.Association.IsGroupChat() {
		return true
	}
	if inv.Session.Association.IsDirectoryDiscussion() && inv.Turn.Roles.Team != nil {
		return true
	}
	return store.IsTeamBotDiscussion(inv.Session)
}

func activeBotRole(x *execution) *protocol.RoleProfile {
	if x == nil || x.inv == nil {
		return nil
	}
	if store.DiscussionOnly(x.inv.Session) {
		if role := x.inv.GroupChatReplyRole(); role != nil {
			return role
		}
		role, _ := x.inv.DiscussionRole()
		return role
	}
	if x.inv.ChildRole != nil {
		return x.inv.ChildRole
	}
	if role := x.inv.ProjectTaskRole(); role != nil {
		return role
	}
	if x.inv.Turn.Roles.Team == nil && x.inv.Turn.Roles.SelectedRole != (protocol.RoleID{}) {
		for i := range x.inv.Turn.Roles.Profiles {
			if x.inv.Turn.Roles.Profiles[i].ID == x.inv.Turn.Roles.SelectedRole {
				return &x.inv.Turn.Roles.Profiles[i]
			}
		}
	}
	return nil
}

func filterEnabledBotSkills(skills []protocol.RoleSkillSummary) []protocol.RoleSkillSummary {
	if len(skills) == 0 {
		return nil
	}
	out := make([]protocol.RoleSkillSummary, 0, len(skills))
	for _, sk := range skills {
		if sk.IsEnabled() {
			out = append(out, sk)
		}
	}
	return out
}

func (r *Runtime) resolveBotSkillSummaries(ctx context.Context, role *protocol.RoleProfile) []protocol.RoleSkillSummary {
	if !skillsEnabled {
		return nil
	}
	if role == nil {
		return nil
	}
	if len(role.BotSkills) > 0 {
		out := filterEnabledBotSkills(role.BotSkills)
		slices.SortFunc(out, func(a, b protocol.RoleSkillSummary) int { return strings.Compare(a.ID, b.ID) })
		return out
	}
	if r.db == nil || role.ID == (protocol.RoleID{}) {
		return nil
	}
	var loaded []protocol.RoleSkillSummary
	_ = r.db.Read(ctx, func(db *sql.Conn) error {
		summaries, err := store.ReadRoleSkillSummaries(ctx, db, []protocol.RoleID{role.ID})
		if err != nil {
			return err
		}
		loaded = filterEnabledBotSkills(summaries[role.ID])
		return nil
	})
	return loaded
}

// discussionHasBotSkills reports whether the active speaker or any member in
// the discussion roster has Bot-private skills. Keeping the fixed tool pair
// enabled whenever any roster member owns private skills preserves a stable
// tools[] surface across speaker switches in group chats.
func (r *Runtime) discussionHasBotSkills(x *execution) bool {
	if !skillsEnabled {
		return false
	}
	if len(x.botSkills) > 0 {
		return true
	}
	var ids []protocol.RoleID
	seen := map[protocol.RoleID]bool{}
	add := func(id protocol.RoleID) {
		if id != (protocol.RoleID{}) && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, profile := range x.inv.Turn.Roles.Profiles {
		if len(filterEnabledBotSkills(profile.BotSkills)) > 0 {
			return true
		}
		add(profile.ID)
	}
	if assoc := x.inv.Session.Association; assoc != nil && assoc.Members != nil {
		for _, id := range assoc.Members.Roles {
			add(id)
		}
	}
	if len(ids) == 0 || r.db == nil {
		return false
	}
	found := false
	_ = r.db.Read(x.ctx, func(db *sql.Conn) error {
		summaries, err := store.ReadRoleSkillSummaries(x.ctx, db, ids)
		if err != nil {
			return err
		}
		for _, list := range summaries {
			if len(filterEnabledBotSkills(list)) > 0 {
				found = true
				break
			}
		}
		return nil
	})
	return found
}

func formatBotSkillCatalog(skills []protocol.RoleSkillSummary) string {
	if !skillsEnabled {
		return ""
	}
	if len(skills) == 0 {
		return ""
	}
	sorted := slices.Clone(skills)
	slices.SortFunc(sorted, func(a, b protocol.RoleSkillSummary) int { return strings.Compare(a.ID, b.ID) })
	var b strings.Builder
	b.WriteString("<bot-skills>\n")
	b.WriteString("Private skills belonging exclusively to this Bot (isolated from global skills). Call load_bot_skill(skill) when a task matches a skill's methodology, and read_bot_skill_resource(skill, path) for any referenced document. Private skills are read-only guidance and grant no command or filesystem permission.\n")
	for _, s := range sorted {
		fmt.Fprintf(&b, "- %s (%s): %s\n", s.ID, s.Name, s.Description)
	}
	b.WriteString("</bot-skills>")
	return b.String()
}

func appendRolePolicyBlock(base, addition string) string {
	base = strings.TrimSpace(base)
	addition = strings.TrimSpace(addition)
	if base == "" {
		return addition
	}
	if addition == "" {
		return base
	}
	return base + "\n\n" + addition
}

func (r *Runtime) botSkillTools(x *execution) []Tool {
	if !skillsEnabled {
		return nil
	}
	loadTool := jsonTool(
		loadBotSkillTool,
		"Load the complete SKILL.md guidance for one of this Bot's own private skills listed in <bot-skills>. Isolated to the active Bot; returns skill content and available resource paths. Grants no command or filesystem permission.",
		loadBotSkillSchema,
		true,
		false,
		func(ctx context.Context, call canonical.ToolRequest) ToolResult {
			if ctx.Err() != nil || x.ctx.Err() != nil {
				return invalidTool("bot skill invocation is no longer active")
			}
			var args struct {
				Skill string `json:"skill"`
			}
			if json.Unmarshal(call.Arguments, &args) != nil || strings.TrimSpace(args.Skill) == "" {
				return invalidTool("invalid bot skill arguments")
			}
			role := activeBotRole(x)
			if role == nil || role.ID == (protocol.RoleID{}) {
				return invalidTool("no active bot role owns private skills")
			}
			if r.db == nil {
				return ToolResult{Failure: &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "bot skill store is unavailable"}}
			}
			var skill *protocol.RoleSkill
			err := r.db.Read(ctx, func(db *sql.Conn) error {
				var err error
				skill, err = store.ReadRoleSkill(ctx, db, role.ID, args.Skill)
				return err
			})
			if err != nil {
				return toolFault(err)
			}
			if skill == nil || !skill.IsEnabled() {
				return invalidTool("bot private skill not found for active bot: " + args.Skill)
			}
			resourcePaths := make([]string, 0, len(skill.Resources))
			for p := range skill.Resources {
				resourcePaths = append(resourcePaths, p)
			}
			slices.Sort(resourcePaths)
			return ToolResult{Value: map[string]any{
				"skill":       skill.ID,
				"name":        skill.Name,
				"description": skill.Description,
				"content":     skill.Content,
				"resources":   resourcePaths,
			}}
		},
	)
	readTool := jsonTool(
		readBotSkillResourceTool,
		"Read a UTF-8 text resource belonging to one of this Bot's own private skills. Use the skill id and a relative resource path returned by load_bot_skill.",
		readBotSkillResourceSchema,
		true,
		true,
		func(ctx context.Context, call canonical.ToolRequest) ToolResult {
			if ctx.Err() != nil || x.ctx.Err() != nil {
				return invalidTool("bot skill resource invocation is no longer active")
			}
			var args struct {
				Skill string `json:"skill"`
				Path  string `json:"path"`
			}
			if json.Unmarshal(call.Arguments, &args) != nil || strings.TrimSpace(args.Skill) == "" || strings.TrimSpace(args.Path) == "" {
				return invalidTool("invalid bot skill resource arguments")
			}
			role := activeBotRole(x)
			if role == nil || role.ID == (protocol.RoleID{}) {
				return invalidTool("no active bot role owns private skills")
			}
			if r.db == nil {
				return ToolResult{Failure: &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "bot skill store is unavailable"}}
			}
			var skill *protocol.RoleSkill
			err := r.db.Read(ctx, func(db *sql.Conn) error {
				var err error
				skill, err = store.ReadRoleSkill(ctx, db, role.ID, args.Skill)
				return err
			})
			if err != nil {
				return toolFault(err)
			}
			if skill == nil || !skill.IsEnabled() {
				return invalidTool("bot private skill not found for active bot: " + args.Skill)
			}
			content, ok := skill.Resources[args.Path]
			if !ok {
				return invalidTool("bot private skill resource not found: " + args.Path)
			}
			return ToolResult{Value: map[string]any{
				"skill":   skill.ID,
				"path":    args.Path,
				"content": content,
			}}
		},
	)
	readTool.StreamRead = true
	return []Tool{loadTool, readTool}
}
