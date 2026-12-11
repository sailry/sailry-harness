package live

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pluginNativeConversation struct {
	request         string
	session         protocol.SessionID
	draft           *protocol.Session
	draftID         string
	view            *viewmodel.Conversation
	composer        *composer.State
	context         *composer.Context
	actions         shell.ConversationActions
	history         dockedSessionHistory
	historyPreviews *dockedHistoryPreviewCache
}

type pluginNativeConversationRequest struct {
	Assistant *string                      `json:"assistant"`
	Resource  *protocol.ConnectionResource `json:"resource"`
	Session   *protocol.SessionID          `json:"session"`
}

func (state *pluginNativeState) renderConversation(view *ui.Context, element plugins.NativeElement, _ func(), _ func(plugins.CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := pluginNativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	if active := props["active"]; string(active) == "false" {
		state.releaseConversation(state.conversations[identity])
		delete(state.conversations, identity)
		return ui.Box(view).Size(0, 0), nil
	}
	body, err := json.Marshal(props)
	if err != nil {
		return ui.Element{}, err
	}
	var request pluginNativeConversationRequest
	if err := json.Unmarshal(body, &request); err != nil || request.Resource != nil && request.Assistant == nil ||
		request.Session != nil && (request.Assistant != nil || request.Resource != nil) {
		return ui.Element{}, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "invalid conversation resource")
	}
	key, _ := json.Marshal(request)
	mounted := state.conversations[identity]
	if mounted != nil && mounted.request != string(key) {
		return ui.Element{}, pluginNativeFault(protocol.ErrorCodeUnavailable, "conversation mount source changed")
	}
	suspended := state.native.Suspended()
	var target *viewmodel.Conversation
	if suspended {
		if mounted == nil || mounted.view == nil || mounted.context == nil {
			return ui.Box(view).Size(0, 0), nil
		}
		target = mounted.view
	} else {
		if err := state.workspaceComponent(protocol.PluginActionReadConversation, protocol.PluginActionControlConversation); err != nil {
			return ui.Element{}, err
		}
		if mounted == nil {
			session, err := state.conversationSession(request)
			if err != nil {
				return ui.Element{}, err
			}
			mounted = &pluginNativeConversation{request: string(key), session: session.ID}
			if session.ID == (protocol.SessionID{}) {
				mounted.draft = &session
				mounted.view, mounted.composer = state.newAssistantDraft(identity, session)
				mounted.draftID = mounted.view.ID
			}
			state.conversations[identity] = mounted
		}
		target = mounted.view
		if mounted.session != (protocol.SessionID{}) {
			session, available := state.runtime.session(mounted.session.String())
			if !available || session.Archived {
				return ui.Element{}, pluginNativeFault(protocol.ErrorCodeUnavailable, "captured conversation is unavailable")
			}
			target = state.runtime.App.Data.Find(session.ID.String())
			if target == nil {
				state.runtime.project()
				target = state.runtime.App.Data.Find(session.ID.String())
			}
			if target == nil || target.Node != state.runtime.controller.Target().String() {
				return ui.Element{}, pluginNativeFault(protocol.ErrorCodeUnavailable, "captured conversation is unavailable")
			}
			if mounted.composer == nil {
				mounted.composer = state.runtime.App.Composer(target.ID)
				state.runtime.read(target, true)
			}
		}
		mounted.view = target
	}
	comp := mounted.composer
	var heading string
	if raw := props["heading"]; len(raw) > 0 && json.Unmarshal(raw, &heading) != nil {
		return ui.Element{}, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "invalid conversation heading")
	}
	region := ui.Column(view.Key(fmt.Sprintf("plugin-conversation-%s", identity))).Fill().MinWidth(0).MinHeight(0).Disabled(suspended)
	region.Children(func() {
		if request.Assistant != nil && heading != "" && state.native.DrawingDetails() {
			// In the Shell's right sidebar the heading and the session
			// controls are the sidebar header's.
			state.native.SetDetailsHeading(func(header *ui.Context) error {
				ui.Text(header, heading).FontSize(kit.RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				state.sessionControls(header, identity, mounted, target, suspended)
				return nil
			})
		} else if request.Assistant != nil {
			// An assistant's panel moves between its own sessions: the
			// heading, then New and the session history.
			ui.Row(view.Key("session-controls")).FillWidth().MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(view, heading).FontSize(kit.RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				state.sessionControls(view, identity, mounted, target, suspended)
			})
		} else if heading != "" {
			ui.Text(view, heading).FontSize(kit.RowFont).SingleLine()
		}
		if !suspended {
			if mounted.draft != nil && mounted.session == (protocol.SessionID{}) {
				state.initializeAssistantComposer(comp, *mounted.draft)
			}
			mounted.context, mounted.actions = state.runtime.conversation(view, target, comp)
			if request.Assistant != nil {
				mounted.context.LocationLocked, mounted.context.Docked, mounted.context.HideExecutionLocation = true, true, true
				if actions, valid := mounted.actions.(*conversationActions); valid {
					actions.created = func(session protocol.Session) {
						state.releaseConversation(mounted)
						mounted.session = session.ID
						mounted.draft = nil
						if current := state.runtime.App.Data.Find(session.ID.String()); current != nil {
							mounted.view = current
						}
					}
				}
				if mounted.session != (protocol.SessionID{}) && !target.Running() {
					if like, ok := state.runtime.session(mounted.session.String()); ok && like.Config.Assistant != nil {
						mounted.context.NewSession = func() {
							if suspended || !state.runtime.controller.Connected() || target.Running() {
								return
							}
							state.startNewAssistantSession(identity, mounted, like)
						}
					}
				} else {
					mounted.context.NewSession = nil
					mounted.context.Commands = slices.DeleteFunc(slices.Clone(mounted.context.Commands), func(ref composer.Reference) bool {
						return ref.Kind == composer.NewSession
					})
				}
			} else {
				mounted.context.NewSession = nil
				mounted.context.Commands = slices.DeleteFunc(slices.Clone(mounted.context.Commands), func(ref composer.Reference) bool {
					return ref.Kind == composer.NewSession
				})
			}
		}
		context := *mounted.context
		context.Readonly = context.Readonly || suspended
		slot := fmt.Sprintf("plugin-docked/%p/%s", state, target.ID)
		state.runtime.drawDockedConversation(view, slot, target, comp, &context, mounted.actions, request.Assistant != nil, nil)
	})
	return region, nil
}

// assistantSessions are the sessions of the assistant and resource session
// belongs to, in its project and worktree, newest first: what the panel's
// history lists.
func (state *pluginNativeState) assistantSessions(like protocol.Session) []protocol.Session {
	var sessions []protocol.Session
	all := state.runtime.visibleSessions()
	for index := len(all) - 1; index >= 0; index-- {
		session := all[index]
		assistant := session.Config.Assistant
		if session.Archived || session.Delegation != nil || assistant == nil || !pluginNativeAssistantEqual(assistant, like.Config.Assistant) ||
			!pluginNativeResourceEqual(session.Config.Resource, like.Config.Resource) || !pluginNativeProjectEqual(session.Project, like.Project) ||
			like.Project != nil && session.Worktree != like.Worktree {
			continue
		}
		sessions = append(sessions, session)
	}
	return sessions
}

// sessionControls are New and the session history of an assistant's panel.
// They act while the Host is connected and no turn runs.
func (state *pluginNativeState) sessionControls(view *ui.Context, identity string, mounted *pluginNativeConversation, target *viewmodel.Conversation, suspended bool) {
	var like protocol.Session
	if mounted.draft != nil {
		like = *mounted.draft
	} else {
		like, _ = state.runtime.session(mounted.session.String())
	}
	blocked := suspended || like.Config.Assistant == nil || !state.runtime.controller.Connected() || target.Running()
	// The mount moves to another session of the assistant, or to a draft
	// that keeps the composer's choices and asks before acting.
	move := func(to *protocol.Session) {
		if to == nil {
			state.startNewAssistantSession(identity, mounted, like)
			return
		}
		next := &pluginNativeConversation{request: mounted.request, session: to.ID}
		state.releaseConversation(mounted)
		state.conversations[identity] = next
	}
	if mounted.historyPreviews == nil {
		mounted.historyPreviews = &dockedHistoryPreviewCache{}
	}
	dockedSessionControls(view, &mounted.history, blocked, mounted.draft != nil, false, false, like.ID, func() []protocol.Session {
		return state.assistantSessions(like)
	}, move, dockedHistoryOptions{runtime: state.runtime, previews: mounted.historyPreviews})
}

func (state *pluginNativeState) startNewAssistantSession(identity string, mounted *pluginNativeConversation, like protocol.Session) {
	info, available := state.packageInfo()
	if !available || !slices.ContainsFunc(state.runtime.snapshot().Plugins, func(current protocol.PluginSummary) bool {
		return current.Enabled && current.Compatibility.Kind == "compatible" && packageReference(current) == packageReference(info.Summary)
	}) {
		state.runtime.Report(pluginNativeFault(protocol.ErrorCodeUnavailable, "assistant package changed; reopen its view"))
		return
	}
	draft := protocol.Session{Project: like.Project, Config: protocol.DefaultSessionConfig()}
	draft.Config.Assistant = &protocol.PluginConversationBinding{Package: packageReference(info.Summary), ID: like.Config.Assistant.ID}
	draft.Config.Resource = like.Config.Resource
	if like.Project != nil {
		draft.Worktree = like.Worktree
	}
	previous := mounted.composer
	next := &pluginNativeConversation{request: mounted.request, draft: &draft}
	next.view, next.composer = state.newAssistantDraft(identity, draft)
	next.draftID = next.view.ID
	if previous != nil && previous != next.composer {
		next.composer.Model, next.composer.Effort, next.composer.Mode = previous.Model, previous.Effort, previous.Mode
		next.composer.Features = maps.Clone(previous.Features)
	}
	next.composer.Focus()
	state.releaseConversation(mounted)
	state.conversations[identity] = next
}

type dockedSessionHistory struct {
	open  bool
	query string
	row   int
}

type dockedHistoryPreviewEntry struct {
	fp       string
	text     string
	inflight bool
	failed   bool
}

type dockedHistoryPreviewCache struct {
	mu      sync.Mutex
	entries map[protocol.SessionID]dockedHistoryPreviewEntry
}

type dockedHistoryOptions struct {
	runtime      *Runtime
	identityName string
	previews     *dockedHistoryPreviewCache
}

func (c *dockedHistoryPreviewCache) clearFailed() {
	if c == nil {
		return
	}
	c.mu.Lock()
	for id, entry := range c.entries {
		if entry.failed && !entry.inflight {
			delete(c.entries, id)
		}
	}
	c.mu.Unlock()
}

func (c *dockedHistoryPreviewCache) get(id protocol.SessionID, fp string) string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	entry, ok := c.entries[id]
	c.mu.Unlock()
	if !ok || entry.fp != fp {
		return ""
	}
	return entry.text
}

func (c *dockedHistoryPreviewCache) ensure(r *Runtime, sessions []protocol.Session, identityName string) {
	if c == nil || r == nil || r.controller == nil || !r.controller.Connected() {
		return
	}
	type pendingItem struct {
		id protocol.SessionID
		fp string
	}
	var toFetch []pendingItem
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[protocol.SessionID]dockedHistoryPreviewEntry)
	}
	for _, s := range sessions {
		if s.Activity.Run == nil {
			continue
		}
		if !historyTitleIsGeneric(normalizeHistoryPreview(s.Activity.Title), identityName) {
			continue
		}
		fp := historySessionFingerprint(s)
		if cur, ok := c.entries[s.ID]; ok && cur.fp == fp {
			continue
		}
		c.entries[s.ID] = dockedHistoryPreviewEntry{fp: fp, inflight: true}
		toFetch = append(toFetch, pendingItem{id: s.ID, fp: fp})
	}
	c.mu.Unlock()
	if len(toFetch) == 0 {
		return
	}
	started := r.async(func() {
		changed := false
		for start := 0; start < len(toFetch); start += 8 {
			end := min(start+8, len(toFetch))
			chunk := toFetch[start:end]
			if r.ctx.Err() != nil {
				c.mu.Lock()
				for _, item := range toFetch[start:] {
					if cur, ok := c.entries[item.id]; ok && cur.fp == item.fp && cur.inflight {
						delete(c.entries, item.id)
					}
				}
				c.mu.Unlock()
				return
			}
			ids := make([]protocol.SessionID, len(chunk))
			for i, item := range chunk {
				ids[i] = item.id
			}
			req := r.controller.Prepare(protocol.Command{
				Kind: "read_activity",
				Data: &protocol.CommandReadActivityPayload{Sessions: ids},
			})
			out, err := r.controller.Execute(r.ctx, req)
			if err != nil || out.Kind != "activity" {
				c.mu.Lock()
				for _, item := range chunk {
					if cur, ok := c.entries[item.id]; ok && cur.fp == item.fp {
						cur.inflight = false
						cur.failed = true
						c.entries[item.id] = cur
					}
				}
				c.mu.Unlock()
				continue
			}
			var previews []protocol.ActivityPreview
			switch v := out.Data.(type) {
			case []protocol.ActivityPreview:
				previews = v
			default:
				if raw, merr := json.Marshal(out.Data); merr == nil {
					_ = json.Unmarshal(raw, &previews)
				}
			}
			byID := make(map[protocol.SessionID]string, len(previews))
			for _, p := range previews {
				if p.Text != nil {
					if txt := normalizeHistoryPreview(*p.Text); txt != "" {
						byID[p.Session] = txt
					}
				}
			}
			c.mu.Lock()
			for _, item := range chunk {
				if cur, ok := c.entries[item.id]; ok && cur.fp == item.fp {
					txt := byID[item.id]
					if txt != cur.text {
						changed = true
					}
					c.entries[item.id] = dockedHistoryPreviewEntry{fp: item.fp, text: txt}
				}
			}
			c.mu.Unlock()
		}
		if changed {
			r.wake()
		}
	})
	if !started {
		c.mu.Lock()
		for _, item := range toFetch {
			if cur, ok := c.entries[item.id]; ok && cur.fp == item.fp && cur.inflight {
				delete(c.entries, item.id)
			}
		}
		c.mu.Unlock()
	}
}

func historySessionFingerprint(s protocol.Session) string {
	if s.Activity.Run == nil {
		return fmt.Sprintf("r:%d", s.Revision)
	}
	run := s.Activity.Run
	return fmt.Sprintf("r:%d:%s:%d:%d:%s", s.Revision, run.Turn, run.Revision, run.Sequence, run.Status)
}

func historyTitleIsGeneric(title, identityName string) bool {
	if title == "" {
		return true
	}
	name := strings.TrimSpace(identityName)
	return name != "" && strings.EqualFold(title, name)
}

func extractHistoryAskPreview(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var out []string
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "```") {
			lang := strings.ToLower(strings.TrimSpace(strings.TrimLeft(trimmed, "`")))
			if lang == "sailry-ask" || lang == "sailry-task-ask" {
				end := -1
				for j := i + 1; j < len(lines); j++ {
					if strings.HasPrefix(strings.TrimSpace(lines[j]), "```") {
						end = j
						break
					}
				}
				if end > i {
					var ask struct {
						Question string `json:"question"`
					}
					body := strings.TrimSpace(strings.Join(lines[i+1:end], "\n"))
					if json.Unmarshal([]byte(body), &ask) == nil && strings.TrimSpace(ask.Question) != "" {
						out = append(out, strings.TrimSpace(ask.Question))
					}
					i = end
					continue
				}
			}
		}
		out = append(out, lines[i])
	}
	return strings.Join(out, "\n")
}

func stripHistoryInlineMarkdown(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	atLineStart := true
	for i := 0; i < len(s); {
		if atLineStart {
			j := i
			for j < len(s) && s[j] == '#' {
				j++
			}
			if j > i && j < len(s) && s[j] == ' ' {
				i = j + 1
				atLineStart = false
				continue
			}
			atLineStart = false
		}
		if s[i] == '\n' {
			b.WriteByte(' ')
			i++
			atLineStart = true
			continue
		}
		if s[i] == '`' {
			if end := strings.IndexByte(s[i+1:], '`'); end >= 0 {
				b.WriteString(s[i+1 : i+1+end])
				i = i + 1 + end + 1
				continue
			}
			i++
			continue
		}
		linkStart := i
		if s[i] == '!' && i+1 < len(s) && s[i+1] == '[' {
			linkStart = i + 1
		}
		if s[linkStart] == '[' {
			depth := 0
			closeBracket := -1
			for k := linkStart; k < len(s) && s[k] != '\n'; k++ {
				if s[k] == '[' {
					depth++
				} else if s[k] == ']' {
					depth--
					if depth == 0 {
						closeBracket = k
						break
					}
				}
			}
			if closeBracket > linkStart && closeBracket+1 < len(s) && s[closeBracket+1] == '(' {
				pDepth := 0
				closeParen := -1
				for k := closeBracket + 1; k < len(s) && s[k] != '\n'; k++ {
					if s[k] == '(' {
						pDepth++
					} else if s[k] == ')' {
						pDepth--
						if pDepth == 0 {
							closeParen = k
							break
						}
					}
				}
				if closeParen > closeBracket+1 {
					b.WriteString(stripHistoryInlineMarkdown(s[linkStart+1 : closeBracket]))
					i = closeParen + 1
					continue
				}
			}
		}
		if (s[i] == '*' || s[i] == '~') && i+1 < len(s) && s[i+1] == s[i] {
			i += 2
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func normalizeHistoryPreview(raw string) string {
	s := strings.TrimSpace(stripHistoryInlineMarkdown(extractHistoryAskPreview(raw)))
	if s == "" {
		return ""
	}
	return strings.Join(strings.Fields(s), " ")
}

func cachedSessionPreview(r *Runtime, id protocol.SessionID) string {
	if r == nil {
		return ""
	}
	entry, ok := r.conversationCache[id]
	if !ok {
		return ""
	}
	entries := entry.state.Snapshot.Page.Entries
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Author != "assistant" {
			continue
		}
		for _, part := range entries[i].Parts {
			if part.Kind != "text" {
				continue
			}
			if value, ok := detail[string](part.Data); ok {
				if text := normalizeHistoryPreview(value); text != "" {
					return text
				}
			}
		}
	}
	for i := range entries {
		if entries[i].Author != "user" {
			continue
		}
		for _, part := range entries[i].Parts {
			if part.Kind != "text" {
				continue
			}
			if value, ok := detail[string](part.Data); ok {
				if text := normalizeHistoryPreview(value); text != "" {
					return text
				}
			}
		}
	}
	return ""
}

func historySessionAge(view *ui.Context, s protocol.Session) string {
	ms := lastRun(s)
	if ms == nil || *ms <= 0 {
		return ""
	}
	d := max(view.Now().Sub(time.UnixMilli(*ms)), 0)
	switch {
	case d < time.Minute:
		return i18n.T(view, "sidebar_age_seconds", "count", int(d.Seconds()))
	case d < time.Hour:
		return i18n.T(view, "sidebar_age_minutes", "count", int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.T(view, "sidebar_age_hours", "count", int(d.Hours()))
	}
	return i18n.T(view, "sidebar_age_days", "count", int(d.Hours()/24))
}

// dockedSessionControls is a docked conversation's header: New (unless
// hideNew, for a continuous conversation) and the history picker (unless
// hideHistory). move gets nil for New, or the session chosen.
func dockedSessionControls(view *ui.Context, history *dockedSessionHistory, blocked, draft, hideNew, hideHistory bool, current protocol.SessionID, list func() []protocol.Session, move func(*protocol.Session), opts dockedHistoryOptions) {
	// A new conversation is already new: it offers only its history.
	if !hideNew && !draft {
		kit.IconButton(view.Key("session-new"), icons.Plus, i18n.T(view, "chat_new"), 28, false).
			Disabled(blocked).OnClick(func() { move(nil) })
	}
	if hideHistory {
		history.open = false
		return
	}
	kit.IconButton(view.Key("session-history"), icons.History, i18n.T(view, "chat_connection_history"), 28, history.open).
		Disabled(blocked).OnClick(func() {
		opts.previews.clearFailed()
		history.open, history.query, history.row = true, "", 0
	})
	if !history.open {
		return
	}
	if blocked {
		history.open = false
		return
	}
	sessions := list()
	identityName := strings.TrimSpace(opts.identityName)
	opts.previews.ensure(opts.runtime, sessions, identityName)
	var shown []protocol.Session
	var items []kit.CommandItem
	query := strings.ToLower(history.query)
	hasNewRow := false
	if !hideNew && !draft {
		newLabel := i18n.T(view, "chat_new")
		if query == "" || strings.Contains(strings.ToLower(newLabel), query) {
			hasNewRow = true
			items = append(items, kit.CommandItem{ID: "__new__", Label: newLabel, Icon: icons.Plus})
		}
	}
	for _, session := range sessions {
		rawTitle := normalizeHistoryPreview(session.Activity.Title)
		label := ""
		switch {
		case !historyTitleIsGeneric(rawTitle, identityName):
			label = rawTitle
		default:
			if preview := opts.previews.get(session.ID, historySessionFingerprint(session)); preview != "" {
				label = preview
			} else if cached := cachedSessionPreview(opts.runtime, session.ID); cached != "" {
				label = cached
			} else if rawTitle != "" {
				label = rawTitle
			} else {
				label = i18n.T(view, "conversation")
			}
		}
		if query == "" || strings.Contains(strings.ToLower(label), query) || (rawTitle != "" && rawTitle != label && strings.Contains(strings.ToLower(rawTitle), query)) {
			shown = append(shown, session)
			items = append(items, kit.CommandItem{
				ID:      session.ID.String(),
				Label:   label,
				Detail:  historySessionAge(view, session),
				Checked: session.ID == current,
			})
		}
	}
	empty := "connection_search_empty"
	if len(sessions) == 0 && !hasNewRow {
		empty = "chat_connection_history_empty"
	}
	kit.Command(view, "session-history-picker", &history.open, &history.query, &history.row, items,
		kit.CommandProps{Placeholder: i18n.T(view, "connection_search"), Empty: i18n.T(view, empty)}, func(index int) {
			history.open = false
			if hasNewRow {
				if index == 0 {
					move(nil)
					return
				}
				index--
			}
			if index >= 0 && index < len(shown) {
				if chosen := shown[index]; chosen.ID != current {
					move(&chosen)
				}
			}
		})
}

func (r *Runtime) drawDockedConversation(view *ui.Context, slot string, target *viewmodel.Conversation, comp *composer.State, context *composer.Context, actions shell.ConversationActions, nudgeEmpty bool, emptyState func(*ui.Context)) {
	if nudgeEmpty && len(target.Turns) == 0 && !target.Session.Loading {
		ui.Column(view.Key("session-empty")).Grow(1).MinHeight(0).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			if emptyState != nil {
				emptyState(view)
			} else {
				kit.Result(view, kit.ResultProps{Title: i18n.T(view, "chat_sidebar_empty"), Icon: icons.Bot})
			}
		})
		composer.View(view, comp, context, actions)
	} else {
		conversation.DockedSlot(view, r.App.Messages, slot, target.ID, target.Turns, &target.Session, actions, func() {
			composer.View(view, comp, context, actions)
		})
	}
	conversation.Navigation(view, r.App.Messages)
}

func (state *pluginNativeState) newAssistantDraft(identity string, session protocol.Session) (*viewmodel.Conversation, *composer.State) {
	target := &viewmodel.Conversation{
		Node: state.runtime.controller.Target().String(),
		ID:   fmt.Sprintf("draft/plugin/%p/%s", state, identity),
	}
	comp := state.runtime.App.Composer(target.ID)
	state.initializeAssistantComposer(comp, session)
	state.runtime.composerInitialized[target.ID] = true
	comp.Host, comp.Permission = target.Node, composer.AskFirst
	if session.Project != nil {
		comp.Project = session.Project.String()
		for _, worktree := range state.runtime.snapshot().Worktrees {
			if worktree.ID == session.Worktree {
				comp.Worktree = worktree.Path
				break
			}
		}
	} else {
		comp.Project, comp.Worktree = "", ""
	}
	root := state.runtime.localRuntime()
	root.initPluginViews()
	root.pluginViews.drafts[target.ID] = target
	return target, comp
}

func (state *pluginNativeState) releaseConversation(mounted *pluginNativeConversation) {
	if mounted == nil || mounted.draftID == "" {
		return
	}
	root := state.runtime.localRuntime()
	if root.pluginViews != nil {
		delete(root.pluginViews.drafts, mounted.draftID)
	}
	mounted.draftID = ""
}

// releaseConversations ends the view's conversation mounts. Nothing else
// prunes a draft that never became a session and each view's draft key is
// new, so the draft's composer state goes with the view.
func (state *pluginNativeState) releaseConversations() {
	runtime := state.runtime
	for identity, mounted := range state.conversations {
		state.releaseConversation(mounted)
		delete(state.conversations, identity)
		id := fmt.Sprintf("draft/plugin/%p/%s", state, identity)
		if comp := runtime.App.DropComposer(id); comp != nil {
			runtime.clearComposerBase(comp)
		}
		delete(runtime.composerInitialized, id)
	}
}

func (state *pluginNativeState) initializeAssistantComposer(comp *composer.State, session protocol.Session) {
	if comp.Model == "" {
		state.runtime.defaultComposer(comp)
	}
	config, exists := state.runtime.composerBases[comp]
	if !exists {
		config = protocol.DefaultSessionConfig()
	}
	config.Assistant, config.Resource, config.Permission = session.Config.Assistant, session.Config.Resource, protocol.PermissionAsk
	state.runtime.setComposerBase(comp, config)
}

func (state *pluginNativeState) conversationSession(request pluginNativeConversationRequest) (protocol.Session, error) {
	info, available := state.packageInfo()
	if !available {
		return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeUnavailable, "plugin conversation scope is unavailable")
	}
	snapshot := state.runtime.snapshot()
	if request.Assistant == nil {
		id := request.Session
		if id == nil {
			id = state.scope.Session
		}
		if id == nil {
			return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeUnavailable, "conversation has no captured session")
		}
		for _, session := range snapshot.Sessions {
			if session.ID != *id || session.Archived {
				continue
			}
			for _, worktree := range snapshot.Worktrees {
				if worktree.ID == session.Worktree && pluginNativeProjectEqual(worktree.Project, session.Project) {
					return session, nil
				}
			}
		}
		return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeNotFound, "captured conversation is unavailable")
	}
	if info.Extension == nil || info.Extension.Desktop == nil {
		return protocol.Session{}, pluginNativeFault(protocol.ErrorCodePermissionDenied, "plugin assistant is not declared")
	}
	var declaration *protocol.PluginConversationDeclaration
	for _, entry := range info.Extension.Desktop.Conversations {
		if entry.ID == *request.Assistant {
			value := entry
			declaration = &value
			break
		}
	}
	if declaration == nil {
		return protocol.Session{}, pluginNativeFault(protocol.ErrorCodePermissionDenied, "plugin assistant is not declared")
	}
	var project *protocol.ProjectID
	switch declaration.Resource {
	case protocol.PluginConversationResourcePlugin:
		if request.Resource != nil {
			return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "plugin assistant does not accept a resource")
		}
	case protocol.PluginConversationResourceWorkspace:
		if request.Resource != nil || state.scope.Worktree == nil {
			return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "assistant requires a captured workspace")
		}
		found := false
		for _, worktree := range snapshot.Worktrees {
			if worktree.ID == *state.scope.Worktree {
				project, found = worktree.Project, true
				break
			}
		}
		if !found || project == nil {
			return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeUnavailable, "assistant workspace is unavailable")
		}
	case protocol.PluginConversationResourceDatabase:
		if request.Resource == nil || request.Resource.Kind != "database" {
			return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "assistant requires a captured database")
		}
		if !connectionResourceExists(snapshot, request.Resource) {
			return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeUnavailable, "assistant database is unavailable")
		}
	case protocol.PluginConversationResourceSsh:
		if request.Resource == nil || request.Resource.Kind != "ssh" {
			return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "assistant requires a captured SSH profile")
		}
		if !connectionResourceExists(snapshot, request.Resource) {
			return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeUnavailable, "assistant SSH profile is unavailable")
		}
	default:
		return protocol.Session{}, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "invalid assistant resource declaration")
	}
	for index := len(snapshot.Sessions) - 1; index >= 0; index-- {
		session := snapshot.Sessions[index]
		assistant := session.Config.Assistant
		if session.Archived || session.Delegation != nil || assistant == nil || assistant.ID != declaration.ID ||
			assistant.Package.Name != state.scope.Package.Name || !pluginNativeResourceEqual(session.Config.Resource, request.Resource) || !pluginNativeProjectEqual(session.Project, project) ||
			project != nil && session.Worktree != *state.scope.Worktree {
			continue
		}
		return session, nil
	}
	session := protocol.Session{Project: project, Config: protocol.DefaultSessionConfig()}
	session.Config.Assistant = &protocol.PluginConversationBinding{Package: state.scope.Package, ID: declaration.ID}
	session.Config.Resource = request.Resource
	if project != nil {
		session.Worktree = *state.scope.Worktree
	}
	return session, nil
}

func pluginNativeAssistantEqual(first, second *protocol.PluginConversationBinding) bool {
	return first != nil && second != nil && first.ID == second.ID && first.Package.Name == second.Package.Name
}

func connectionResourceExists(snapshot protocol.Snapshot, resource *protocol.ConnectionResource) bool {
	switch resource.Kind {
	case "database":
		id, valid := detail[protocol.DatabaseID](resource.Data)
		return valid && slices.ContainsFunc(snapshot.Databases, func(profile protocol.DatabaseProfile) bool { return profile.ID == id })
	case "ssh":
		id, valid := detail[protocol.SshID](resource.Data)
		return valid && slices.ContainsFunc(snapshot.Ssh, func(profile protocol.SshProfile) bool { return profile.ID == id })
	default:
		return false
	}
}

func pluginNativeResourceEqual(first, second *protocol.ConnectionResource) bool {
	if first == nil || second == nil {
		return first == nil && second == nil
	}
	if first.Kind != second.Kind {
		return false
	}
	switch first.Kind {
	case "database":
		left, leftValid := detail[protocol.DatabaseID](first.Data)
		right, rightValid := detail[protocol.DatabaseID](second.Data)
		return leftValid && rightValid && left == right
	case "ssh":
		left, leftValid := detail[protocol.SshID](first.Data)
		right, rightValid := detail[protocol.SshID](second.Data)
		return leftValid && rightValid && left == right
	default:
		return false
	}
}

func pluginNativeProjectEqual(first, second *protocol.ProjectID) bool {
	return first == nil && second == nil || first != nil && second != nil && *first == *second
}
