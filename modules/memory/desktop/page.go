package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func Page() settings.NativePage {
	return settings.NativePage{
		MaxWidth:   924,
		Section:    settings.Memory,
		Group:      "settings_group_ai",
		Icon:       icons.Brain,
		Order:      500,
		Render:     render,
		OpenEditor: openSettingsMemory,
	}
}

var (
	memoryViews   = []string{"active", "archived", "review"}
	memoryBudgets = []uint32{2, 4, 8, 16, 32, 64}
	memoryAges    = []uint32{30, 90, 180, 365}
)

func kindLabel(c *ui.Context, kind string) string {
	key := "memory_" + kind
	if label := i18n.T(c, key); label != "" && label != key {
		return label
	}
	if kind == "" {
		return ""
	}
	runes := []rune(kind)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

type pageState struct {
	generation     uint64
	editorOpen     bool
	editingID      string
	editingRev     uint64
	editingProject string
	editingBot     string
	originalBot    string
	loadFailed     bool
	title          string
	kind           string
	body           string
	archived       bool
	sources        []settings.MemoryMergeSource
	editorLoading  bool
	editorSaving   bool
	editorRetry    bool
	editorError    string
	deleteOpen     bool
	deleteTarget   settings.MemoryEntryItem
	deleteSaving   bool
	deleteRetry    bool
}

func (st *pageState) CloseDialogs() {
	// Release the old owner's text and invalidate its in-flight reads.
	*st = pageState{generation: st.generation + 1}
}

func memoryPageFor(m *settings.Model) *pageState {
	st, ok := m.MemoryPageState.(*pageState)
	if !ok {
		st = &pageState{}
		m.MemoryPageState = st
	}
	return st
}

func openSettingsMemory(m *settings.Model, kind, id string) bool {
	st := memoryPageFor(m)
	cfg, actions := &m.MemorySettings, m.MemoryActions
	if kind == "entry" && (id == "" || actions == nil || actions.LoadEntry == nil) {
		return false
	}
	if actions != nil && actions.ForgetPending != nil && !st.editorSaving && !st.deleteSaving {
		actions.ForgetPending()
	}
	switch kind {
	case "new":
		startMemoryDraft(st, cfg)
	case "entry":
		openMemoryEditor(st, settings.MemoryEntryItem{ID: id, Bot: cfg.Bot, Project: selectedProject(cfg)}, m.Live, actions, m.Refresh)
	case "catalog":
		st.CloseDialogs()
	default:
		return false
	}
	return true
}

func selectedProject(m *settings.MemorySettingsState) string {
	if !IsScopeRegistered("project") || m.Scope == "all" || m.Scope == "global" {
		return ""
	}
	return m.Scope
}

func startMemoryDraft(st *pageState, m *settings.MemorySettingsState) {
	st.CloseDialogs()
	st.editorOpen = true
	st.editingID, st.editingRev, st.originalBot = "", 0, ""
	st.editingProject, st.editingBot = selectedProject(m), ""
	if IsScopeRegistered("bot") && slices.ContainsFunc(m.Bots, func(bot settings.MemoryBotOption) bool { return bot.ID == m.Bot }) {
		st.editingBot = m.Bot
	}
	defaultKind := "user"
	if kinds := RegisteredKinds(); len(kinds) > 0 && !slices.Contains(kinds, defaultKind) {
		defaultKind = kinds[0]
	}
	st.title, st.body, st.kind = "", "", defaultKind
	st.archived = false
}

// Each control owns its signal for the lifetime of its mounted field. Only
// user edits flow back to the draft, never the initial value.
func draft[T comparable](value *T, change ...func()) *ui.Signal[T] {
	v := ui.NewSignal(*value)
	ui.Watch(v.Get, func(next, _ T) {
		if next == *value {
			return
		}
		*value = next
		for _, fn := range change {
			fn()
		}
	})
	return v
}

func render(c *ui.Context, s *settings.State) {
	st := memoryPageFor(s.Model)
	m := &s.MemorySettings
	observe := func() { settings.Title(c, s) }
	status := ui.NewMemo(func() string { observe(); return m.Status })
	ui.Dynamic(func() {
		if status := status.Get(); status != "" {
			kit.Result(c, kit.ResultProps{Title: i18n.T(c, status), Card: true})
			return
		}
		if m.View == "" {
			m.View = "active"
		}
		if m.Scope == "" {
			m.Scope = "all"
		}
		type preferences struct {
			draft                                      settings.MemoryConfig
			loaded, loading, connected, pending, retry bool
			configError                                string
		}
		config := settings.ObserveValue(s.Model, func() preferences {
			return preferences{m.Config.Draft, m.Loaded, !m.Loaded && m.Loading, m.Connected, m.Config.Pending, m.ConfigRetry, m.ConfigError}
		})
		ui.Dynamic(func() { config(); renderConfiguration(c, s, m) })
		renderToolbar(c, s, st, m)
		type catalogState struct{ loaded, empty, retry bool }
		catalog := settings.ObserveValue(s.Model, func() catalogState {
			return catalogState{m.Loaded, m.Loaded && len(m.Entries) == 0, !m.Loaded && !m.Loading && m.Error != ""}
		})
		ui.Dynamic(func() { catalog(); renderCatalog(c, s, st, m) })
		// Unrelated catalog updates must not replace an active text editor.
		type editorKey struct {
			generation uint64
			open       bool
		}
		editor := settings.ObserveValue(s.Model, func() editorKey { return editorKey{st.generation, st.editorOpen} })
		ui.Dynamic(func() {
			if editor().open {
				renderEditor(c, s, st, m)
			}
		})
		type deletion struct {
			target                         settings.MemoryEntryItem
			open, saving, retry, connected bool
		}
		remove := ui.NewMemo(func() deletion {
			observe()
			return deletion{st.deleteTarget, st.deleteOpen, st.deleteSaving, st.deleteRetry, m.Connected}
		})
		ui.Dynamic(func() {
			if remove.Get().open {
				renderDelete(c, s, st, m, s.MemoryActions)
			}
		})
	})
}

func renderConfiguration(c *ui.Context, s *settings.State, m *settings.MemorySettingsState) {
	t := func(key string) string { return i18n.T(c, key) }
	kit.Group(c, "memory_configuration", t("memory_configuration"), "", nil, func() {
		if !m.Loaded && m.Loading {
			kit.Card(c, func() {
				ui.Row().Style(style.Height(96), style.Align(style.Center), style.Justify(style.Center)).Children(func() { kit.Busy(c) })
			})
			return
		}
		cfg := &m.Config
		disabled := !m.Connected || !m.Loaded || cfg.Pending || m.ConfigRetry || m.ConfigError != ""
		saveConfig := func() {
			defer s.Refresh()
			if act := s.MemoryActions; s.Live && act != nil && act.SaveConfig != nil {
				act.SaveConfig()
			} else {
				cfg.Commit()
			}
		}
		grid := ui.Box().Key("preferences").Style(style.Width(style.Fill), style.Gap(16))
		grid.Style(style.Columns(func() style.TrackList {
			cols := 1
			if kit.CatalogWidth(c, grid) >= 780 {
				cols = 2
			}
			return style.Repeat(cols, style.Fr(1))
		})).Children(func() {
			kit.Card(c, func() {
				kit.Row(c, "enabled", t("memory_enabled"), "", func() {
					ui.Switch(draft(&cfg.Draft.Enabled, saveConfig), "").Key("switch").Label(t("memory_enabled")).Disabled(disabled)
				})
				kit.Row(c, "auto_write", t("memory_auto_write"), t("memory_auto_write_description"), func() {
					ui.Switch(draft(&cfg.Draft.AutoWrite, saveConfig), "").Key("switch").Label(t("memory_auto_write")).Disabled(disabled || !cfg.Draft.Enabled)
				})
			})
			kit.Card(c, func() {
				ageStr := strconv.FormatUint(uint64(max(cfg.Draft.ReviewAfterDays, 30)), 10)
				ageOpts := make([]kit.SelectOption, 0, len(memoryAges))
				for _, days := range memoryAges {
					val := strconv.FormatUint(uint64(days), 10)
					ageOpts = append(ageOpts, kit.SelectOption{Value: val, Label: val})
				}
				kit.Row(c, "review_age", t("memory_review_age"), "", func() {
					choice := ui.NewSignal(ageStr)
					el := kit.SelectField(c, "memory-review-age", choice, kit.SelectProps{
						Label:    t("memory_review_age"),
						Options:  ageOpts,
						Disabled: disabled,
					})
					el.Style(style.Width(116))
					ui.Watch(choice.Get, func(value, _ string) {
						if value == ageStr {
							return
						}
						ageStr = value
						if days, err := strconv.ParseUint(ageStr, 10, 32); err == nil {
							cfg.Draft.ReviewAfterDays = uint32(days)
							saveConfig()
						}
					})
				})
				budgetStr := strconv.FormatUint(uint64(max(cfg.Draft.ContextBytes/1024, 2)), 10)
				budgetOpts := make([]kit.SelectOption, 0, len(memoryBudgets))
				for _, kb := range memoryBudgets {
					val := strconv.FormatUint(uint64(kb), 10)
					budgetOpts = append(budgetOpts, kit.SelectOption{Value: val, Label: fmt.Sprintf("%d KiB", kb)})
				}
				kit.Row(c, "budget", t("memory_context_budget"), t("memory_budget_description"), func() {
					choice := ui.NewSignal(budgetStr)
					el := kit.SelectField(c, "memory-budget", choice, kit.SelectProps{
						Label:    t("memory_context_budget"),
						Options:  budgetOpts,
						Disabled: disabled,
					})
					el.Style(style.Width(116))
					ui.Watch(choice.Get, func(value, _ string) {
						if value == budgetStr {
							return
						}
						budgetStr = value
						if kb, err := strconv.ParseUint(budgetStr, 10, 32); err == nil {
							cfg.Draft.ContextBytes = uint32(kb) * 1024
							saveConfig()
						}
					})
				})
			})
		})
		if m.ConfigError != "" {
			ui.Row().Key("config-recovery").Style(style.Gap(8)).Children(func() {
				if m.ConfigError != "memory_settings_conflict" {
					kit.SecondaryBusy(c, t("memory_retry"), cfg.Pending).Key("retry").Disabled(!m.Connected).OnClick(func() {
						saveConfig()
					})
				}
				kit.Secondary(c, t("memory_settings_reload")).Key("reload").Disabled(cfg.Pending).OnClick(func() {
					defer s.Refresh()
					if act := s.MemoryActions; act != nil && act.ReloadConfig != nil {
						act.ReloadConfig()
					} else {
						cfg.Draft = cfg.Saved
						m.ConfigError = ""
					}
				})
			})
		}
	})
}

func renderToolbar(c *ui.Context, s *settings.State, st *pageState, m *settings.MemorySettingsState) {
	// The toolbar outlives individual page bindings. Resolve the target on input.
	refresh := func() {
		if a := s.MemoryActions; a != nil && a.Refresh != nil {
			a.Refresh()
		}
	}
	t := func(key string) string { return i18n.T(c, key) }
	busy := func() bool {
		settings.Title(c, s)
		return !m.Connected || m.Loading || st.editorSaving || st.deleteSaving
	}
	viewIdx := max(slices.Index(memoryViews, m.View), 0)
	labels := []string{t("memory_active"), t("memory_archived"), t("memory_review")}

	// Two fixed rows: views and the create action, then the filters with
	// the search taking the remaining width, so no control wraps alone.
	ui.Column().Key("memory-toolbar").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		ui.Row().Key("head").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			chosen := ui.NewSignal(viewIdx)
			kit.Segmented(c, "memory-views", chosen, labels, kit.SegmentedProps{}).Label(t("settings_memory"))
			ui.Watch(chosen.Get, func(value, _ int) {
				if value == viewIdx {
					return
				}
				viewIdx = value
				m.View = memoryViews[viewIdx]
				refresh()
			})
			ui.Box().Key("gap").Style(style.Grow(1))
			create := kit.Primary(c, t("memory_create"), false).Disabled(busy).Key("memory-create").Style(style.Size(32, 32), style.PaddingX(0))
			kit.Tooltip(c, create, t("memory_create"))
			create.Children(func() { ui.Icon(icons.Plus).Style(style.FontSize(18)) }).
				OnClick(func() {
					if act := s.MemoryActions; act != nil && act.ForgetPending != nil {
						act.ForgetPending()
					}
					startMemoryDraft(st, m)
					s.Refresh()
				})
		})
		ui.Row().Key("filters").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			query := ui.NewSignal(m.Query)
			ui.Watch(func() string { settings.Title(c, s); return m.Query }, func(v, _ string) { query.Set(v) })
			ui.SearchField(query).OnChange(func() {
				m.Query = query.Peek()
				refresh()
			}).Placeholder(t("memory_search")).Key("memory-search").Label(t("memory_search")).Style(style.Grow(1), style.Shrink(1), style.MinWidth(120))
			projectVisible := settings.ObserveValue(s.Model, func() bool { return IsScopeRegistered("project") })
			ui.Dynamic(func() {
				if !projectVisible() {
					return
				}
				projects := settings.ObserveRowsBy(s.Model, func() []settings.MemoryProjectOption { return m.Projects },
					func(p settings.MemoryProjectOption) kit.SelectOption {
						return kit.SelectOption{Value: p.ID, Label: p.Name}
					})
				ownerMenu(c, s, "memory-scope", &m.Scope, kit.SelectProps{
					Label: t("memory_scope"), Placeholder: t("memory_all"),
					Options: []kit.SelectOption{{Value: "all", Label: t("memory_all")}, {Value: "global", Label: t("memory_global")}},
				}, projects, refresh).Style(style.Width(180), style.Shrink(0))
			})
			botVisible := settings.ObserveValue(s.Model, func() bool { return IsScopeRegistered("bot") })
			ui.Dynamic(func() {
				if !botVisible() {
					return
				}
				bots := settings.ObserveRowsBy(s.Model, func() []settings.MemoryBotOption { return m.Bots },
					func(b settings.MemoryBotOption) kit.SelectOption { return kit.SelectOption{Value: b.ID, Label: b.Name} })
				owners := settings.ObserveRowsBy(s.Model, func() []settings.MemoryEntryItem { return m.Entries }, func(e settings.MemoryEntryItem) string { return e.Bot })
				selected := settings.ObserveValue(s.Model, func() string { return m.Bot })
				// Several entries can refer to the same deleted Bot. Refresh
				// the menu only if its actual list of choices changed.
				options := ui.NewMemoFunc(func() []kit.SelectOption {
					bots()
					owners()
					return botOptions(c, m, selected(), "memory_all_bots")[1:]
				}, slices.Equal)
				ownerMenu(c, s, "memory-bot-filter", &m.Bot, kit.SelectProps{
					Label: t("memory_bot"), Options: []kit.SelectOption{{Label: t("memory_all_bots")}},
				}, options.Get, refresh).Style(style.Width(180), style.Shrink(0))
			})
		})
	})
}

// Owner data can arrive after a menu opens. Retain the field and the
// fixed options while only the project or Bot choices change.
func ownerMenu(c *ui.Context, s *settings.State, id string, value *string, props kit.SelectProps, choices func() []kit.SelectOption, refresh func()) ui.Element {
	choice := ui.NewSignal(*value)
	ui.Watch(func() string { settings.Title(c, s); return *value }, func(v, _ string) { choice.Set(v) })
	shown := ui.NewMemo(func() string {
		current := choice.Get()
		for _, option := range props.Options {
			if option.Value == current {
				return option.Label
			}
		}
		for _, option := range choices() {
			if option.Value == current {
				return option.Label
			}
		}
		return ""
	})
	rows := func(menu *kit.Menu, options []kit.SelectOption) {
		for _, option := range options {
			if menu.Item(option.Label).Checked(option.Value == choice.Peek()).Chosen() && option.Value != choice.Peek() {
				*value = option.Value
				choice.Set(option.Value)
				refresh()
			}
		}
	}
	return kit.MenuButton(c, id, func(b ui.Element) {
		kit.SelectTrigger(c, b.Label(props.Label).Disabled(props.Disabled), func() string {
			if label := shown.Get(); label != "" {
				return label
			}
			return props.Placeholder
		}, func() bool { return shown.Get() == "" }, func() bool { return kit.MenuOpen(c, id) })
	}, func(menu *kit.Menu) {
		rows(menu, props.Options)
		menu.DynamicTail(func(items *kit.Menu) { rows(items, choices()) })
	}, kit.MenuOptions{MaxHeight: 320, Match: true})
}

func botOptions(c *ui.Context, m *settings.MemorySettingsState, selected, emptyKey string) []kit.SelectOption {
	options := []kit.SelectOption{{Value: "", Label: i18n.T(c, emptyKey)}}
	known := map[string]bool{"": true}
	for _, bot := range m.Bots {
		options = append(options, kit.SelectOption{Value: bot.ID, Label: bot.Name})
		known[bot.ID] = true
	}
	addDeleted := func(id string) {
		if !known[id] {
			options = append(options, kit.SelectOption{Value: id, Label: i18n.T(c, "memory_deleted_bot") + " (" + id + ")"})
			known[id] = true
		}
	}
	addDeleted(selected)
	// Deleted Bots remain addressable in the catalog, but cannot acquire entries.
	if emptyKey == "memory_all_bots" {
		for _, entry := range m.Entries {
			addDeleted(entry.Bot)
		}
	}
	return options
}

func renderCatalog(c *ui.Context, s *settings.State, st *pageState, m *settings.MemorySettingsState) {
	t := func(key string) string { return i18n.T(c, key) }
	p := theme.Of(c)
	busy := settings.ObserveValue(s.Model, func() bool { return !m.Connected || m.Loading || st.editorSaving || st.deleteSaving })
	entries := settings.ObserveRows(s.Model, func() []settings.MemoryEntryItem { return m.Entries })
	projects := settings.ObserveRows(s.Model, func() []settings.MemoryProjectOption { return m.Projects })
	bots := settings.ObserveRows(s.Model, func() []settings.MemoryBotOption { return m.Bots })
	kit.Group(c, "memory_catalog", "", "", nil, func() {
		kit.Card(c, func() {
			if !m.Loaded {
				if m.Error != "" && !m.Loading {
					ui.Row().Style(style.Padding(16, 0)).Children(func() {
						kit.Secondary(c, t("memory_retry")).Key("retry").Disabled(busy).OnClick(func() {
							if act := s.MemoryActions; act != nil && act.Refresh != nil {
								act.Refresh()
							}
						})
					})
				} else {
					ui.Row().Style(style.Height(96), style.Align(style.Center), style.Justify(style.Center)).Children(func() { kit.Busy(c) })
				}
				return
			}
			if len(m.Entries) == 0 {
				kit.Result(c, kit.ResultProps{Icon: icons.Inbox, Title: t("memory_empty")})
				return
			}
			ui.For(entries, func(entry settings.MemoryEntryItem) string { return entry.ID }, func(entry settings.MemoryEntryItem) {
				project := ui.NewMemo(func() string {
					if entry.Project == "" {
						return t("memory_global")
					}
					for _, p := range projects() {
						if p.ID == entry.Project {
							return p.Name
						}
					}
					return t("memory_project_unavailable")
				})
				owner := ui.NewMemo(func() settings.MemoryBotOption {
					for _, b := range bots() {
						if b.ID == entry.Bot {
							return b
						}
					}
					return settings.MemoryBotOption{}
				})
				ui.Dynamic(func() {
					kit.Entry(c, entry.ID, func() {
						ui.Column().Style(style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
							ui.Text(entry.Title).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.SurfaceForeground))
							if entry.NeedsReview {
								reviewKey := "memory_needs_review"
								if entry.DuplicateOf != "" {
									reviewKey = "memory_possible_duplicate"
								}
								ui.Text(t(reviewKey)).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
							}
							ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
								ui.Text(kindLabel(c, entry.Kind)).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
								if entry.Project != "" || entry.Bot == "" {
									kit.Tag(c, project.Get())
								}
								if entry.Bot != "" {
									if bot := owner.Get(); bot.ID != "" {
										kit.RoleAvatar(c, bot.ID, bot.Avatar, 18)
										kit.Tag(c, bot.Name)
									} else {
										kit.Tag(c, t("memory_deleted_bot"))
									}
								}
							})
						})
					}, nil, func() {
						kit.Action(c, icons.Pencil, t("settings_edit"), false).Disabled(busy).Style(style.When(busy, style.Opacity(0.5))).Key("edit").OnClick(func() {
							act := s.MemoryActions
							if act != nil && act.ForgetPending != nil {
								act.ForgetPending()
							}
							openMemoryEditor(st, entry, s.Live, act, s.Refresh)
							s.Refresh()
						})
						kit.Action(c, icons.Trash, t("settings_delete"), false).Disabled(busy).Style(style.When(busy, style.Opacity(0.5))).Key("delete").OnClick(func() {
							act := s.MemoryActions
							if act != nil && act.ForgetPending != nil {
								act.ForgetPending()
							}
							st.CloseDialogs()
							st.deleteOpen = true
							st.deleteTarget = entry
							s.Refresh()
						})
					})
				})
			})
		})
	})
}

func openMemoryEditor(st *pageState, entry settings.MemoryEntryItem, live bool, act *settings.MemoryActions, refresh func()) {
	st.CloseDialogs()
	st.editorOpen = true
	st.editingID = entry.ID
	st.editingRev = entry.Revision
	st.editingProject = entry.Project
	st.editingBot, st.originalBot = entry.Bot, entry.Bot
	st.title = entry.Title
	st.kind = entry.Kind
	st.archived = entry.Archived
	st.body = ""
	if live && act != nil && act.LoadEntry != nil {
		st.editorLoading = true
		id := entry.ID
		gen := st.generation
		act.LoadEntry(id, func(loaded settings.MemoryEntryItem, body string, errKey string) {
			if st.generation != gen || !st.editorOpen || st.editingID != id {
				return
			}
			defer refresh()
			st.editorLoading = false
			if errKey == "" && (loaded.ID != id || entry.Bot != "" && loaded.Bot != entry.Bot || entry.Project != "" && loaded.Project != entry.Project) {
				errKey = "memory_conflict"
			}
			if errKey != "" {
				st.loadFailed = true
				st.editorError = errKey
				return
			}
			st.editingRev = loaded.Revision
			st.editingProject = loaded.Project
			st.editingBot, st.originalBot = loaded.Bot, loaded.Bot
			st.title = loaded.Title
			st.kind = loaded.Kind
			st.archived = loaded.Archived
			st.body = body
			st.editorError = ""
		})
	}
}

func renderEditor(c *ui.Context, s *settings.State, st *pageState, m *settings.MemorySettingsState) {
	t := func(key string) string { return i18n.T(c, key) }
	open := ui.NewSignal(st.editorOpen)
	dialogTitle := t("memory_create")
	if st.editingID != "" {
		dialogTitle = t("memory_editor")
	}

	kit.Dialog(c, open, func(dialog ui.Element) {
		dialog.Key("memory-editor-dialog").Style(style.Width(func() float32 { return settings.DialogWidth(c, 580+2*kit.DialogInset) })).Label(dialogTitle)
		type form struct {
			loading, saving, retry, failed, connected, merged bool
			kinds, scopes                                     string
		}
		mode := settings.ObserveValue(s.Model, func() form {
			return form{st.editorLoading, st.editorSaving, st.editorRetry, st.loadFailed, m.Connected, len(st.sources) > 0, strings.Join(RegisteredKinds(), "\x00"), strings.Join(RegisteredScopes(), "\x00")}
		})
		ui.Dynamic(func() { mode(); memoryEditorFields(c, s, st, m, dialogTitle) })
	})
	ui.Watch(open.Get, func(shown, _ bool) {
		if shown || !st.editorOpen {
			return
		}
		if st.editorSaving {
			open.Set(true)
			return
		}
		defer s.Refresh()

		if act := s.MemoryActions; st.editorRetry && act != nil && act.ForgetPending != nil {
			act.ForgetPending()
		}
		st.CloseDialogs()
	})
}

// DialogBase owns an untracked mount. Bind the translated fields within it
// and let each owner selector follow just its available choices.
func memoryEditorFields(c *ui.Context, s *settings.State, st *pageState, m *settings.MemorySettingsState, dialogTitle string) {
	t := func(key string) string { return i18n.T(c, key) }
	loadFailed := st.loadFailed
	locked := st.editorLoading || st.editorSaving || st.editorRetry || loadFailed

	kit.DialogHeader(c, dialogTitle)
	if st.editorLoading {
		ui.Row().Style(style.Height(120), style.Align(style.Center), style.Justify(style.Center)).Children(func() { kit.Busy(c) })
	} else {
		if loadFailed {
			kit.Alert(c, "editor-load-error", kit.Negative, t(st.editorError), nil)
		}
		kit.Field(c, "title", t("memory_title"), "", func() {
			value := ui.NewSignal(st.title)
			ui.TextInput(value).OnChange(func() { st.title = value.Peek() }).Placeholder(t("memory_title_hint")).Key("input").Label(t("memory_title")).Disabled(locked).Style(style.Width(style.Fill))
		})
		kinds := RegisteredKinds()
		if st.kind != "" && !slices.Contains(kinds, st.kind) {
			kinds = append(kinds, st.kind)
		}
		kindIdx := max(slices.Index(kinds, st.kind), 0)
		kindLabels := make([]string, len(kinds))
		for i, k := range kinds {
			kindLabels[i] = kindLabel(c, k)
		}
		kit.Field(c, "kind", t("memory_kind"), "", func() {
			chosen := ui.NewSignal(kindIdx)
			kit.Segmented(c, "kind-tabs", chosen, kindLabels, kit.SegmentedProps{Block: true, Disabled: locked}).Label(t("memory_kind"))
			ui.Watch(chosen.Get, func(value, _ int) {
				if value == kindIdx {
					return
				}
				kindIdx = value
				st.kind = kinds[kindIdx]
			})
		})
		ownerLocked := locked || len(st.sources) > 0
		if IsScopeRegistered("project") || st.editingProject != "" {
			projects := ui.NewMemoFunc(func() []kit.SelectOption {
				settings.Title(c, s)
				var options []kit.SelectOption
				for _, project := range m.Projects {
					options = append(options, kit.SelectOption{Value: project.ID, Label: project.Name})
				}
				if st.editingProject != "" && !slices.ContainsFunc(m.Projects, func(p settings.MemoryProjectOption) bool { return p.ID == st.editingProject }) {
					options = append(options, kit.SelectOption{Value: st.editingProject, Label: t("memory_project_unavailable")})
				}
				return options
			}, slices.Equal)
			kit.Field(c, "project", t("memory_project"), "", func() {
				ownerMenu(c, s, "memory-owner-project", &st.editingProject, kit.SelectProps{Label: t("memory_project"),
					Options: []kit.SelectOption{{Label: t("memory_no_project")}}, Disabled: ownerLocked}, projects.Get, s.Refresh).Style(style.Width(style.Fill))
			})
		}
		if IsScopeRegistered("bot") || st.editingBot != "" {
			bots := ui.NewMemoFunc(func() []kit.SelectOption {
				settings.Title(c, s)
				return botOptions(c, m, st.editingBot, "memory_no_bot")[1:]
			}, slices.Equal)
			kit.Field(c, "bot", t("memory_bot"), "", func() {
				ownerMenu(c, s, "memory-owner-bot", &st.editingBot, kit.SelectProps{Label: t("memory_bot"),
					Options: []kit.SelectOption{{Label: t("memory_no_bot")}}, Disabled: ownerLocked}, bots.Get, s.Refresh).Style(style.Width(style.Fill))
			})
		}
		kit.Field(c, "body", t("memory_body"), "", func() {
			value := ui.NewSignal(st.body)
			ui.TextArea(value).OnChange(func() { st.body = value.Peek() }).Placeholder(t("memory_body_hint")).Key("textarea").Label(t("memory_body")).Disabled(locked).Style(style.Width(style.Fill), style.MinHeight(140))
		})
		if st.editingRev > 0 {
			ui.Row().Key("archive-row").Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Switch(draft(&st.archived, s.Refresh), "").Key("switch").Label(t("memory_archived")).Disabled(locked || len(st.sources) > 0)
				ui.Text(t("memory_archived")).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).PopoverForeground }))
			})
			type candidate struct{ ID, Title string }
			candidates := ui.NewMemoFunc(func() []candidate {
				settings.Title(c, s)
				if st.archived {
					return nil
				}
				var items []candidate
				for _, cand := range m.AllActive {
					if !cand.Archived && cand.Project == st.editingProject && cand.Bot == st.editingBot && cand.ID != st.editingID {
						items = append(items, candidate{cand.ID, cand.Title})
					}
				}
				return items
			}, slices.Equal)
			mergeLabel := t("memory_merge_source")
			ui.Show(func() bool { return len(candidates.Get()) > 0 }, func() {
				kit.MenuButton(c, "memory-merge-source", func(b ui.Element) {
					kit.SecondaryLook(c, b.Label(mergeLabel).Disabled(locked || len(st.sources) > 0)).Children(func() {
						ui.Text(mergeLabel).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
						ui.Icon(icons.ChevronDown).Style(style.FontSize(12))
					})
				}, func(menu *kit.Menu) {
					menu.DynamicTail(func(menu *kit.Menu) {
						for _, cand := range candidates.Get() {
							if act := s.MemoryActions; menu.Item(cand.Title).Chosen() && act != nil && act.LoadEntry != nil {
								st.editorLoading = true
								gen := st.generation
								s.Refresh()
								act.LoadEntry(cand.ID, func(loaded settings.MemoryEntryItem, body string, errKey string) {
									if st.generation != gen || !st.editorOpen {
										return
									}
									defer s.Refresh()
									st.editorLoading = false
									if errKey != "" || loaded.Project != st.editingProject || loaded.Bot != st.editingBot || loaded.Archived {
										return
									}
									st.sources = []settings.MemoryMergeSource{{ID: loaded.ID, Revision: loaded.Revision}}
									if st.body != "" {
										st.body += "\n\n"
									}
									st.body += body
								})
							}
						}
					})
				}, kit.MenuOptions{MaxHeight: 280})
			})
			if len(st.sources) > 0 {
				ui.Text(t("memory_merge_description")).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
			}
		}
	}

	kit.DialogFooter(c, func() {
		kit.Secondary(c, t("settings_cancel")).Key("cancel").Disabled(st.editorSaving).OnClick(func() {
			defer s.Refresh()
			if act := s.MemoryActions; st.editorRetry && act != nil && act.ForgetPending != nil {
				act.ForgetPending()
			}
			st.CloseDialogs()
		})
		if loadFailed {
			kit.Secondary(c, t("memory_retry")).Key("reload").OnClick(func() {
				openMemoryEditor(st, settings.MemoryEntryItem{
					ID: st.editingID, Revision: st.editingRev, Project: st.editingProject, Bot: st.editingBot,
					Title: st.title, Kind: st.kind, Archived: st.archived,
				}, s.Live, s.MemoryActions, s.Refresh)
				s.Refresh()
			})
		}
		saveLabel := t("settings_save")
		if st.editorRetry {
			saveLabel = t("memory_retry")
		} else if len(st.sources) > 0 {
			saveLabel = t("memory_merge")
		}
		kit.PrimaryBusy(c, saveLabel, st.editorLoading || loadFailed || !m.Connected, st.editorSaving).Key("save").OnClick(func() {
			title := strings.TrimSpace(st.title)
			if !validMemoryInput(title, st.body) {
				kit.Toast(c, kit.Failed, t("memory_invalid"))
				return
			}
			draft := settings.MemorySaveDraft{
				ID:               st.editingID,
				ExpectedRevision: st.editingRev,
				Project:          st.editingProject,
				Bot:              st.editingBot,
				ClearBot:         st.originalBot != "" && st.editingBot == "",
				Title:            title,
				Kind:             st.kind,
				Body:             st.body,
				Archived:         st.archived,
				MergeSources:     slices.Clone(st.sources),
			}
			defer s.Refresh()
			act := s.MemoryActions
			if !s.Live || act == nil || act.SaveEntry == nil {
				st.CloseDialogs()
				return
			}
			st.editorSaving = true
			gen := st.generation
			act.SaveEntry(draft, func(ok bool, retry bool, errKey string) {
				if st.generation != gen {
					return
				}
				defer s.Refresh()
				st.editorSaving = false
				st.editorRetry = retry
				st.editorError = errKey
				if ok {
					st.CloseDialogs()
				}
			})
		})
	})
}

func renderDelete(c *ui.Context, s *settings.State, st *pageState, m *settings.MemorySettingsState, act *settings.MemoryActions) {
	t := func(key string) string { return i18n.T(c, key) }
	p := theme.Of(c)
	open := ui.NewSignal(st.deleteOpen)
	title := t("memory_delete")
	message, cancel, delLabel := t("memory_delete_confirm"), t("settings_cancel"), t("settings_delete")
	if st.deleteRetry {
		delLabel = t("memory_retry")
	}
	kit.Dialog(c, open, func(dialog ui.Element) {
		dialog.Key("memory-delete-dialog").Style(style.Width(func() float32 { return settings.DialogWidth(c, 420+2*kit.DialogInset) })).Label(title)
		kit.DialogHeader(c, title)
		ui.Text(st.deleteTarget.Title).Style(style.FontSize(kit.RowFont), style.TextColor(p.PopoverForeground))
		ui.Text(message).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		kit.DialogFooter(c, func() {
			kit.Secondary(c, cancel).Key("cancel").Disabled(st.deleteSaving).OnClick(func() {
				defer s.Refresh()
				if st.deleteRetry && act != nil && act.ForgetPending != nil {
					act.ForgetPending()
				}
				st.CloseDialogs()
			})
			kit.DangerBusy(c, delLabel, st.deleteSaving).Key("confirm").Disabled(!m.Connected).OnClick(func() {
				defer s.Refresh()
				if !s.Live || act == nil || act.DeleteEntry == nil {
					st.CloseDialogs()
					return
				}
				st.deleteSaving = true
				gen := st.generation
				act.DeleteEntry(st.deleteTarget.ID, st.deleteTarget.Revision, func(ok bool, retry bool, _ string) {
					if st.generation != gen {
						return
					}
					defer s.Refresh()
					st.deleteSaving = false
					st.deleteRetry = retry
					if ok {
						st.CloseDialogs()
					}
				})
			})
		})
	})
	ui.Watch(open.Get, func(shown, _ bool) {
		if shown || !st.deleteOpen {
			return
		}
		if st.deleteSaving {
			open.Set(true)
			return
		}
		defer s.Refresh()

		if st.deleteRetry && act != nil && act.ForgetPending != nil {
			act.ForgetPending()
		}
		st.CloseDialogs()
	})
}

func validMemoryInput(title, body string) bool {
	if title == "" || len(title) > 160 {
		return false
	}
	for _, r := range title {
		if unicode.Is(unicode.Cc, r) {
			return false
		}
	}
	return strings.TrimSpace(body) != "" && len(body) <= 8192 && !strings.ContainsRune(body, 0)
}
