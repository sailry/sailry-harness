//go:build !mygo1

package sidebar

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func (s *State) sessionMenu(c *ui.Context, m *ui.Menu, cv *preview.Conversation) {
	if targets := s.menuTargets(cv); len(targets) > 1 {
		s.BatchSessionMenu(c, m, targets)
		return
	}
	s.SessionMenu(c, m, cv)
}

// SessionMenu is a single session's right-click menu, the system's, with the
// reference's items in its order. Actions on the preview's rows change them
// in memory; the rest tell the preview notice. The demo, which says nothing
// of itself, forks in memory and leaves out what needs a Node or the system:
// Export, Open folder and New window.
func (s *State) SessionMenu(c *ui.Context, m *ui.Menu, cv *preview.Conversation) {
	t := func(key string) string { return i18n.T(c, key) }
	if cv.Archived {
		s.archivedMenu(c, m, cv)
		return
	}
	if m.Item(t("workspace_rename")).Chosen() {
		s.StartRename(cv)
	}
	pin := t("workspace_pin")
	if cv.Pinned {
		pin = t("workspace_unpin")
	}
	if m.Item(pin).Chosen() {
		s.TogglePin(cv)
	}
	read := t("session_mark_unread")
	if cv.Status.IsUnread() {
		read = t("session_mark_read")
	}
	if m.Item(read).Disabled(cv.Status == preview.Running || cv.Status == preview.Waiting).Chosen() {
		if s.Actions != nil && s.Actions.Read != nil {
			s.Actions.Read(cv, cv.Status.IsUnread())
		} else if cv.Status.IsUnread() {
			cv.Status = preview.Idle
		} else {
			cv.Status = preview.Unread
		}
	}
	m.Separator()
	if m.Item(t("workspace_archive")).Disabled(!s.canArchive(cv)).Chosen() {
		s.archive(c, cv)
	}
	if m.Item(t("session_delete")).Chosen() {
		s.confirmDelete(c, cv)
	}
	m.Separator()
	pr := s.Data.ProjectHolding(cv)
	if s.SessionMenuActions != nil && pr != nil && !cv.Offline {
		s.SessionMenuActions(c, m, SessionMenuTarget{Node: cv.Node, Project: pr.ID, Session: cv.ID, Title: Title(c, cv), ProjectName: pr.Name})
	}
	m.Submenu(t("content_copy"), func(m *ui.Menu) {
		if m.Item(t("workspace_copy_title")).Chosen() {
			c.WriteClipboard(Title(c, cv))
		}
		if m.Item(t("session_copy_id")).Chosen() {
			c.WriteClipboard(cv.ID)
		}
		if m.Item(t("workspace_copy_path")).Disabled(pr == nil).Chosen() {
			c.WriteClipboard(sessionPath(pr, cv))
		}
	})
	// The demo's sessions have no file to write.
	demo := s.Actions == nil && kit.Demo(c)
	if !demo {
		m.Submenu(t("conversation_export"), func(m *ui.Menu) {
			for format, key := range []string{"conversation_export_markdown", "conversation_export_html", "conversation_export_image"} {
				if m.Item(t(key)).Disabled(!conversation.ExportSupported(conversation.ExportFormat(format))).Chosen() {
					if s.Actions != nil && s.Actions.Export != nil {
						s.Actions.Export(cv, conversation.ExportFormat(format))
					} else {
						s.notice(c)
					}
				}
			}
		})
	}
	m.Separator()
	busy := cv.Status == preview.Running || cv.Status == preview.Waiting
	m.Submenu(t("session_fork"), func(m *ui.Menu) {
		if m.Item(t("session_fork_here")).Disabled(busy || pr == nil).Chosen() {
			if s.Actions != nil && s.Actions.ForkHere != nil {
				s.Actions.ForkHere(cv)
			} else if demo {
				s.fork(pr, cv, false)
			} else {
				s.notice(c)
			}
		}
		// A live window without the worktree actions offers none.
		if (s.Actions == nil || s.Actions.ForkWorktree != nil) && m.Item(t("session_fork_worktree")).Disabled(busy || pr == nil).Chosen() {
			if s.Actions != nil && s.Actions.ForkWorktree != nil {
				s.Actions.ForkWorktree(cv)
			} else if demo {
				s.fork(pr, cv, true)
			} else {
				s.notice(c)
			}
		}
	})
	if demo {
		// Its folders are not on this disk, and it opens no second window.
		return
	}
	m.Separator()
	if m.Item(t("files_open")).Disabled(pr == nil).Chosen() {
		if s.Actions != nil && s.Actions.OpenWorkspace != nil {
			s.Actions.OpenWorkspace(pr, cv)
		} else {
			s.notice(c)
		}
	}
	if m.Item(t("session_new_window")).Chosen() {
		if s.Actions != nil && s.Actions.OpenWindow != nil {
			s.Actions.OpenWindow(cv.ID)
		} else {
			s.notice(c)
		}
	}
}

// BatchSessionMenu builds the shared menu for a selection of sessions.
func (s *State) BatchSessionMenu(c *ui.Context, m *ui.Menu, targets []*preview.Conversation) {
	switch len(targets) {
	case 0:
		return
	case 1:
		s.SessionMenu(c, m, targets[0])
		return
	}
	var active, archived bool
	for _, cv := range targets {
		if cv.Archived {
			archived = true
		} else {
			active = true
		}
	}
	if active && m.Item(i18n.T(c, "workspace_archive")).ID("archive").Disabled(!slices.ContainsFunc(targets, s.canArchive)).Chosen() {
		for _, cv := range targets {
			s.archive(c, cv)
		}
	}
	if archived && m.Item(i18n.T(c, "backup_unarchive")).ID("unarchive").Chosen() {
		for _, cv := range targets {
			s.unarchive(cv)
		}
	}
	if m.Item(i18n.T(c, "session_delete")).ID("delete").Chosen() {
		s.confirmDelete(c, targets...)
	}
}

// archivedMenu is an archived session's menu: it has no row to rename or
// pin, so it restores, deletes or copies.
func (s *State) archivedMenu(c *ui.Context, m *ui.Menu, cv *preview.Conversation) {
	t := func(key string) string { return i18n.T(c, key) }
	if m.Item(t("backup_unarchive")).Chosen() {
		s.unarchive(cv)
	}
	if m.Item(t("session_delete")).Chosen() {
		s.confirmDelete(c, cv)
	}
	m.Separator()
	m.Submenu(t("content_copy"), func(m *ui.Menu) {
		if m.Item(t("workspace_copy_title")).Chosen() {
			c.WriteClipboard(Title(c, cv))
		}
		if m.Item(t("session_copy_id")).Chosen() {
			c.WriteClipboard(cv.ID)
		}
	})
}

// projectMenu is a project row's right-click menu, the system's, with the
// reference's groups in its order: the project's page and editor, what is
// made in it, its path, its removal. The reference's own items are Project
// overview, Edit project, New session, Copy path and Remove project; what
// follows New session is the project_menu slot for native and contributed
// actions. The live window fills the slot through Actions.ProjectMenu; the
// sample's New terminal and worktree actions stay in memory.
func (s *State) projectMenu(c *ui.Context, m *ui.Menu, pr *preview.Project) {
	s.projectMenuWith(c, m, pr, nil)
}

// projectMenuWith is projectMenu with a product's items, when extra is set,
// after the new-session item.
func (s *State) projectMenuWith(c *ui.Context, m *ui.Menu, pr *preview.Project, extra func(*ui.Menu)) {
	t := func(key string) string { return i18n.T(c, key) }
	if m.Item(t("workspace_project")).Chosen() {
		s.OpenOverview(c, pr)
	}
	if m.Item(t("project_edit")).Disabled(pr.Offline).Chosen() {
		s.OpenEditor(pr)
	}
	m.Separator()
	if m.Item(t("workspace_new_session")).Chosen() {
		s.newIn(pr)
	}
	if s.ProjectMenuActions != nil {
		s.ProjectMenuActions(c, m, pr)
	}
	if extra != nil {
		extra(m)
	}
	if s.Actions == nil {
		s.TerminalItem(c, m, pr)
		sampleWorktreeProjectMenu(s.sampleWorktrees).Context(c, m, pr)
	} else if s.Actions.ProjectMenu != nil {
		s.Actions.ProjectMenu(c, m, pr)
	}
	m.Separator()
	if m.Item(t("workspace_copy_path")).Chosen() {
		c.WriteClipboard(pr.Path)
	}
	m.Separator()
	if m.Item(t("project_remove")).Disabled(pr.Offline).Chosen() {
		s.AskRemove(c, pr)
	}
}

// TerminalItem draws the native New terminal entry in the project menu.
func (s *State) TerminalItem(c *ui.Context, m *ui.Menu, pr *preview.Project) {
	open := s.Sample.NewTerminal
	if s.Actions != nil {
		open = s.Actions.NewTerminal
	}
	if open != nil && m.Item(i18n.T(c, "workspace_new_terminal")).Disabled(pr.Offline).Chosen() {
		open(pr)
	}
}

// renameTitle takes the title's place in the row. Enter or leaving it keeps
// a valid title, and Escape gives up.
func (s *State) renameTitle(c *ui.Context, cv *preview.Conversation, text ui.Color) {
	commit := func() {
		if !s.renamingRow(cv) || s.renamePending {
			return
		}
		title, ok := ValidTitle(s.draft)
		if !ok {
			kit.Toast(c, kit.Failed, i18n.T(c, "session_title_required"))
			return
		}
		if s.Actions != nil && s.Actions.Rename != nil {
			s.renamePending = true
			generation := s.renameGeneration
			s.Actions.Rename(s.renameTarget, title, func(ok bool) {
				if generation != s.renameGeneration {
					return
				}
				s.renamePending = false
				if ok && s.renamingRow(cv) {
					s.renaming = ""
				}
			})
			return
		}
		cv.Title, s.renaming = title, ""
	}
	in := ui.TextInputBase(c.Key("rename"), &s.draft).Grow(1).Shrink(1).FontSize(14).
		TextColor(text).CaretColor(text).FocusRing(false).
		Label(i18n.T(c, "workspace_rename")).AutoFocus().Disabled(s.renamePending)
	kit.Level(c, in, 14, cv.Title)
	in.OnSubmit(commit)
	if in.Shortcut(0, ui.KeyEscape) {
		s.renaming = ""
	}
	if in.FocusLeft() && s.renamingRow(cv) && !s.renamePending {
		if _, ok := ValidTitle(s.draft); ok {
			commit()
		} else {
			s.renaming = ""
		}
	}
}
