package engine

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func fullConversationDiscussionPolicy() string {
	return strings.Join([]string{
		"Adopt the active participant identity from <turn-context> (Current discussion participant). When the user @mentions your own team or role, they are addressing you directly—reply in first person as that participant, never refer to yourself in the third person, never mistake your own @mention for a project name or external target, and do not prefix your reply with your own name or brackets (the UI displays your speaker badge automatically).",
		"You operate as the brain and coordinator of this conversation with two clear layers:",
		"(1) Your own non-project work (research, multi-source web search, browser tasks, host diagnostics/commands, complex HTML plans/reports/previews via write_brief, multi-step analysis): answer simple direct questions yourself; for substantive, multi-step, heavy-reading, or parallelizable work, proactively delegate execution to subagents with spawn_agent (and reuse idle children with guide_agent) so heavy work stays out of your main context, then review and synthesize a crisp summary for the user.",
		"(2) Project repository work (when the request targets a project repository via @project or a bound project to read/modify code, branches, or run project tests): always use the registered project task dispatch tools rather than editing project files directly with local subagents.",
		"When the target project is unclear for repository work, ask for a project mention; never ask a human user to type an internal project ID or UUID. Report only observed outcomes.",
	}, " ")
}

func discussionPolicy() string {
	return strings.Join([]string{
		"This is a discussion. Reply naturally in this conversation and use only the available discussion tools.",
		"Adopt the active participant identity from <turn-context> (Current discussion participant). When the user @mentions your own team or role, they are addressing you directly—reply in first person as that participant, never refer to yourself in the third person, never mistake your own @mention for a project name or external target, and do not prefix your reply with your own name or brackets (the UI displays your speaker badge automatically).",
		"Answer questions, brainstorm, draft content, review pasted material, and consult your loaded private skills directly here whenever no repository files or host commands are needed. Whenever a request requires reading or modifying a project repository, running commands, or verifying code changes, use the project task tools to dispatch the work to the target project instead of claiming to run commands here.",
		"Use the registered tools for actions the user requested. A status question calls for a read. When the project is unclear, ask for a project mention; never ask a human user to type an internal project ID or UUID. Report only observed outcomes.",
	}, " ")
}

func (r *Runtime) discussionIdentity(x *execution) string {
	base := r.discussionIdentityBase(x)
	if base == "" || !isMultiSpeakerDiscussion(x.inv) {
		return base
	}
	role := activeBotRole(x)
	if role == nil {
		return base
	}
	extra := appendRolePolicyBlock(role.Instructions, x.botSkillCatalog)
	if extra == "" {
		return base
	}
	return base + "\n\nRole instructions\n" + extra
}

func (r *Runtime) discussionIdentityBase(x *execution) string {
	inv := x.inv
	if !store.DiscussionOnly(inv.Session) {
		return ""
	}
	group := inv.Session.Association.IsGroupChat()
	speaker := capturedReplySpeaker(inv)

	var lines []string
	lines = append(lines, "Current discussion participant")
	if group {
		lines = append(lines, "Conversation: group chat with multiple participants.")
		if role := inv.GroupChatReplyRole(); role != nil {
			lines = append(lines, fmt.Sprintf("You are replying in this turn as role %q (key: %s).", role.Name, role.Key))
			if desc := strings.TrimSpace(role.Description); desc != "" {
				lines = append(lines, "Role description: "+desc)
			}
			lines = append(lines, fmt.Sprintf("The user's @mention of %q in this message addresses YOU directly. Reply in first person as %q, and do not prefix your reply with your name.", role.Name, role.Name))
			return strings.Join(lines, "\n")
		}
		if inv.Turn.Roles.Team != nil && speaker != "" {
			lines = append(lines, fmt.Sprintf("You are replying in this turn as team %q.", speaker))
			if roster := formatDiscussionTeamMembers(inv.Turn.Roles.Profiles); roster != "" {
				lines = append(lines, "Team members: "+roster)
			}
			lines = append(lines, fmt.Sprintf("The user's @mention of %q in this message addresses YOU directly. Reply in first person as %q, and do not prefix your reply with your name.", speaker, speaker))
			return strings.Join(lines, "\n")
		}
		lines = append(lines, "You are replying in this turn as the default assistant.")
		lines = append(lines, "A team or role @mentioned in the message text is an executor for you to assign work to; it does not reply here. Answer the user yourself and hand the work over only through your available tools.")
		lines = append(lines, "Do not prefix your reply with your name.")
		return strings.Join(lines, "\n")
	}

	if inv.Session.Association.IsDirectoryDiscussion() && inv.Turn.Roles.Team != nil {
		if inv.Turn.Roles.SelectedRole != (protocol.RoleID{}) {
			name, desc, instructions, leadID := r.readDiscussionTeamDetails(x.ctx, inv.Turn.Roles.Team.ID)
			if name == "" {
				name = inv.Turn.Roles.Team.ID.String()
			}
			if inv.Turn.Roles.GroupReplyTo != nil {
				lines = append(lines, "Addressed members: "+strings.Join(addressedGroupMemberNames(inv), ", "))
				lines = append(lines, "Each addressed member has a separate reply to this same user message. Give your own contribution once, using the preceding replies as context.")
			}
			if inv.Turn.Roles.SelectedRole == leadID {
				lines = append(lines, fmt.Sprintf("Conversation: group chat %q.", name))
				lines = append(lines, fmt.Sprintf("You are replying in this turn as %q, the coordinator of group chat %q.", speaker, name))
				if desc != "" {
					lines = append(lines, "Group description: "+desc)
				}
				if instructions != "" {
					lines = append(lines, "Group instructions: "+instructions)
				}
				if roster := formatDiscussionTeamMembers(inv.Turn.Roles.Profiles); roster != "" {
					lines = append(lines, "Group members: "+roster)
				}
				if inv.Turn.Roles.GroupReplyTo == nil {
					if mentioned := addressedGroupMemberNames(inv); len(mentioned) >= 2 {
						lines = append(lines, "Owner explicitly requested multiple members: "+strings.Join(mentioned, ", "))
						lines = append(lines, "Interpret the owner's intent as group coordinator: for repository work, parallel reviews, or competing proposals, batch-dispatch separate project tasks to each requested member with a shared batch_id so they run in parallel and you synthesize one unified report once all finish; for serial implement-then-review requests, dispatch with reviewer_role; for pure lightweight chat needing no repo access, use request_member_opinions or answer directly.")
					}
				}
				lines = append(lines, "As coordinator, identify the user's goal, answer directly when you can, hand off or assign project work to suitable group members when needed, coordinate dependencies and collect results, and do not paraphrase or repeat a member's own delivery.")
				lines = append(lines, "Do not prefix your reply with your name.")
				return strings.Join(lines, "\n")
			}
			if role := inv.GroupChatReplyRole(); role != nil {
				lines = append(lines, fmt.Sprintf("Conversation: group chat %q.", name))
				lines = append(lines, fmt.Sprintf("You are replying in this turn as %q (key: %s), a member of group chat %q.", role.Name, role.Key, name))
				if roleDesc := strings.TrimSpace(role.Description); roleDesc != "" {
					lines = append(lines, "Role description: "+roleDesc)
				}
				lines = append(lines, fmt.Sprintf("The user's @mention of %q in this message addresses YOU directly. Reply in first person as %q, and do not prefix your reply with your name.", role.Name, role.Name))
				return strings.Join(lines, "\n")
			}
		}
		lines = append(lines, fmt.Sprintf("You speak for squad %q in its own conversation with the owner, as the squad itself rather than any one member.", speaker))
		if roster := formatDiscussionTeamMembers(inv.Turn.Roles.Profiles); roster != "" {
			lines = append(lines, "Squad members: "+roster)
		}
		return strings.Join(lines, "\n")
	}

	projectLead := inv.Session.Association != nil && inv.Session.Association.Kind == protocol.ProjectLeadAssociationKind
	chatLabel := "direct Bot chat"
	if projectLead {
		chatLabel = "project lead discussion"
	}

	if role := inv.GroupChatReplyRole(); role != nil && store.IsTeamBotDiscussion(inv.Session) {
		teamName := ""
		if inv.Turn.Roles.Team != nil && r.db != nil {
			teamName, _ = r.readDiscussionTeamSummary(x.ctx, inv.Turn.Roles.Team.ID)
		}
		if teamName != "" {
			lines = append(lines, fmt.Sprintf("Conversation: %s with team %q.", chatLabel, teamName))
			lines = append(lines, fmt.Sprintf("You are replying in this turn as role %q (key: %s), a member of team %q.", role.Name, role.Key, teamName))
		} else {
			lines = append(lines, fmt.Sprintf("You are replying in this turn as role %q (key: %s).", role.Name, role.Key))
		}
		if desc := strings.TrimSpace(role.Description); desc != "" {
			lines = append(lines, "Role description: "+desc)
		}
		lines = append(lines, fmt.Sprintf("The user's @mention of %q in this message addresses YOU directly. Reply in first person as %q, and do not prefix your reply with your name.", role.Name, role.Name))
		return strings.Join(lines, "\n")
	}

	if role, ok := inv.DiscussionRole(); ok && role != nil {
		lines = append(lines, fmt.Sprintf("Conversation: %s with role %q (key: %s).", chatLabel, role.Name, role.Key))
		if desc := strings.TrimSpace(role.Description); desc != "" {
			lines = append(lines, "Role description: "+desc)
		}
		lines = append(lines, fmt.Sprintf("Reply in first person as %q, and do not prefix your reply with your name.", role.Name))
		return strings.Join(lines, "\n")
	}
	if inv.Turn.Roles.Team != nil {
		name := speaker
		var desc string
		if name == "" && r.db != nil {
			teamName, teamDesc := r.readDiscussionTeamSummary(x.ctx, inv.Turn.Roles.Team.ID)
			name, desc = teamName, teamDesc
		}
		if name != "" {
			lines = append(lines, fmt.Sprintf("Conversation: %s with team %q.", chatLabel, name))
		} else {
			lines = append(lines, fmt.Sprintf("Conversation: %s with the selected team.", chatLabel))
		}
		if desc != "" {
			lines = append(lines, "Team description: "+desc)
		}
		if roster := formatDiscussionTeamMembers(inv.Turn.Roles.Profiles); roster != "" {
			lines = append(lines, "Team members: "+roster)
		}
		if name != "" {
			lines = append(lines, fmt.Sprintf("Reply in first person as %q, and do not prefix your reply with your name.", name))
		}
		return strings.Join(lines, "\n")
	}
	if projectLead {
		lines = append(lines, "Conversation: project lead discussion.")
		lines = append(lines, "You are the project lead.")
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "Conversation: direct chat with the default assistant.")
	return strings.Join(lines, "\n")
}

func (r *Runtime) readDiscussionTeamSummary(ctx context.Context, id protocol.TeamID) (string, string) {
	name, desc, _, _ := r.readDiscussionTeamDetails(ctx, id)
	return name, desc
}

func (r *Runtime) readDiscussionTeamDetails(ctx context.Context, id protocol.TeamID) (string, string, string, protocol.RoleID) {
	var name, desc, instructions string
	var lead protocol.RoleID
	if r.db == nil {
		return name, desc, instructions, lead
	}
	_ = r.db.Read(ctx, func(db *sql.Conn) error {
		team, err := store.ReadTeam(ctx, db, id)
		if err != nil || team == nil {
			return err
		}
		name = strings.TrimSpace(team.Name)
		desc = strings.TrimSpace(team.Description)
		instructions = strings.TrimSpace(team.Instructions)
		if team.Lead != nil {
			lead = *team.Lead
		}
		return nil
	})
	return name, desc, instructions, lead
}

func addressedGroupMemberNames(inv *store.AgentInvocation) []string {
	var names []string
	seen := map[protocol.RoleID]bool{}
	for _, ref := range inv.Message.References {
		if ref.Target.Kind != "agent" {
			continue
		}
		var roleRef protocol.RoleReference
		switch v := ref.Target.Data.(type) {
		case protocol.RoleReference:
			roleRef = v
		case *protocol.RoleReference:
			if v != nil {
				roleRef = *v
			}
		default:
			continue
		}
		if seen[roleRef.ID] {
			continue
		}
		for _, member := range inv.Turn.Roles.Profiles {
			if member.ID == roleRef.ID {
				seen[roleRef.ID] = true
				names = append(names, member.Name)
				break
			}
		}
	}
	return names
}

func formatDiscussionTeamMembers(profiles []protocol.RoleProfile) string {
	if len(profiles) == 0 {
		return ""
	}
	parts := make([]string, 0, len(profiles))
	for _, role := range profiles {
		entry := role.Name
		if role.Key != "" {
			entry += " (" + role.Key + ")"
		}
		if desc := strings.TrimSpace(role.Description); desc != "" {
			entry += ": " + desc
		}
		parts = append(parts, entry)
	}
	return strings.Join(parts, "; ")
}

// groupChatSpeakerLabels identifies the text blocks that need attribution when
// the model reads the transcript. The history itself keeps the original reply.
func groupChatSpeakerLabels(inv *store.AgentInvocation, records []canonical.Record) map[string]model.SpeakerLabel {
	isDirectoryGroup := inv.Session.Association.IsDirectoryDiscussion() && inv.Session.Association.Directory == store.DirectoryTeam
	if (!inv.Session.Association.IsGroupChat() && !store.IsTeamBotDiscussion(inv.Session) && !isDirectoryGroup) || len(records) == 0 {
		return nil
	}
	hasNamedSpeaker := false
	for _, record := range records {
		if msg := record.Message(); msg != nil && msg.Role == canonical.Assistant &&
			record.Metadata.Presentation != nil && strings.TrimSpace(record.Metadata.Presentation.Speaker) != "" {
			hasNamedSpeaker = true
			break
		}
	}
	if !hasNamedSpeaker {
		return nil
	}
	labels := make(map[string]model.SpeakerLabel)
	for _, record := range records {
		msg := record.Message()
		if msg == nil || msg.Role != canonical.Assistant {
			continue
		}
		speaker := "Default assistant"
		if record.Metadata.Presentation != nil {
			if named := strings.TrimSpace(record.Metadata.Presentation.Speaker); named != "" {
				speaker = named
			}
		}
		textIdx := slices.IndexFunc(msg.Content, func(b canonical.Block) bool {
			if b.Kind != "text" {
				return false
			}
			tc, ok := b.Data.(*canonical.TextContent)
			return ok && tc != nil && strings.TrimSpace(tc.Text) != ""
		})
		if textIdx < 0 {
			continue
		}
		labels[record.ID] = model.SpeakerLabel{Block: msg.Content[textIdx].Index, Name: speaker}
	}
	return labels
}

const speakerTagPrefix = canonical.SpeakerTagPrefix

// speakerPrefixFilter strips a leading "[Speaker: ...]" prefix from streamed
// text deltas on the first assistant text block with zero latency for normal
// text that does not start with '['.
type speakerPrefixFilter struct {
	active       bool
	done         bool
	afterBracket bool
	buf          strings.Builder
}

func newSpeakerPrefixFilter(speaker string) *speakerPrefixFilter {
	return &speakerPrefixFilter{active: speaker != ""}
}

func (f *speakerPrefixFilter) push(delta string) string {
	if !f.active || f.done || delta == "" {
		return delta
	}
	f.buf.WriteString(delta)
	s := f.buf.String()
	if !f.afterBracket {
		trimmed := strings.TrimLeft(s, " \t\r\n")
		lead := len(s) - len(trimmed)
		if trimmed == "" {
			if lead <= 16 {
				return ""
			}
			f.done = true
			f.buf.Reset()
			return s
		}
		if len(trimmed) < len(speakerTagPrefix) {
			if strings.HasPrefix(speakerTagPrefix, trimmed) {
				return ""
			}
			f.done = true
			f.buf.Reset()
			return s
		}
		if !strings.HasPrefix(trimmed, speakerTagPrefix) {
			f.done = true
			f.buf.Reset()
			return s
		}
		closeIdx := strings.IndexByte(trimmed[len(speakerTagPrefix):], ']')
		if closeIdx < 0 {
			if strings.ContainsAny(trimmed[len(speakerTagPrefix):], "\r\n") || len(trimmed) > len(speakerTagPrefix)+120 {
				f.done = true
				f.buf.Reset()
				return s
			}
			return ""
		}
		if closeIdx == 0 || closeIdx > 120 || strings.ContainsAny(trimmed[len(speakerTagPrefix):len(speakerTagPrefix)+closeIdx], "\r\n") {
			f.done = true
			f.buf.Reset()
			return s
		}
		f.afterBracket = true
		rest := trimmed[len(speakerTagPrefix)+closeIdx+1:]
		f.buf.Reset()
		f.buf.WriteString(rest)
		s = rest
	}
	rest := strings.TrimLeft(s, " \t")
	if rest == "" {
		f.buf.Reset()
		return ""
	}
	if strings.HasPrefix(rest, "\r\n") {
		f.done = true
		f.buf.Reset()
		return rest[2:]
	}
	if rest == "\r" {
		f.buf.Reset()
		f.buf.WriteString("\r")
		return ""
	}
	if strings.HasPrefix(rest, "\n") {
		f.done = true
		f.buf.Reset()
		return rest[1:]
	}
	f.done = true
	f.buf.Reset()
	return rest
}

func (f *speakerPrefixFilter) flush() string {
	if !f.active || f.done {
		return ""
	}
	f.done = true
	s := f.buf.String()
	f.buf.Reset()
	if f.afterBracket {
		return strings.TrimLeft(s, " \t\r\n")
	}
	return s
}
