package panel

import (
	"github.com/egoist/mygo/style"
	"slices"

	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Panel layout metrics.
const (
	barHeight = 40
	tabHeight = kit.StripTabHeight
	tabMax    = 180
	rowHeight = 28
	footer    = 32
)

// notice tells that an action would leave the preview: write files, run
// git, a terminal or load a page.
func notice(c *ui.Context) { kit.PreviewNotice(c) }

// Shortcut is a shortcut's text as menus and the launcher show it.
type Shortcut func(mods ui.Modifiers, key ui.Key) string

// A retained strip or body can receive a last update while its host is
// switching projects. Never bind the outgoing project back into the model.
func (s *State) syncMounted(pr *Project) {
	if s.pr == pr && (s.TabProject == nil || s.projectOf(s.Active) == pr) {
		s.Sync(pr)
		s.nameDocument()
	}
}

// View builds the panel's content, the tab host's body: the active tab's
// item, or the launcher. The host places Strip above the content.
// pr is the shown project's state,
// nil when the conversation has none; keys writes the launcher's shortcuts.
func View(c *ui.Context, s *State, pr *Project, keys Shortcut) {
	s.BindProject(pr)
	s.confirmClose(c)
	if pr != nil {
		ui.Show(func() bool { s.updates.read(); return len(s.Tabs) > 0 }, func() { pr.ActionDialog(c) })
	}
	type body struct {
		tab        Tab
		empty, own bool
		module     *ModuleTab
	}
	ui.DynamicOn(func() body {
		s.updates.read()
		if pr != nil {
			pr.updates.read()
		}
		s.syncMounted(pr)
		t := s.Active
		mt := s.moduleTabs[t]
		// The file tree belongs to the resource, not the selected document.
		if r, ok := s.resource(Files); t.Kind == Files && mt == nil && ok && r.Render != nil {
			t.ID = ""
		}
		return body{t, len(s.Tabs) == 0, s.owns(t), mt}
	}, func(view body) {
		if view.empty {
			launcher(c, s, keys)
			return
		}
		t, host := s.Active, view.tab
		ui.Column().Key(host).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			if mt := s.moduleTabs[t]; mt != nil {
				if mt.Render != nil {
					mt.Render(c)
				}
				return
			}
			if resource, exists := s.resource(t.Kind); exists && resource.Render != nil {
				resource.Render(c, s, t)
				return
			}
			switch t.Kind {
			case Files:
				pr.fileView(c, t.ID, s.owns(t), nil, nil, nil)
			case Changes:
				RenderProjectResource(c, s, t)
			case History:
				ui.DynamicOn(func() int {
					s.updates.read()
					if s.Actions != nil && s.Actions.Loading != nil && s.Actions.Loading(History) {
						return -1
					}
					if len(s.Data.Checkpoints) > 0 {
						return 1
					}
					return 0
				}, func(int) { s.history(c) })
			case Documents:
				type document struct {
					path, text    string
					loading, live bool
				}
				ui.DynamicOn(func() document {
					s.updates.read()
					for _, d := range s.Data.Documents {
						if d.ID == t.ID {
							return document{path: d.Path, text: d.Text, live: s.Live && s.documentView != nil}
						}
					}
					return document{loading: s.Actions != nil && s.Actions.Loading != nil && s.Actions.Loading(Documents)}
				}, func(document) { s.document(c, t.ID) })
			case Artifact:
				ui.DynamicOn(func() conversation.File { s.updates.read(); return s.artifacts[t.ID] }, func(conversation.File) { s.artifact(c, t.ID) })
			case Subagent:
				if s.Child == nil {
					empty(c, icons.Bot, "chat_child_unavailable")
					return
				}
				s.Child(c, t.ID)
			}
		})
	})
}

// look is a tab's icon and title.
func (s *State) look(c *ui.Context, t Tab) (*ui.SVG, string) {
	if mt := s.moduleTabs[t]; mt != nil {
		icon := mt.Icon
		if icon == nil {
			icon = icons.FileText
		}
		title := mt.Title
		if mt.TitleFunc != nil {
			if live := strings.TrimSpace(mt.TitleFunc()); live != "" {
				title = live
			}
		}
		return icon, title
	}
	switch t.Kind {
	case Artifact:
		if f, ok := s.artifacts[t.ID]; ok {
			return conversation.FileIcon(f), f.Name()
		}
	case Subagent:
		title := s.children[t.ID]
		if title == "" {
			title = i18n.T(c, "chat_child")
		}
		return icons.Bot, title
	case Files, Changes:
		if t.ID != "" {
			icon, label := itemLook(c, t.Kind, t.ID)
			if pr := s.projectOf(t); pr != nil {
				if t.Kind == Files {
					label = pr.fileTabLabel(t.ID, label)
				} else {
					label = pr.gitDocumentLabel(t.ID, label)
				}
			}
			return icon, label
		}
	case Documents:
		for _, d := range s.Data.Documents {
			if d.ID == t.ID {
				return icons.FileText, d.Title
			}
		}
	}
	r, found := s.resource(t.Kind)
	if !found {
		r = ResourceOf(t.Kind)
		return r.Icon, i18n.T(c, r.Label)
	}
	if r.Title != nil {
		if title := r.Title(s, t); title != "" {
			return r.Icon, title
		}
	}
	return r.Icon, i18n.T(c, r.Label)
}

func (s *State) busy(t Tab) bool {
	if mt := s.moduleTabs[t]; mt != nil {
		if mt.BusyFunc != nil {
			return mt.BusyFunc()
		}
		return mt.Busy
	}
	resource, ok := s.resource(t.Kind)
	return ok && resource.Busy != nil && resource.Busy(s, t)
}

func (s *State) tabMenu(c *ui.Context, t Tab) func(*ui.Menu) {
	resource, ok := s.resource(t.Kind)
	if !ok || resource.TabMenu == nil {
		return nil
	}
	return func(m *ui.Menu) {
		if current, ok := s.resource(t.Kind); ok && current.TabMenu != nil && slices.Contains(s.Tabs, t) {
			current.TabMenu(c, m, s, t)
		}
	}
}

// Title is a tab's title, as its tab shows it.
func (s *State) Title(c *ui.Context, t Tab) string {
	_, label := s.look(c, t)
	return label
}

// itemLook is a file or diff tab's icon and title: the file's name, or
// All changes.
func itemLook(c *ui.Context, k Kind, path string) (*ui.SVG, string) {
	icon := icons.File
	if k == Changes {
		icon = icons.Network
		if path == allChanges {
			return icon, i18n.T(c, "git_all_changes")
		}
	}
	return icon, path[strings.LastIndex(path, "/")+1:]
}

// DocumentTabs draws the project's open file or diff tabs.
func (pr *Project) DocumentTabs(c *ui.Context, k Kind) {
	type documentTab struct {
		path, label, closeLabel  string
		icon                     *ui.SVG
		active, passing, divider bool
	}
	tabs := ui.NewMemoFunc(func() []documentTab {
		pr.updates.read()
		items := pr.items(k)
		rows := make([]documentTab, 0, len(items))
		closeLabel := i18n.T(c, "close")
		for i, path := range items {
			icon, label := itemLook(c, k, path)
			if k == Files {
				label = pr.fileTabLabel(path, label)
			}
			if k == Changes {
				label = pr.gitDocumentLabel(path, label)
			}
			rows = append(rows, documentTab{path, label, closeLabel, icon, path == pr.shown(k), pr.passes(k, path), i > 0})
		}
		return rows
	}, slices.Equal[[]documentTab])
	ui.Show(func() bool { return len(tabs.Get()) > 0 }, func() {
		kit.StripDivider(c, "documents")
		ui.Row().Key("tabs").Style(style.Overflow(style.ScrollX), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(kit.StripTabHeight)).Scrollbars(false).Children(func() {
			ui.Row().Style(style.Gap(kit.StripGap), style.Align(style.Center)).Children(func() {
				ui.For(tabs, func(row documentTab) string { return row.path }, func(row documentTab) {
					path := row.path
					if row.divider {
						kit.StripDivider(c, "divider-"+path)
					}
					tab(c, path, tabLook{icon: row.icon, label: row.label, closeLabel: row.closeLabel, active: row.active, passing: row.passing},
						func() { pr.show(k, path); pr.Refresh() }, func() { pr.close(k, path); pr.Refresh() },
						func() { pr.keep(k, path); pr.Refresh() }, func() { pr.release(k, path); pr.Refresh() })
				})
			})
		})
	})
}

// tabLook is how a strip's tab shows: its icon and title, its tip, and
// whether it is the active one, busy, or only passing.
type tabLook struct {
	icon                   *ui.SVG
	label, tip, closeLabel string
	active, busy, passing  bool
	ownerDot               bool
	ownerFocused           bool
	menu                   func(*ui.Menu)
}

// tab is a strip's tab: 28 DIPs up to 180 wide, the icon and the title, the
// active one in tab_active, its close button showing on hover. It works as
// the title band's tabs do: a passing tab is in italics until a double
// click keeps it, and its system menu keeps or stops keeping it and closes
// it. keep and release are nil for a tab that is always kept. show and
// close run after the build, as MyGo runs OnClick: they act themselves, as
// nothing set by them is read in the pass that built the tab.
func tab(c *ui.Context, key any, l tabLook, show, close, keep, release func()) {
	b, hovered := kit.StripTab(c, key, l.label, l.active, tabMax)
	// A tab names its item short; the tip is the whole, a file's path.
	if l.tip != "" && l.tip != l.label {
		kit.Tooltip(c, b, l.tip)
	}
	if l.passing {
		b.Style(style.Italic(true))
		if keep != nil {
			b.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
					keep()
				}
			})
		}
	}
	b.ContextMenu(func(m *ui.Menu) {
		if keep != nil {
			if !l.passing {
				m.Item(i18n.T(c, "workspace_tab_release")).OnClick(release)
			} else {
				m.Item(i18n.T(c, "workspace_tab_keep")).OnClick(keep)
			}
			m.Separator()
		}
		if l.menu != nil {
			l.menu(m)
		}
		m.Item(i18n.T(c, "close")).OnClick(close)
	})
	if l.ownerDot && !l.busy {
		dotColor := func() style.Color {
			p := theme.Of(c)
			if l.ownerFocused {
				return p.Primary
			}
			return p.MutedForeground.Alpha(0.45)
		}
		status := func() {
			ui.Box().Key("owner-dot").Style(style.Size(6, 6), style.Radius(3), style.Background(dotColor), style.Shrink(0))
		}
		kit.StripTabBodyWith(c, b, l.icon, status, l.label, hovered, l.closeLabel, close).OnClick(show)
		return
	}
	kit.StripTabBody(c, b, l.icon, l.label, l.active, hovered, l.busy, l.closeLabel, close).OnClick(show)
}

// view is the Files or Git component in a panel tab for the item path,
// or the project prompt when there is no project. The side list's choice
// calls open. The host that owns the scrolling keeps it in the project;
// while a page and closing panel both show a resource, the page owns it,
// as MyGo binds a ScrollState to one container per build.
func (pr *Project) view(c *ui.Context, k Kind, path string, own bool, open, reveal func(path string)) {
	if k == Files {
		pr.fileView(c, path, own, nil, nil, nil)
		return
	}
	if pr == nil {
		resourceProjectPrompt(c, k)
		return
	}
	box := ui.Column().Key("git").Style(style.Grow(1), style.MinHeight(0))
	pr.GitKeys(c, box)
	box.Children(func() {
		pair(c, "changes", &pr.Git.side, gitLeast, false,
			func(narrow, _ bool) { pr.gitDiff(c, path, narrow) },
			func(stacked bool) { pr.GitRepository(c, own, stacked, open, reveal) })
	})
	pr.GitDialogs(c)
}

func resourceProjectPrompt(c *ui.Context, kind Kind) {
	empty(c, ResourceOf(kind).Icon, "resource_project_empty")
}

func (pr *Project) fileView(c *ui.Context, path string, own bool, open func(string), closeFile func(), tree func(*Project, *ui.Context, bool, func(string))) {
	switch {
	case pr == nil:
		resourceProjectPrompt(c, Files)
	case tree == nil:
		ui.Column().Key("file-document").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch), style.Overflow(style.Clip)).Children(func() {
			pr.FileEditor(c, path, own)
		})
	default:
		pair(c, "files", &pr.Files.side, filesLeast, path == "",
			func(_, stacked bool) {
				ui.Column().Key(path).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
					if stacked {
						fileCard(c, closeFile, func() { pr.fileEditor(c, path, own, true) })
						return
					}
					pr.FileEditor(c, path, own)
				})
			}, func(bool) { tree(pr, c, own, open) })
	}
}

// FileEditor shows a file using the project's shared editor state.
func (pr *Project) FileEditor(c *ui.Context, path string, own bool) {
	pr.fileEditor(c, path, own, false)
}

func (pr *Project) fileEditor(c *ui.Context, path string, own, stacked bool) {
	ui.DynamicOn(func() *fileDocumentPreview {
		pr.updates.read()
		if item := pr.Files.items[path]; item != nil {
			return item.preview
		}
		return nil
	}, func(preview *fileDocumentPreview) {
		if preview != nil {
			preview.draw(c, &preview.view, stacked)
			return
		}
		if path != "" {
			// Reopening cached content can synchronously publish editor state.
			mounted := true
			ui.OnCleanup(func() { mounted = false })
			c.Post(func() {
				if mounted {
					pr.readFile(path)
				}
			})
		}
		if stacked && pr.Actions != nil {
			pr.renderFileEditor(c, path, own, true, nil, nil)
			return
		}
		pr.filePreview(c, path, own)
	})
}

// GitDiff renders the selected diff in the available document width.
func (pr *Project) GitDiff(c *ui.Context, path string, width float32) {
	pr.gitDiff(c, path, width < diffSplitMin)
}

func (pr *Project) gitDiff(c *ui.Context, path string, narrow bool) {
	if path != "" && !pr.gitDocumentKnown(path) {
		pr.readDiff(path, pr.Git.scope)
	}
	type revision struct {
		diffScope             string
		document              *gitDocument
		change                *preview.FileChange
		first                 *preview.Hunk
		count, added, removed int
		scope                 string
		binary, partial       bool
		size                  uint64
	}
	ui.DynamicOn(func() revision {
		pr.updates.read()
		r := revision{document: pr.Git.documents[path], scope: pr.Git.scope}
		if r.document != nil {
			return r
		}
		for i := range pr.Data.Changes {
			ch := &pr.Data.Changes[i]
			if ch.Path != path {
				continue
			}
			r.change = ch
			r.count, r.added, r.removed = len(ch.Hunks), ch.Added, ch.Removed
			if r.count > 0 {
				r.first = &ch.Hunks[0]
			}
			r.binary, r.partial, r.size = ch.Diff.Binary, ch.Diff.Partial, ch.Diff.Size
			r.diffScope = ch.Diff.Scope
			break
		}
		return r
	}, func(revision) { pr.diff(c, path, narrow) })
}

// scroll is the project's ScrollState s for the host that owns it, nil
// for the other.
func scroll(s *ui.ScrollState, own bool) *ui.ScrollState {
	if !own {
		return nil
	}
	return s
}

// Strip builds the panel's tabs above its content. Each open item is a
// 28 DIP tab up to 180 wide with its icon and
// title, the active one in tab_active, a close button showing on hover; they
// scroll sideways, and past four tabs a chevron lists them all. "+" opens
// another resource or document. The tabs take only their own width, so the
// row's gap before the chevron and "+" stays the host's. "+" lists what the
// launcher lists, with the same shortcuts. Without a tab it builds nothing:
// the launcher lists the resources.
func Strip(c *ui.Context, s *State, pr *Project, keys Shortcut) {
	s.BindProject(pr)
	type stripItem struct {
		t                                                      Tab
		icon                                                   *ui.SVG
		label, tip, closeLabel                                 string
		active, busy, passing, ownerDot, ownerFocused, divider bool
	}
	items := func() []stripItem {
		s.updates.read()
		if pr != nil {
			pr.updates.read()
		}
		s.syncMounted(pr)
		rows := make([]stripItem, 0, len(s.Tabs))
		closeLabel := i18n.T(c, "close")
		for i, t := range s.Tabs {
			icon, label := s.look(c, t)
			tip := ""
			if f, ok := s.artifacts[t.ID]; ok && t.Kind == Artifact {
				tip = f.Path
			}
			var ownerDot, ownerFocused bool
			if s.TabOwner != nil {
				if ownerLabel, focused := s.TabOwner(c, t); ownerLabel != "" {
					ownerDot, ownerFocused = true, focused
					if tip != "" {
						tip = tip + "\n" + ownerLabel
					} else {
						tip = label + "\n" + ownerLabel
					}
				}
			}
			rows = append(rows, stripItem{t, icon, label, tip, closeLabel, t == s.Active, s.busy(t), s.passes(t), ownerDot, ownerFocused, i > 0})
		}
		return rows
	}
	tabs := ui.NewMemoFunc(items, slices.Equal[[]stripItem])
	ui.Show(func() bool { return len(tabs.Get()) > 0 }, func() {
		ui.Row().Key("tabs").Style(style.Overflow(style.ScrollX), style.Shrink(1), style.MinWidth(0)).Scrollbars(false).Children(func() {
			ui.Row().Style(style.Gap(kit.StripGap), style.Height(barHeight), style.Align(style.Center)).Children(func() {
				ui.For(tabs, func(row stripItem) Tab { return row.t }, func(row stripItem) {
					t := row.t
					if row.divider {
						kit.StripDivider(c, "divider-"+t.Owner+"/"+string(t.Kind)+t.ID)
					}
					keep, release := s.keeper(t)
					tab(c, t, tabLook{icon: row.icon, label: row.label, closeLabel: row.closeLabel, tip: row.tip, active: row.active, busy: row.busy, passing: row.passing, ownerDot: row.ownerDot, ownerFocused: row.ownerFocused, menu: s.tabMenu(c, t)},
						func() {
							s.Show(t)
							if s.Focus != nil {
								s.Focus(c)
							}
						}, func() {
							// Return focus to the panel so ⌘W closes the next tab.
							s.Close(t)
							if s.Focus != nil {
								s.Focus(c)
							}
						}, keep, release)
				})
			})
		})
		ui.Spacer()
		ui.Show(func() bool { return len(tabs.Get()) > Overflow }, func() {
			// Every tab with a check on the one shown.
			kit.MenuButton(c, "panel-tabs", func(b ui.Element) {
				panelMenuIcon(c, b, icons.ChevronDown, "navigation_tabs")
			}, func(m *kit.Menu) {
				for _, t := range s.Tabs {
					_, label := s.look(c, t)
					item := m.Item(label).Checked(t == s.Active)
					if s.TabOwner != nil {
						if ownerLabel, _ := s.TabOwner(c, t); ownerLabel != "" {
							item.Description(ownerLabel)
						}
					}
					if item.Chosen() {
						s.Show(t)
						if s.Focus != nil {
							s.Focus(c)
						}
					}
				}
			})
		})
		// Registrations are replaced even when there are no actions. Only a
		// populated slot needs the tab identity and its current callback owner.
		type header struct {
			tab    Tab
			module *ModuleTab
		}
		actions := ui.NewMemo(func() header {
			s.updates.read()
			t := s.Active
			if mt := s.moduleTabs[t]; mt != nil && mt.HeaderActions != nil {
				return header{t, mt}
			}
			return header{}
		})
		ui.Dynamic(func() {
			if mt := actions.Get().module; mt != nil {
				mt.HeaderActions(c)
			}
		})
		ui.Show(func() bool {
			s.updates.read()
			return slices.ContainsFunc(s.ResourceList(), func(r Resource) bool { return s.Offers(r.Kind) })
		}, func() {
			kit.MenuButton(c, "panel-add", func(b ui.Element) {
				panelMenuIcon(c, b, icons.Plus, "details")
			}, func(m *kit.Menu) {
				for _, r := range s.ResourceList() {
					if !s.lists(r.Kind) {
						continue
					}
					it := m.Item(i18n.T(c, r.Label)).Icon(r.Icon).Checked(r.Kind == s.Active.Kind && r.New == nil)
					if mods, key := s.Shortcut(r); key != 0 && keys != nil {
						it.Shortcut(keys(mods, key))
					}
					if it.Chosen() {
						if r.New != nil {
							s.New(r.Kind)
						} else {
							s.Open(r.Kind)
						}
						if s.Focus != nil {
							s.Focus(c)
						}
					}
				}
			}, kit.MenuOptions{CheckRight: true})
		})
	})
}

// A translation change updates the tooltip without replacing an open menu.
func panelMenuIcon(c *ui.Context, b ui.Element, icon *ui.SVG, key string) {
	kit.IconLook(c, b, icon, "", "", 28, false)
	ui.Watch(func() string { return i18n.T(c, key) }, func(label, _ string) {
		b.Label(label)
		kit.Tooltip(c, b, label)
	})
}

// launcher lists the resources to open: full-width 40 DIP rows, the icon,
// the label and the shortcut, up to 440 wide and centered both ways.
func launcher(c *ui.Context, s *State, keys Shortcut) {
	type choice struct {
		kind            Kind
		icon            *ui.SVG
		label, shortcut string
	}
	items := ui.NewMemoFunc(func() []choice {
		s.updates.read()
		choices := make([]choice, 0, len(s.ResourceList()))
		for _, r := range s.ResourceList() {
			if !s.lists(r.Kind) {
				continue
			}
			item := choice{kind: r.Kind, icon: r.Icon, label: i18n.T(c, r.Label)}
			if mods, key := s.Shortcut(r); key != 0 && keys != nil {
				item.shortcut = keys(mods, key)
			}
			choices = append(choices, item)
		}
		return choices
	}, slices.Equal[[]choice])
	ui.Column().Key("launcher").Style(style.Grow(1), style.MinHeight(0), style.Justify(style.Center)).Children(func() {
		ui.Column().Key("launcher-rows").Style(style.Width(style.Fill), style.MaxWidth(440+2*24), style.Padding(24), style.Gap(8), style.AlignSelf(style.Center)).Children(func() {
			ui.For(items.Get, func(r choice) Kind { return r.kind }, func(r choice) {
				ui.Dynamic(func() {
					p := theme.Of(c)
					label := r.label
					b := ui.ButtonBase().Key(r.kind).Label(label).Style(style.Width(style.Fill), style.Height(40), style.PaddingX(12), style.Gap(10), style.Radius(p.Radius), style.Background(p.Secondary), style.TextColor(p.SecondaryForeground), style.Cursor(style.CursorPointer))
					b.Style(style.Hover(style.Background(p.SecondaryHover)))
					b.Children(func() {
						ui.Icon(r.icon).Style(style.FontSize(16))
						ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1))
						if r.shortcut != "" {
							kbd(c, r.shortcut)
						}
					}).OnClick(func() { s.Open(r.kind) })
				})
			})
		})
	})
}

// kbd is Kit's Kbd: a shortcut in a small outlined box.
func kbd(c *ui.Context, text string) {
	p := theme.Of(c)
	ui.Text(text).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Padding(1, 6), style.Radius(4), style.BorderWidth(1), style.BorderColor(p.Border), style.TextColor(p.MutedForeground))
}

// toolbar is a column's 40 DIP bar under the strip.
func toolbar(c *ui.Context, key string, children func()) {
	ui.Row().Key(key).Style(style.Height(barHeight), style.Shrink(0), style.Margin(0, 8), style.Gap(4), style.BorderWidth(0, 0, 1, 0), style.BorderColor(func() style.Color { return theme.Of(c).WorkspaceBorder() })).Children(children)
}

func separator(c *ui.Context) {
	ui.Box().Style(style.Width(1), style.Height(16), style.Margin(0, 4), style.Background(func() style.Color { return theme.Of(c).WorkspaceBorder() }))
}

// diffStatus is a diff's footer: the path, the change's +N −M, and at the
// far end the window's diff layout as one icon button (diffToggle). Every
// view of a diff ends with it, a document of several diffs once.
func diffStatus(c *ui.Context, path string, narrow bool, counts func(), system ...func()) {
	status(c, path, func() {
		counts()
		ui.DynamicOn(func() bool { return diffSplit(c, narrow) }, func(split bool) { diffToggle(c, narrow, split) })
	}, system...)
}

// diffSplit reports whether the host's diffs show side by side: the
// window's choice, where the document has the width for two columns.
func diffSplit(c *ui.Context, narrow bool) bool { return kit.DiffSplit(c).Get() && !narrow }

// diffToggle is the window's choice between a unified diff and a
// side-by-side one (kit.DiffSplit), named by what a press shows: the
// columns while unified, the rows while side by side. A document too
// narrow for two columns shows unified whatever the choice, which it
// leaves alone: the button is disabled and its tooltip says why.
func diffToggle(c *ui.Context, narrow, sideBySide bool) {
	split := kit.DiffSplit(c)
	icon, key := icons.DiffColumns, "git_diff_side_by_side"
	if sideBySide {
		icon, key = icons.DiffRows, "git_diff_inline"
	}
	label := func() string { return i18n.T(c, key) }
	tip := label
	if narrow {
		tip = func() string { return i18n.T(c, "git_diff_needs_width") }
	}
	b := kit.GhostLook(c, ui.ButtonBase().Key("diff-layout").Label(label), false).Style(style.Size(24, 24), style.Shrink(0)).Disabled(narrow)
	b.Style(style.Dynamic(func() style.Attr {
		p := theme.Of(c)
		return style.Of(style.TextColor(p.MutedForeground), style.Hover(style.TextColor(p.Foreground)))
	}))
	ui.Watch(tip, func(text, _ string) { kit.Tooltip(c, b, text) })
	b.Children(func() { ui.Icon(icon).Style(style.FontSize(15)) }).OnClick(func() { split.Set(!split.Peek()) })
}

// File and diff footers share a single inset, including the separator.
func fileFooter(c *ui.Context, divider bool) ui.Element {
	bar := ui.Row().Key("footer").Style(style.Height(footer), style.Shrink(0), style.MarginX(documentLayoutOf(c).inset), style.Gap(12), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
	if divider {
		bar.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(func() style.Color { return theme.Of(c).WorkspaceBorder() }))
	}
	return bar
}

func status(c *ui.Context, path string, after func(), system ...func()) {
	fileFooter(c, true).Children(func() {
		ui.Text(path).Style(style.FontSize(kit.CaptionFont), style.SingleLine(true), style.Grow(1), style.Shrink(1)).ContextMenu(func(m *ui.Menu) {
			m.Item(i18n.T(c, "files_copy_path")).OnClick(func() { c.WriteClipboard(path) })
			// The demo's files are on no disk for another app to open.
			if len(system) > 0 && system[0] != nil && !kit.Demo(c) {
				m.Item(i18n.T(c, "files_open_system")).OnClick(system[0])
			}
		})
		if after != nil {
			after()
		}
	})
}

func findFile(n *preview.FileNode, path string) *preview.FileNode {
	if n == nil {
		return nil
	}
	if n.Path == path {
		return n
	}
	for _, k := range n.Children {
		if f := findFile(k, path); f != nil {
			return f
		}
	}
	return nil
}

// filePreview is an open file, read-only, in its own view: the toolbar
// (Save, Undo and Redo disabled, Find, Document | Source for markdown),
// the text with line numbers, and the status bar.
func (pr *Project) filePreview(c *ui.Context, path string, own bool) {
	if pr.Actions != nil {
		pr.liveFileEditor(c, path, own)
		return
	}
	f := findFile(pr.Data.Files, path)
	if f == nil {
		empty(c, icons.File, "file_empty")
		return
	}
	v := pr.Files.item(path)

	md := strings.HasSuffix(f.Name, ".md")
	mode := ui.NewSignal(v.source)
	toolbar(c, "toolbar", func() {
		kit.IconButton(c, icons.Save, i18n.T(c, "files_save"), 28, false).Disabled(pr.Actions == nil || !v.dirty || !pr.fileWritable(v)).OnClick(func() {
			if pr.Actions != nil && pr.Actions.SaveFile != nil {
				text, _ := pr.FileDraft(path)
				pr.Actions.SaveFile(c, path, text)
			}
		})
		separator(c)
		kit.IconButton(c, icons.Undo, i18n.T(c, "files_undo"), 28, false).Disabled(!pr.fileWritable(v) || v.editor == nil || !v.editor.Buffer.CanUndo()).OnClick(func() {
			if pr.fileWritable(v) && v.editor != nil && v.editor.Buffer.Undo() {
				pr.FileChanged(path, v.editor.Buffer.String())
			}
		})
		kit.IconButton(c, icons.Redo, i18n.T(c, "files_redo"), 28, false).Disabled(!pr.fileWritable(v) || v.editor == nil || !v.editor.Buffer.CanRedo()).OnClick(func() {
			if pr.fileWritable(v) && v.editor != nil && v.editor.Buffer.Redo() {
				pr.FileChanged(path, v.editor.Buffer.String())
			}
		})
		separator(c)
		// The demo's read-only view has no editor to search in.
		kit.IconButton(c, icons.Search, i18n.T(c, "files_find"), 28, false).Disabled(func() bool { return v.editor == nil && kit.Demo(c) }).OnClick(func() {
			if v.editor != nil {
				v.editor.Find("")
			} else {
				notice(c)
			}
		})
		ui.Spacer()
		if md {
			kit.Segmented(c, "view", mode, []string{i18n.T(c, "content_document"), i18n.T(c, "content_source")}, kit.SegmentedProps{})
		}
	})
	ui.ScrollView().Key("text").TrackScroll(scroll(&v.text, own)).Style(style.Grow(1), style.Padding(12, 0)).Children(func() {
		ui.DynamicOn(mode.Get, func(next int) {
			v.source = next
			if md && v.source == 0 {
				text := f.Text

				ui.Column().Style(style.PaddingX(16)).Children(func() { kit.Markdown(c, text, kit.MarkdownProps{Variant: kit.MarkdownFile}) })
				return
			}
			text := f.Text
			options := kit.CodeOptions{Language: editor.LanguageFor(f.Path), Numbers: true}
			kit.Code(c, ui.Column().Key(f.Path), text, options)
		})
	})
	lang := "Go"
	switch {
	case md:
		lang = "Markdown"
	case strings.HasSuffix(f.Name, ".mod"):
		lang = "Go Module"
	}
	status(c, f.Path, func() {
		ui.Text(i18n.T(c, "files_cursor_position", "line", 1, "column", 1)).Style(style.FontSize(kit.BadgeFont), style.SingleLine(true))
		ui.Text("UTF-8").Style(style.FontSize(kit.BadgeFont), style.SingleLine(true))
		ui.Text(lang).Style(style.FontSize(kit.BadgeFont), style.SingleLine(true))
	})
}

func (pr *Project) diff(c *ui.Context, path string, narrow bool) {
	if pr.RenderCapturedDiff(c, path, narrow) {
		return
	}
	pr.RenderChangeDiff(c, path, narrow, nil)
}

func (pr *Project) RenderChangeDiff(c *ui.Context, path string, narrow bool, action func(*ui.Context, *preview.FileChange, int, string)) {
	var ch *preview.FileChange
	for i := range pr.Data.Changes {
		if pr.Data.Changes[i].Path == path {
			ch = &pr.Data.Changes[i]
		}
	}
	if ch == nil {
		empty(c, icons.Network, "git_diff_empty")
		return
	}
	metadata := ch.Diff
	muted := func() style.Color { return theme.Of(c).MutedForeground }
	counts := func() {
		ui.Textf("+%d", ch.Added).Style(style.FontSize(kit.BadgeFont), style.FontFeatures("tnum"), style.TextColor(func() style.Color { return theme.Of(c).Success }))
		ui.Textf("−%d", ch.Removed).Style(style.FontSize(kit.BadgeFont), style.FontFeatures("tnum"), style.TextColor(func() style.Color { return theme.Of(c).Danger }))
	}
	system := func() { pr.ApplyFileAction(c, FileAction{Kind: "files_open_system", Paths: []string{ch.Path}}) }
	if metadata.Scope == pr.Git.scope && metadata.Binary {
		// No diff shows, so the footer has no layout to choose.
		ui.Column().Key("binary").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Text(binaryDiff(c, metadata.Size)).Style(style.FontSize(kit.RowFont), style.Padding(12), style.TextColor(muted))
		})
		status(c, ch.Path, counts, system)
		return
	}
	box := ui.Column().Key(ch.Path).Style(style.Grow(1), style.MinHeight(0))
	old, new := gitDiffTexts(box, *ch)
	selected := -1
	options := kit.DiffOptions{Language: editor.LanguageFor(ch.Path), SplitWhen: func() bool { return diffSplit(c, narrow) },
		Actions: func(c *ui.Context, bar ui.Element, a *editor.DiffHunkActions) {
			selected = diffHunkIndex(*ch, a.Hunk)
			bar.Style(style.Direction(style.Horizontal), style.Gap(4))
			bar.Children(func() {
				editor.DefaultHunkActions(ui.Row().Key("hunk"), a)
				if state := pr.GitStatus(); pr.Actions != nil && (!state.Known || state.Kind == "directory") {
					return
				}
				stage := i18n.T(c, "hunks_stage")
				kit.Ghost(c, stage, false).Style(style.Height(20), style.PaddingX(8)).Children(func() {
					ui.Text(stage).Style(style.FontSize(kit.CaptionFont))
				}).OnClick(func() {
					if action != nil {
						action(c, ch, selected, "stage")
					} else {
						notice(c)
					}
				})
			})
		}}
	if action != nil {
		options.HunkChanged = func(_ int, keep bool) {
			operation := "reject"
			if keep {
				operation = "keep"
			}
			action(c, ch, selected, operation)
		}
	} else {
		options.Changed = func() { notice(c) }
	}
	kit.Diff(c, box, old, new, options)
	if metadata.Scope == pr.Git.scope && metadata.Partial {
		ui.Text(i18n.T(c, "git_diff_partial")).Style(style.FontSize(kit.CaptionFont), style.Padding(8, 12), style.TextColor(muted))
	}
	diffStatus(c, ch.Path, narrow, counts, system)
}

func diffHunkIndex(change preview.FileChange, native editor.DiffHunk) int {
	index := -1
	for i, hunk := range change.Hunks {
		cursor := 0
		if fields := strings.Fields(hunk.Header); len(fields) >= 3 {
			cursor, _ = strconv.Atoi(strings.SplitN(strings.TrimPrefix(fields[2], "+"), ",", 2)[0])
			cursor = max(0, cursor-1)
		}
		for _, line := range hunk.Lines {
			if line.Kind == preview.Added && line.New > native.NewStart && line.New <= native.NewEnd || line.Kind == preview.Removed && native.NewStart == native.NewEnd && cursor == native.NewStart {
				if index >= 0 && index != i {
					return -1
				}
				index = i
			}
			if line.Kind != preview.Removed {
				cursor = line.New
			}
		}
	}
	return index
}

// history is the turns' checkpoints, newest first: what each turn changed
// and Undo changes, which would restore the files.
func (s *State) history(c *ui.Context) {
	if len(s.Data.Checkpoints) == 0 {
		s.vacant(c, History, "panel_history_empty")
		return
	}
	ui.ScrollView().Key("checkpoints").Style(style.Grow(1), style.Padding(12), style.Gap(8)).Children(func() {
		ui.For(func() []preview.Checkpoint { s.updates.read(); return s.Data.Checkpoints }, func(cp preview.Checkpoint) string { return cp.ID }, func(cp preview.Checkpoint) {
			ui.DynamicOn(func() *theme.Palette { return theme.Of(c) }, func(p *theme.Palette) {
				kit.CardSurface(c, ui.Column().Key(cp.ID).Style(style.Padding(12), style.Gap(8), style.Radius(p.RadiusLg), style.BorderWidth(1), style.BorderColor(p.Border))).Children(func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						ui.Text(cp.Turn).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1))
						ui.Text(func() string {
							s.updates.read()
							if s.Live {
								return ago(c, cp.Time, c.Now())
							}
							return ago(c, cp.Time, preview.Now)
						}).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
					})
					ui.Column().Style(style.Gap(2)).Children(func() {
						for _, f := range cp.Files {
							ui.Text(f).Style(style.FontSize(kit.CaptionFont), style.Font("monospace"), style.SingleLine(true), style.TextColor(p.MutedForeground))
						}
					})
					ui.Row().Style(style.Gap(8)).Children(func() {
						ui.Textf("+%d", cp.Added).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.Success))
						ui.Textf("−%d", cp.Removed).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.Danger))
						ui.Spacer()
						undo := func() string { return i18n.T(c, "turn_changes_undo_all") }
						kit.GhostLook(c, ui.ButtonBase().Label(undo), false).Style(style.Height(28), style.PaddingX(8), style.Gap(6), style.BorderWidth(1), style.BorderColor(p.Border)).Children(func() {
							ui.Icon(icons.Restore).Style(style.FontSize(14))
							ui.Text(undo).Style(style.FontSize(kit.RowFont))
						}).OnClick(func() {
							defer s.updates.notify()
							if s.Actions != nil && s.Actions.Restore != nil {
								actions := s.Actions
								s.historyConfirm = confirm{open: true, target: cp.Turn, run: func(c *ui.Context) { actions.Restore(c, cp.ID) }}
							} else if s.Actions == nil && s.Demo {
								// The demo asks as the application does, then drops the
								// checkpoint from its memory.
								s.historyConfirm = confirm{open: true, target: cp.Turn, run: func(*ui.Context) {
									s.Data.Checkpoints = slices.DeleteFunc(s.Data.Checkpoints, func(x preview.Checkpoint) bool { return x.ID == cp.ID })
								}}
							} else {
								notice(c)
							}
						})
					})
				})
			})
		})
	})
	ui.Show(func() bool { s.updates.read(); return s.historyConfirm.open }, func() {
		q := s.historyConfirm
		open := ui.NewSignal(true)
		kit.Confirm(c, open, func() kit.Confirmation {
			title := i18n.T(c, "turn_changes_undo_all")
			return kit.Confirmation{Title: title, Message: i18n.T(c, "workspace_restore_confirm") + "\n" + q.target, Buttons: []string{i18n.T(c, "settings_cancel"), title}, Default: 1}
		}, func(index int) {
			s.historyConfirm.open = false
			if index == 1 && q.run != nil {
				q.run(c)
			}
			s.Refresh()
		})
	})
}

// ago is a checkpoint's age: just now, minutes, hours, days.
func ago(c *ui.Context, t, now time.Time) string { return i18n.Ago(c, t, now) }

// document is a session document's tab: the rendered document over its
// path.
func (s *State) document(c *ui.Context, id string) {
	if s.Actions != nil && s.Actions.ReadDocument != nil {
		s.Actions.ReadDocument(id)
	}
	for _, d := range s.Data.Documents {
		if d.ID != id {
			continue
		}
		if !s.liveDocument(c, d.ID) {
			ui.ScrollView().Key(d.ID).Style(style.Grow(1), style.Padding(16)).Children(func() { kit.Markdown(c, d.Text, kit.MarkdownProps{Variant: kit.MarkdownFile}) })
		}
		status(c, d.Path, nil)
		return
	}
	s.vacant(c, Documents, "panel_documents_empty")
}

// empty fills a tab that has nothing to show with the standard empty state:
// the icon and a short title, centered.
func empty(c *ui.Context, icon *ui.SVG, key string) {
	ui.DynamicOn(func() string { return i18n.T(c, key) }, func(title string) {
		kit.Result(c, kit.ResultProps{Icon: icon, Title: title}).Style(style.Grow(1), style.Justify(style.Center))
	})
}

// vacant fills a session resource's tab without content: a spinner while
// the session's are read, else the resource's empty state.
func (s *State) vacant(c *ui.Context, k Kind, key string) {
	if s.Actions != nil && s.Actions.Loading != nil && s.Actions.Loading(k) {
		ui.Column().Key("loading").Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() { kit.Loader(c, 20).Label(func() string { return i18n.T(c, ResourceOf(k).Label) }) })
		return
	}
	empty(c, ResourceOf(k).Icon, key)
}

// placeholder fills a resource that does not render in the preview: its
// icon and what it would do.
func placeholder(c *ui.Context, icon *ui.SVG, text string, fill func() style.Color) {
	muted := func() style.Color { return theme.Of(c).MutedForeground }
	ui.Column().Key("placeholder").Style(style.Grow(1), style.Background(fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).Children(func() {
		ui.Icon(icon).Style(style.FontSize(32), style.TextColor(muted))
		ui.Text(text).Style(style.FontSize(kit.RowFont), style.TextAlign(style.Center), style.TextColor(muted))
	})
}
