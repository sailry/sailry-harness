package sidebar

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

// notice tells that an action would leave the preview: it would write
// files, run git, a terminal or a model.
func notice(c *ui.Context) { kit.PreviewNotice(c) }

func (s *State) notice(c *ui.Context) {
	if s.Actions != nil {
		kit.Notify(c, "", i18n.T(c, "unavailable"))
	} else {
		notice(c)
	}
}

// ProjectActions fills the project page's More menu with the project's
// actions, as the reference's header menu.
func (s *State) ProjectActions(c *ui.Context, m *kit.Menu, pr *preview.Project) {
	t := func(key string) string { return i18n.T(c, key) }
	var menus []ProjectMenuAction
	if s.Actions != nil {
		menus = s.Actions.ProjectMenus
	} else {
		menus = []ProjectMenuAction{sampleWorktreeProjectMenu(s.sampleWorktrees)}
	}
	if m.Item(t("project_edit")).Icon(icons.Settings2).Disabled(pr.Offline).Chosen() {
		s.OpenEditor(pr)
	}
	for _, menu := range menus {
		if menu.BeforeCopy != nil {
			menu.BeforeCopy(c, m, pr)
		}
	}
	if m.Item(t("workspace_copy_path")).Icon(icons.Copy).Chosen() {
		c.WriteClipboard(pr.Path)
	}
	for _, menu := range menus {
		if menu.AfterCopy != nil {
			menu.AfterCopy(c, m, pr)
		}
	}
	if m.Item(t("project_remove")).Icon(icons.Trash).Danger().Disabled(pr.Offline).Chosen() {
		s.AskRemove(c, pr)
	}
}

// OpenOverview shows a project's page: the live adapter's, or the sample
// dataset's through the window.
func (s *State) OpenOverview(c *ui.Context, pr *preview.Project) {
	switch {
	case s.Actions != nil && s.Actions.Overview != nil:
		s.Actions.Overview(pr)
	case s.Actions == nil && s.Sample.Overview != nil:
		s.Sample.Overview(pr)
	default:
		s.notice(c)
	}
}

func (s *State) sampleWorktrees(c *ui.Context, pr *preview.Project, op, path string) {
	if !kit.Demo(c) {
		s.notice(c)
		return
	}
	switch op {
	case "create":
		s.addWorktree(pr)
		s.newIn(pr)
	case "select":
		s.OpenOverview(c, pr)
	case "remove":
		i := slices.IndexFunc(pr.Worktrees, func(w preview.Worktree) bool { return !w.Main && (path == "" || w.Path == path) })
		if i < 0 {
			return
		}
		tree := pr.Worktrees[i]
		s.confirm = confirm{open: true, title: i18n.T(c, "worktree_remove"), message: tree.Path + "\n" + i18n.T(c, "worktree_remove_confirm"),
			action: i18n.T(c, "worktree_remove"), run: func() {
				pr.Worktrees = slices.DeleteFunc(pr.Worktrees, func(w preview.Worktree) bool { return w == tree })
			}}
		s.Refresh()
	}
}

// addWorktree adds a worktree to a sample project, in memory: a branch named
// after the project's sessions made here, beside the project's folder.
func (s *State) addWorktree(pr *preview.Project) preview.Worktree {
	if len(pr.Worktrees) == 0 {
		branch := pr.Branch
		if branch == "" {
			branch = "main"
		}
		pr.Worktrees = []preview.Worktree{{Branch: branch, Path: pr.Path, Main: true}}
	}
	s.created++
	tree := preview.Worktree{Branch: fmt.Sprintf("worktree-%d", s.created), Path: fmt.Sprintf("%s-worktree-%d", pr.Path, s.created)}
	pr.Worktrees = append(pr.Worktrees, tree)
	return tree
}

// fork copies a sample session beside itself, in memory, and shows the copy:
// in the session's own worktree, or in a new one.
func (s *State) fork(pr *preview.Project, cv *preview.Conversation, worktree bool) {
	if pr != nil {
		s.Fork(cv, "", worktree)
	}
}

// Fork copies a sample session beside itself, in memory, and shows the copy:
// all of it, or its turns up to turn, where the copy is at rest; in the
// session's own worktree, or in a new one of its project.
func (s *State) Fork(cv *preview.Conversation, turn string, worktree bool) {
	pr := s.Data.ProjectHolding(cv)
	s.created++
	fork := *cv
	owner := "chat"
	if pr != nil {
		owner = pr.ID
	}
	fork.ID = fmt.Sprintf("%s/fork-%d", owner, s.created)
	fork.Turns = slices.Clone(cv.Turns)
	if at := slices.IndexFunc(fork.Turns, func(t conversation.Turn) bool { return t.ID == turn }); at >= 0 {
		fork.Turns = fork.Turns[:at+1]
		fork.Status, fork.Waiting, fork.Queue, fork.Animating = preview.Idle, composer.Interactions{}, nil, false
		if last := &fork.Turns[at]; last.Reply.Status.Active() {
			last.Reply.Status, last.Reply.Phase = conversation.Cancelled, conversation.PhaseNone
		}
	}
	fork.Pinned, fork.Updated, fork.Created = false, preview.Now, 10000+s.created
	if pr == nil {
		at := slices.Index(s.Data.Unassigned, cv)
		s.Data.Unassigned = slices.Insert(s.Data.Unassigned, max(at, 0), &fork)
		s.show(&fork)
		return
	}
	if worktree {
		tree := s.addWorktree(pr)
		fork.Worktree, fork.WorktreePath = tree.Branch, tree.Path
	}
	at := slices.Index(pr.Conversations, cv)
	pr.Conversations = slices.Insert(pr.Conversations, max(at, 0), &fork)
	s.expand("project/" + pr.ID)
	s.show(&fork)
}

// AddWorktree adds a worktree to a sample project, in memory.
func (s *State) AddWorktree(pr *preview.Project) preview.Worktree { return s.addWorktree(pr) }

func (s *State) canArchive(cv *preview.Conversation) bool {
	if cv == nil || cv.Archived || cv.Offline || cv.Status == preview.Running || cv.Status == preview.Waiting || len(cv.Queue) != 0 {
		return false
	}
	return s.Actions == nil || s.Actions.CanArchive == nil || s.Actions.CanArchive(cv)
}

func (s *State) unarchive(cv *preview.Conversation) {
	if cv == nil || !cv.Archived {
		return
	}
	if s.Actions != nil && s.Actions.Unarchive != nil {
		s.Actions.Unarchive(cv)
	} else if s.Actions == nil {
		cv.Archived = false
	}
}

func (s *State) archive(c *ui.Context, cv *preview.Conversation) {
	if !s.canArchive(cv) {
		return
	}
	switch {
	case s.Actions == nil:
		cv.Archived = true
	case s.Actions.Archive != nil:
		s.Actions.Archive(cv)
	default:
		s.notice(c)
	}
}

// AskRemove confirms a project's removal, naming it and what follows. The
// preview keeps a project its sessions still use, and says so instead; the
// demo removes it as a live window does, its sessions leaving the list with
// it.
func (s *State) AskRemove(c *ui.Context, pr *preview.Project) {
	message := i18n.T(c, "project_remove_named", "name", pr.Path)
	if s.Actions == nil {
		if len(pr.Conversations) > 0 && !kit.Demo(c) {
			kit.Toast(c, kit.Failed, i18n.T(c, "project_remove_sessions"))
			return
		}
		// The demo asks as a live window does.
		if !kit.Demo(c) {
			message = i18n.T(c, "project_remove_sample", "name", pr.Path)
		}
	}
	s.confirm = confirm{open: true, title: i18n.T(c, "project_remove"), message: message, action: i18n.T(c, s.removeLabel(c)),
		run: func() { s.remove(pr) }}
	s.Refresh()
}

// remove takes a project out of its Node's inventory through the live
// adapter, or out of the preview's memory.
func (s *State) remove(pr *preview.Project) {
	if s.Actions != nil && s.Actions.RemoveProject != nil {
		s.Actions.RemoveProject(pr)
		return
	}
	for i, p := range s.Data.Projects {
		if p == pr {
			s.Data.Projects = append(s.Data.Projects[:i:i], s.Data.Projects[i+1:]...)
		}
	}
	switch {
	case s.Data.Find(s.Selected) == nil:
		if ids := s.Order(); len(ids) > 0 {
			s.SelectOn("", ids[0])
		}
	case s.Current() == nil:
		// The selected host's session left with its project; another
		// host's of its ID stays selected by ID, as before.
		s.SelectOn("", s.Selected)
	}
}

// StartRename edits a conversation's title in place.
func (s *State) StartRename(cv *preview.Conversation) {
	s.startRename(cv, rowAny)
}

func (s *State) startRename(cv *preview.Conversation, kind rowKind) {
	s.renaming, s.draft = cv.ID, cv.Title
	s.renameKind = kind
	s.renameTarget = cv
	s.renamePending = false
	s.renameGeneration++
	s.Refresh()
}

// renamingRow reports whether cv's row is the one renamed: the session on its
// host, not another host's of the same ID.
func (s *State) renamingRow(cv *preview.Conversation) bool {
	return s.renaming != "" && s.renameTarget != nil && RowKey(s.renameTarget) == RowKey(cv)
}
