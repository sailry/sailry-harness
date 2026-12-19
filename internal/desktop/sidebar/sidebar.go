// Package sidebar is the Projects conversation navigation beside the rail:
// pinned conversations and projects with their conversations as a tree.
package sidebar

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/picker"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// Layout metrics.
const (
	rowHeight    = kit.SidebarChildHeight
	rowGap       = 4
	treeIndent   = kit.SidebarChildInset
	pinnedIndent = 12
)

// State is the sidebar's part of the app state.
type State struct {
	// Changed notifies the shell after a user action. Refresh never calls it.
	Changed      func()
	HideHosts    bool
	Data         *viewmodel.Data
	Actions      *Actions
	Sample       Sample
	Metrics      *Metrics
	Selected     string // conversation ID
	SelectedHost string
	// SectionShown is set while a Section row's page shows: no session row
	// is drawn as the current one.
	SectionShown bool
	// FooterHost is the host of the selected conversation, which the footer
	// names and whose metrics it shows; the runtime sets it. Empty falls back
	// to the local host.
	FooterHost string
	// HostConnection reports the monitor's connection status when known.
	HostConnection func(id string) (connected, known bool)
	// ManageHosts opens Settings → Remote connections from the footer's host
	// menu; nil leaves the entry out.
	ManageHosts func()
	// Sections and NewSessionEntries are what native pages add: groups after
	// Pinned, and items in New session's menu. The shell sets them.
	SessionMenuActions func(*ui.Context, *ui.Menu, SessionMenuTarget)
	ProjectRowBadge    func(*ui.Context, *viewmodel.Project) string
	ProjectMenuActions func(*ui.Context, *ui.Menu, *viewmodel.Project)
	Sections           func(*ui.Context) []Section
	NewChatHint        string // shortcut shown on the workspace pencil while the modifier is held
	NewSessionEntries  func(*ui.Context) []NewSessionEntry
	// Terminal is the project terminal the workspace shows, whose row is
	// selected instead of a conversation's; the shell sets it.
	Terminal     string
	terminalName string // localized fallback used by display and range selection
	Preview      bool
	Archived     bool // show archived sessions across the sidebar, without changing selection
	TwoLine      bool // show 2-line conversation previews in the Projects section
	// Sort is the order of the projects and of the conversations in the
	// chats and in each project, as a Sort: the session order preference,
	// which the sort menu sets. New gives the sidebar its own, SortUpdated;
	// the shell points it at the setting.
	Sort *int
	// selection is the host a row or pane chose Selected on (SelectOn); it
	// holds while Selected still names that ID.
	selection rowKey
	// current is the selected conversation as this build's rows show it.
	current *viewmodel.Conversation
	rows    sidebarSelection
	// shown is set when the sidebar opens a conversation, also the selected
	// one; the shell takes it to go back to the conversation.
	shown bool
	// asked is set when New session is asked; the shell takes it to put the
	// focus in the draft's editor.
	asked bool
	viewState
	more    map[string]bool
	created int

	renaming         string // the conversation renamed in place
	draft            string // its title as typed
	secRenameKey     string // the contributed section row renamed in place
	secRenameText    string
	renameKind       rowKind
	renameTarget     *viewmodel.Conversation
	renamePending    bool
	renameGeneration uint64

	editor           Editor
	editorGeneration uint64
	// Picker is the window's file and directory picker, which the project
	// editor and Open folder use; the shell builds it over the dialogs.
	Picker   *picker.State
	catalogs map[string]*picker.Catalog // the preview's sample directories, by host
	confirm  confirm
}

// confirm is the one confirmation the sidebar shows at a time: archive in
// the preview, deleting a session, or removing a project.
type confirm struct {
	open                   bool
	title, message, action string
	run                    func()
}

// pinned returns the pinned group's conversations in their order.
func (s *State) pinned() []*preview.Conversation {
	if s.Archived {
		return nil
	}
	var pinned []*preview.Conversation
	s.each(func(cv *preview.Conversation) {
		if cv.Pinned && !cv.Archived {
			pinned = append(pinned, cv)
		}
	})
	return OrderPinsFunc(pinned, func(cv *preview.Conversation) Pin {
		return Pin{ID: cv.ID, Order: cv.PinOrder, LastRun: cv.Updated, Created: cv.Created}
	})
}

// each runs fn on every project conversation.
func (s *State) each(fn func(cv *preview.Conversation)) {
	for _, p := range s.Data.Projects {
		for _, cv := range p.Conversations {
			fn(cv)
		}
	}
}

// sort is the order chosen, SortUpdated for a value that is none.
func (s *State) sort() Sort {
	if *s.Sort < int(SortCreated) || *s.Sort > int(SortName) {
		return SortUpdated
	}
	return Sort(*s.Sort)
}

// sessions returns the conversations in the chosen archive mode and order.
// The list is in creation order, newest first.
func (s *State) sessions(list []*preview.Conversation) []*preview.Conversation {
	var shown []*preview.Conversation
	for _, cv := range list {
		if cv.Archived == s.Archived {
			shown = append(shown, cv)
		}
	}
	return SortedFunc(shown, s.sort(), func(cv *preview.Conversation) Entry {
		return Entry{ID: cv.ID, Name: cv.Title, Updated: cv.Updated}
	})
}

// projects returns the projects in the order chosen. The data lists them
// oldest first; a project's last run is the latest of its conversations'.
func (s *State) projects() []*preview.Project {
	entries := map[*preview.Project]Entry{}
	var list []*preview.Project
	for _, pr := range slices.Backward(s.Data.Projects) {
		e := Entry{ID: pr.ID, Name: pr.Name}
		for _, cv := range pr.Conversations {
			if cv.Archived == s.Archived && cv.Updated.After(e.Updated) {
				e.Updated = cv.Updated
			}
		}
		entries[pr] = e
		list = append(list, pr)
	}
	return SortedFunc(list, s.sort(), func(pr *preview.Project) Entry { return entries[pr] })
}

// Order is the order of next and previous conversation: pinned, then each
// project's, as the sidebar lists them, without repeats.
func (s *State) Order() []string {
	seen := map[string]bool{}
	var ids []string
	add := func(list []*preview.Conversation) {
		for _, cv := range list {
			if !seen[cv.ID] {
				seen[cv.ID] = true
				ids = append(ids, cv.ID)
			}
		}
	}
	add(s.pinned())
	for _, p := range s.projects() {
		add(s.sessions(p.Conversations))
	}
	return ids
}

// footerHost prefers the open monitor, then the session's host, then the local one.
func (s *State) footerHost() (viewmodel.Host, bool) {
	if s.Data == nil || s.Data.Workspace == nil || len(s.Data.Workspace.Hosts) == 0 {
		return viewmodel.Host{}, false
	}
	hosts := s.Data.Workspace.Hosts
	for _, want := range []string{s.SelectedHost, s.FooterHost} {
		for _, h := range hosts {
			if want != "" && h.ID == want {
				return h, true
			}
		}
	}
	for _, h := range hosts {
		if h.Local {
			return h, true
		}
	}
	return hosts[0], true
}

func (s *State) hostTitle(c *ui.Context, host viewmodel.Host) string {
	title := host.Name
	if title == "" {
		title = host.ID
	}
	if host.Local && title == "local_host_name" {
		return i18n.T(c, "sidebar_local_host")
	}
	if s.Preview {
		title = i18n.T(c, title)
	}
	return title
}

func (s *State) openHost(id string) {
	if s.Actions != nil && s.Actions.OpenHost != nil {
		s.Actions.OpenHost(id)
		return
	}
	if s.Sample.OpenHost != nil {
		s.Sample.OpenHost(id)
	}
}

// projectStatus returns the highest-priority active status across a project's
// non-archived conversations: Waiting and running take precedence over unread results.
func projectStatus(pr *preview.Project) preview.Status {
	if pr == nil {
		return preview.Idle
	}
	status := preview.Idle
	for _, cv := range pr.Conversations {
		if cv == nil || cv.Archived {
			continue
		}
		switch cv.Status {
		case preview.Waiting:
			return preview.Waiting
		case preview.Running:
			status = preview.Running
		case viewmodel.FailedUnread:
			if status != preview.Running {
				status = cv.Status
			}
		case preview.Unread:
			if status == preview.Idle {
				status = cv.Status
			}
		}
	}
	return status
}

// rowKind is where a conversation row is: its look and what it shows.
type rowKind int

const (
	rowPlain  rowKind = iota // chats without a project
	rowTree                  // under a project, on the tree guide
	rowPinned                // pinned: the project's name, and drags to reorder
	rowAny    rowKind = -1   // use the first visible copy
)

// RowKey keys a session's element among its siblings: its host and its ID,
// since two hosts may list a session of one ID, as one restored from the
// other's backup.
func RowKey(cv *preview.Conversation) any { return rowKey{cv.Node, cv.ID} }

type rowKey struct{ node, id string }

func (s *State) nonMainWorktree(cv *preview.Conversation) bool {
	if project := s.Data.ProjectHolding(cv); project != nil {
		for _, tree := range project.Worktrees {
			if cv.WorktreePath != "" && cv.WorktreePath == tree.Path || cv.WorktreePath == "" && cv.Worktree != "" && cv.Worktree == tree.Branch {
				return !tree.Main
			}
		}
	}
	return false
}

// dragged returns the session a drag carries: a row's on its host, a pane's
// by its ID as the pane itself resolves it.
func (s *State) dragged(d panes.Drag) *preview.Conversation {
	if d.TabKey != nil || d.Target.Kind != panes.Session {
		return nil
	}
	if d.Node != "" {
		return s.Data.FindOn(d.Node, d.Target.ID)
	}
	return s.Data.Find(d.Target.ID)
}

// sessionDrag reports whether source is another session of cv's project
// that is not archived.
func (s *State) sessionDrag(source, cv *preview.Conversation) bool {
	if source == nil || source == cv || source.Archived || source.Node != cv.Node {
		return false
	}
	pr := s.Data.ProjectHolding(cv)
	return pr != nil && pr == s.Data.ProjectHolding(source)
}

// MoveSession moves a project's session before or after another of the
// same project in its manual order.
func (s *State) MoveSession(from, to *preview.Conversation, after bool) {
	pr := s.Data.ProjectHolding(to)
	if from == nil || to == nil || pr == nil || pr != s.Data.ProjectHolding(from) {
		return
	}
	if s.Actions != nil {
		if s.Actions.MoveSession != nil {
			s.Actions.MoveSession(from, to, after)
		}
		return
	}
	if moved, ok := MovePin(pr.Conversations, from, to, after); ok {
		copy(pr.Conversations, moved)
	}
}

// MovePin moves a pinned conversation before or after another, giving the
// pins their new order.
func (s *State) MovePin(source, target *preview.Conversation, after bool) {
	if source == nil || target == nil {
		return
	}
	if s.Actions != nil && s.Actions.MovePin != nil {
		s.Actions.MovePin(source, target, after)
		return
	}
	moved, ok := MovePin(s.pinned(), source, target, after)
	if !ok {
		return
	}
	for i, cv := range moved {
		n := i
		cv.PinOrder = &n
	}
}

// TogglePin pins a conversation at the end of the pinned, or unpins it.
func (s *State) TogglePin(cv *preview.Conversation) {
	if s.Actions != nil && s.Actions.Pin != nil {
		s.Actions.Pin(cv)
		return
	}
	if cv.Pinned {
		cv.Pinned, cv.PinOrder = false, nil
		return
	}
	var orders []*int
	for _, p := range s.pinned() {
		orders = append(orders, p.PinOrder)
	}
	n := NextPinOrder(orders)
	cv.Pinned, cv.PinOrder = true, &n
}

func (s *State) conversationSubtitle(c *ui.Context, cv *preview.Conversation, kind rowKind) (*ui.SVG, string) {
	if br := strings.TrimSpace(cv.Worktree); br != "" {
		return icons.GitBranch, br
	}
	if kind == rowPinned {
		if pr := s.Data.ProjectHolding(cv); pr != nil && strings.TrimSpace(pr.Name) != "" {
			return icons.Folder, pr.Name
		}
	}
	if cv.Archived {
		return icons.Archive, i18n.T(c, "sidebar_sessions_archived")
	}
	for i := len(cv.Turns) - 1; i >= 0; i-- {
		turn := cv.Turns[i]
		for j := len(turn.Reply.Blocks) - 1; j >= 0; j-- {
			if txt := strings.Join(strings.Fields(turn.Reply.Blocks[j].Text), " "); txt != "" {
				return icons.Chat, txt
			}
		}
		if txt := strings.Join(strings.Fields(turn.User), " "); txt != "" {
			return icons.Chat, txt
		}
	}
	switch cv.Status {
	case preview.Running:
		return icons.Chat, i18n.T(c, "activity_running")
	case preview.Waiting:
		return icons.Chat, i18n.T(c, "activity_waiting")
	}
	return icons.Chat, i18n.T(c, "conversation")
}

// ageAt is the short age of sidebar rows: 45s, 12m, 3h, 2d.
func ageAt(c *ui.Context, t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := max(now.Sub(t), 0)
	switch {
	case d < time.Minute:
		return i18n.T(c, "sidebar_age_seconds", "count", int(d.Seconds()))
	case d < time.Hour:
		return i18n.T(c, "sidebar_age_minutes", "count", int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.T(c, "sidebar_age_hours", "count", int(d.Hours()))
	}
	return i18n.T(c, "sidebar_age_days", "count", int(d.Hours()/24))
}

func unreadTone(status viewmodel.Status) kit.Tone {
	if status == viewmodel.FailedUnread {
		return kit.Info
	}
	return kit.Positive
}

// Acknowledge only an explicitly opened result. Focus, redraw and restored
// selections must not consume a completion that arrived after the last click.
func (s *State) Acknowledge(cv *viewmodel.Conversation) {
	if cv == nil || cv.Offline || !cv.Status.IsUnread() {
		return
	}
	if s.Actions != nil && s.Actions.Read != nil {
		s.Actions.Read(cv, true)
	}
}

// show opens a conversation from the sidebar: it selects it on its host and,
// for the shell, marks that the conversation is to show, also when it is the
// selected one behind a host or project page.
func (s *State) show(cv *preview.Conversation) {
	s.Acknowledge(cv)
	s.SelectOn(cv.Node, cv.ID)
	s.shown = true
}

// Show opens cv as its row does: selected, and the shell goes back to the
// conversation.
func (s *State) Show(cv *viewmodel.Conversation) { s.show(cv) }

// SelectOn selects session id of host node. An empty node selects by ID
// alone, as setting Selected does.
func (s *State) SelectOn(node, id string) {
	s.Selected, s.selection = id, rowKey{node, id}
}

// SelectedNode is the host Selected was chosen on, empty when it was set by
// ID alone: a later write of another ID to Selected drops the host.
func (s *State) SelectedNode() string {
	if s.selection.id != s.Selected {
		s.selection = rowKey{}
	}
	return s.selection.node
}

// Current is the selected conversation's row: the one on the host it was
// chosen on, or the first of its ID when no host was named. A named host's
// session that is not listed has no row; another host's of its ID is not it.
func (s *State) Current() *viewmodel.Conversation {
	if node := s.SelectedNode(); node != "" {
		return s.Data.FindOn(node, s.Selected)
	}
	return s.Data.Find(s.Selected)
}

// TakeShown reports, once, whether the sidebar opened a conversation since
// the last call.
func (s *State) TakeShown() bool {
	shown := s.shown
	s.shown = false
	return shown
}

// TakeDraft reports, once, whether New session was asked since the last
// call: the shell then puts the focus in the draft's editor, also when the
// page already shows that draft and nothing else changes.
func (s *State) TakeDraft() bool {
	asked := s.asked
	s.asked = false
	return asked
}

// unsent reports whether a conversation is a new one nothing was sent in:
// the reference's single draft. Live, the runtime owns the drafts and keeps
// them out of the sidebar's data, so none of its rows is one.
func (s *State) unsent(cv *preview.Conversation) bool {
	return s.Actions == nil && cv.Title == "" && len(cv.Turns) == 0 && cv.Status == preview.Idle && !cv.Archived
}

// unsentIn returns the unsent conversation of a list, nil for none.
func (s *State) unsentIn(list []*preview.Conversation) *preview.Conversation {
	for _, cv := range list {
		if s.unsent(cv) {
			return cv
		}
	}
	return nil
}

// NewChat opens an empty chat without a project, in memory only: the unsent
// one when there is one, as the reference keeps a single draft, otherwise a
// new one. The button stays enabled over the draft already shown: its click
// puts the focus back in the draft's editor (TakeDraft).
func (s *State) NewChat() {
	s.asked = true
	if cv := s.unsentIn(s.Data.Unassigned); cv != nil {
		s.show(cv)
		return
	}
	s.shown = true
	if s.Actions != nil && s.Actions.NewDraft != nil {
		s.Actions.NewDraft(nil)
		return
	}
	s.created++
	cv := &preview.Conversation{ID: fmt.Sprintf("chat/new-%d", s.created), Updated: preview.Now, Created: 10000 + s.created}
	s.Data.Unassigned = append([]*preview.Conversation{cv}, s.Data.Unassigned...)
	s.Selected = cv.ID
}

// newIn opens an empty conversation in a project, in memory only: its
// unsent one when it has one, otherwise a new one.
func (s *State) newIn(pr *preview.Project) {
	s.asked = true
	if cv := s.unsentIn(pr.Conversations); cv != nil {
		s.expand("project/" + pr.ID)
		s.show(cv)
		return
	}
	s.shown = true
	if s.Actions != nil && s.Actions.NewDraft != nil {
		s.Actions.NewDraft(pr)
		return
	}
	s.created++
	cv := &preview.Conversation{ID: fmt.Sprintf("%s/new-%d", pr.ID, s.created), Updated: preview.Now, Created: 10000 + s.created}
	pr.Conversations = append([]*preview.Conversation{cv}, pr.Conversations...)
	s.expand("project/" + pr.ID)
	s.Selected = cv.ID
}

// NewSession opens an empty conversation in a project, as the project
// menu's New session does.
func (s *State) NewSession(pr *preview.Project) { s.newIn(pr) }

// Title is a conversation's title, or the "New conversation" copy while it
// has none.
func Title(c *ui.Context, cv *preview.Conversation) string {
	if cv.Title == "" {
		return i18n.T(c, "conversation")
	}
	return cv.Title
}
