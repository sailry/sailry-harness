package sidebar

import (
	"runtime"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (s *State) conversation(c *ui.Context, cv *preview.Conversation, kind rowKind) {
	type presentation struct {
		title, worktree, path, detail      string
		status                             preview.Status
		archived, pinned, offline, twoLine bool
		reorder, showAge, nonMain          bool
		editing, pending                   bool
		generation                         uint64
	}
	ui.DynamicOn(func() presentation {
		s.revision.Get()
		x := presentation{
			title: Title(c, cv), worktree: cv.Worktree, path: cv.WorktreePath, status: cv.Status,
			archived: cv.Archived, pinned: cv.Pinned, offline: cv.Offline, twoLine: s.TwoLine,
			reorder: s.sort() == SortCreated, showAge: !cv.Updated.IsZero(), nonMain: s.nonMainWorktree(cv),
		}
		if s.TwoLine {
			_, x.detail = s.conversationSubtitle(c, cv, kind)
		}
		if s.renamingRow(cv) {
			x.editing = true
			x.generation = s.renameGeneration
			x.pending = s.renamePending
		}
		return x
	}, func(presentation) { s.conversationButton(c, cv, kind) })
}

func (s *State) conversationButton(c *ui.Context, cv *preview.Conversation, kind rowKind) {
	position := sessionPosition{selectionKey(cv), kind}
	indent := float32(pinnedIndent)
	if kind == rowTree {
		indent = treeIndent
	}
	selected := ui.NewMemo(func() bool { s.revision.Get(); return s.rows.Has(position.key) && !s.SectionShown })
	editing := s.renamingRow(cv) && s.renameKind == kind
	if s.renamingRow(cv) && s.renameKind == rowAny {
		// A pinned conversation has two copies. Edit the first visible one only.
		for _, row := range s.visibleSessionRows() {
			if row.key == position.key {
				editing = row.kind == kind
				break
			}
		}
	}
	look := func(b ui.Element) {
		kit.SidebarRowLook(c, b, false, !editing && cv.Status == preview.Running, editing, indent)
		b.Style(st.Height(rowHeight), st.Dynamic(func() st.Attr {
			p := theme.Of(c)
			return st.When(selected.Get(), st.Background(p.SidebarItem(true, false)), st.TextColor(p.SidebarAccentForeground), st.CaretColor(p.SidebarAccentForeground), st.Hover(st.Background(p.SidebarItem(true, true)), st.TextColor(p.SidebarAccentForeground)))
		}))
	}
	if editing {
		b := ui.Row().Key(RowKey(cv))
		look(b)
		b.Style(st.Align(st.Center), st.Shrink(0)).Children(func() { s.renameTitle(c, cv) })
		return
	}
	title := Title(c, cv)
	b := ui.ButtonBase().Key(RowKey(cv)).Label(title).ContextMenu(func(m *ui.Menu) {
		// MyGo builds the menu in a Watch. Resolve its targets now, but
		// publish selection changes after the menu snapshot has been read.
		// On macOS MyGo dispatches Control-click to the context menu before
		// OnPointer. Keep the sidebar's Control toggle alongside Command.
		if mods := ui.Untrack(c.Modifiers); runtime.GOOS == "darwin" && mods&ui.Ctrl != 0 {
			s.clickRow(cv, position, mods)
			c.Post(s.changed)
			return
		}
		wasSelected := s.rows.Has(position.key)
		s.sessionMenu(c, m, cv)
		if !wasSelected && s.rows.Has(position.key) {
			s.rows.anchor = position
			c.Post(s.changed)
		}
	})
	look(b)
	b.AccessSelected(selected.Get)
	muted := func() st.Color { return theme.Of(c).MutedForeground }
	twoLine := s.TwoLine
	if twoLine {
		b.Style(st.Height(kit.SidebarDetailRowHeight), st.Align(st.Center))
	}
	hovered := ui.NewSignal(false)
	var mods ui.Modifiers
	var name ui.Element
	b.OnHover(hovered.Set).OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 {
			mods = ev.Mods
			if ev.Clicks == 2 && !cv.Archived && !selectingRows(mods) && name.Valid() && name.Bounds().Contains(ev.Window) {
				s.startRename(cv, kind)
			}
		} else if ev.Kind == ui.PointerCancel {
			mods = 0
		}
	}).OnClick(func() { s.clickRow(cv, position, mods); mods = 0; s.changed() })
	b.Drag(panes.Drag{Target: panes.Target{Kind: panes.Session, ID: cv.ID}, Node: cv.Node})
	switch {
	case kind == rowPinned:
		s.reorder(c, b, cv, func(source *preview.Conversation) bool { return source.Pinned }, func(source *preview.Conversation, after bool) { s.MovePin(source, cv, after) })
	case kind == rowTree && s.sort() == SortCreated:
		s.reorder(c, b, cv, func(source *preview.Conversation) bool { return s.sessionDrag(source, cv) }, func(source *preview.Conversation, after bool) { s.MoveSession(source, cv, after) })
	}
	s.details(c, b, cv)
	titleLine := func() {
		name = sessionTitle(c, title, selected.Get)
		if !cv.Offline && s.nonMainWorktree(cv) {
			ui.Icon(icons.Network).Style(st.FontSize(14), st.TextColor(muted)).Label(cv.Worktree)
		}
		ui.Show(hovered, func() {
			if cv.Archived {
				kit.IconButton(c, icons.Inbox, i18n.T(c, "backup_unarchive"), 20, false).Key("unarchive").Style(st.TextColor(muted)).OnClick(func() { s.unarchive(cv); s.changed() })
				return
			}
			icon, label := icons.Pin, i18n.T(c, "workspace_pin")
			if cv.Pinned {
				icon, label = icons.PinOff, i18n.T(c, "workspace_unpin")
			}
			kit.IconButton(c, icon, label, 20, false).Key("pin").Style(st.TextColor(muted)).OnClick(func() { s.TogglePin(cv); s.changed() })
			// A disabled archive target focuses the enclosing row without
			// activating it. MyGo otherwise blocks the entire disabled subtree.
			// The host guard aggregates activity across the whole Node.
			// Only subscribe while this particular action is visible.
			ui.DynamicOn(func() bool {
				s.revision.Get()
				return s.canArchive(cv)
			}, func(allowed bool) {
				ui.Box().Style(st.Size(20), st.Shrink(0)).Children(func() {
					kit.IconButton(c, icons.Inbox, i18n.T(c, "workspace_archive"), 20, false).Key("archive").Style(st.TextColor(muted)).Disabled(!allowed).OnClick(func() { s.archive(c, cv); s.changed() })
					if !allowed {
						ui.Box().Style(st.Position(st.Absolute), st.Size(20)).OnPointer(func(ev ui.PointerEvent) {
							if ev.Kind == ui.PointerPress {
								b.Focus()
							}
						})
					}
				})
			})
			if cv.Status.IsUnread() && !cv.Offline {
				SessionIndicator(c, cv.Status, cv.Updated, c.Now())
			}
		}, func() {
			if kind == rowPinned && !twoLine {
				ui.Text(func() string {
					s.revision.Get()
					if pr := s.Data.ProjectHolding(cv); pr != nil {
						return pr.Name
					}
					return ""
				}).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.MaxWidth(80), st.TextColor(muted))
			}
			if cv.Offline {
				ui.Icon(icons.Network).Label(i18n.T(c, "resource_offline")).Style(st.FontSize(14), st.Shrink(0), st.TextColor(muted))
				return
			}
			if cv.Status == preview.Idle {
				if !cv.Updated.IsZero() {
					sessionAge(c, func() string {
						s.revision.Get()
						now := preview.Now
						if s.Actions != nil {
							now = c.Now()
						}
						return ageAt(c, cv.Updated, now)
					})
				}
				return
			}
			SessionIndicator(c, cv.Status, cv.Updated, c.Now())
		})
	}
	dragging := kit.DragChip(c, b, title, func() {
		if !twoLine {
			titleLine()
			return
		}
		ui.Column().Key("two-line").Style(st.Grow(1), st.Shrink(1), st.MinWidth(0), st.Gap(2)).Children(func() {
			ui.Row().Key("top").Style(st.Width(st.Fill), st.Gap(6), st.Align(st.Center)).Children(titleLine)
			if icon, detail := s.conversationSubtitle(c, cv, kind); detail != "" {
				ui.Row().Key("sub").Style(st.Width(st.Fill), st.Gap(4), st.Align(st.Center)).Children(func() {
					if icon != nil {
						ui.Icon(icon).Style(st.FontSize(11), st.TextColor(func() st.Color { return muted().Alpha(.7) }), st.Shrink(0))
					}
					ui.Text(detail).Key("sub-text").Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Ellipsis("…"), st.TextColor(func() st.Color { return theme.Of(c).SecondaryInk() }))
				})
			}
		})
	})
	b.Style(st.When(dragging.Get, st.Opacity(.5)))
}

func (s *State) reorder(c *ui.Context, b ui.Element, cv *preview.Conversation, accepts func(*preview.Conversation) bool, move func(*preview.Conversation, bool)) {
	other := func(d panes.Drag) *preview.Conversation {
		if source := s.dragged(d); source != nil && source != cv && accepts(source) {
			return source
		}
		return nil
	}
	edge := ui.NewSignal(0)
	b.OnDragMove(func(d panes.Drag, at ui.Point) {
		if other(d) == nil {
			edge.Set(0)
		} else if at.Y >= b.Bounds().H/2 {
			edge.Set(1)
		} else {
			edge.Set(-1)
		}
	}).OnDragOver(func(_ panes.Drag, over bool) {
		if !over {
			edge.Set(0)
		}
	}).OnDrop(func(d panes.Drag, at ui.Point) {
		edge.Set(0)
		if source := other(d); source != nil {
			move(source, at.Y >= b.Bounds().H/2)
			s.changed()
		}
	}).Children(func() {
		ui.DynamicOn(edge.Get, func(side int) {
			if side == 0 {
				return
			}
			line := ui.Box().Key("drop").Style(st.Position(st.Absolute), st.Left(0), st.Right(0), st.Height(2), st.Radius(1), st.Background(func() st.Color { return theme.Of(c).Primary })).PassThrough(true)
			if side > 0 {
				line.Style(st.Bottom(-1))
			} else {
				line.Style(st.Top(-1))
			}
		})
	})
}

func (s *State) renameTitle(c *ui.Context, cv *preview.Conversation) {
	generation := s.renameGeneration
	draft := ui.NewSignal(s.draft)
	active := func() bool { return generation == s.renameGeneration && s.renamingRow(cv) && !s.renamePending }
	cancel := func() {
		if active() {
			s.renaming = ""
			s.changed()
		}
	}
	commit := func() {
		if !active() {
			return
		}
		title, ok := ValidTitle(draft.Peek())
		if !ok {
			kit.Toast(c, kit.Failed, i18n.T(c, "session_title_required"))
			return
		}
		if s.Actions != nil && s.Actions.Rename != nil {
			s.renamePending = true
			s.changed()
			s.Actions.Rename(s.renameTarget, title, func(ok bool) {
				if generation != s.renameGeneration {
					return
				}
				s.renamePending = false
				if ok && s.renamingRow(cv) {
					s.renaming = ""
				}
				s.changed()
			})
			return
		}
		cv.Title, s.renaming = title, ""
		s.changed()
	}
	input := ui.TextInputBase(draft).OnChange(func() { s.draft = draft.Peek() }).OnSubmit(commit)
	input.Key("rename").Style(st.Grow(1), st.Shrink(1), st.FontSize(kit.RowFont)).FocusRing(false).Label(i18n.T(c, "workspace_rename")).AutoFocus().Disabled(s.renamePending).OnShortcut(0, ui.KeyEscape, cancel).OnFocusLeave(func() {
		if _, ok := ValidTitle(draft.Peek()); ok {
			commit()
		} else {
			cancel()
		}
	})
	kit.Level(c, input.Element, kit.RowFont, cv.Title)
}
