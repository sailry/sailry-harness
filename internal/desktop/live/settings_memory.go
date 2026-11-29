package live

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type memorySettingsState struct {
	user             protocol.UserID
	bot              string
	observedRoles    []protocol.RoleProfile
	bots             []settings.MemoryBotOption
	loaded           bool
	loading          bool
	loadFailed       bool
	refreshQueued    bool
	generation       uint64
	observedRev      uint64
	observedProjects []protocol.Project
	view             string
	scope            string
	query            string
	config           settings.Stored[settings.MemoryConfig]
	configError      string
	configRetry      bool
	configRequest    *protocol.Request
	entries          []settings.MemoryEntryItem
	allActive        []settings.MemoryEntryItem
	projects         []settings.MemoryProjectOption
	loadError        string
	pendingRequest   *protocol.Request
	pendingOp        string
	pendingBusy      bool
}

// Personal catalogs, drafts and retry receipts belong to the authenticated
// user as well as the Node. Retired callbacks keep their own state pointer.
func (r *Runtime) memoryForOwner() *memorySettingsState {
	user := settingsTargetUser(r)
	if r.memorySettings == nil || r.memorySettings.user != user {
		r.memorySettings = &memorySettingsState{user: user}
	}
	return r.memorySettings
}

func memoryErrorKey(code protocol.ErrorCode) string {
	switch code {
	case protocol.ErrorCodeRevisionConflict, protocol.ErrorCodeNotFound:
		return "memory_conflict"
	case protocol.ErrorCodeOutcomeUnknown, protocol.ErrorCodeUnavailable:
		return "memory_unknown"
	case protocol.ErrorCodeInvalidRequest:
		return "memory_invalid"
	case protocol.ErrorCodeBusy:
		return "memory_capacity"
	case protocol.ErrorCodeConflict:
		return "memory_duplicate"
	default:
		return "memory_failed"
	}
}

func memoryUncertain(code protocol.ErrorCode) bool {
	return code == protocol.ErrorCodeOutcomeUnknown || code == protocol.ErrorCodeUnavailable
}

func (r *Runtime) BindMemorySettings() settings.WindowBinding {
	m := r.App.Settings
	return settings.WindowBinding{
		Blocked: func(status string) { m.MemorySettings = settings.MemorySettingsState{Status: status} },
		Mount: func(target settings.PageTarget) settings.PageBinding {
			owner := r.runtimeFor(target.Node)
			st := owner.memoryForOwner()
			st.loadFailed = false
			if st.view == "" {
				st.view = "active"
			}
			if st.scope == "" {
				st.scope = "all"
			}
			m.MemoryActions = &settings.MemoryActions{
				Refresh: func() {
					if target.Current() {
						st.view, st.scope, st.bot, st.query = m.MemorySettings.View, m.MemorySettings.Scope, m.MemorySettings.Bot, m.MemorySettings.Query
						owner.refreshMemoryCatalog()
					}
				},
				SaveConfig: func() {
					if target.Current() {
						st.config.Draft = m.MemorySettings.Config.Draft
						owner.saveMemoryConfig()
					}
				},
				ReloadConfig: func() {
					if target.Current() {
						st.config.Draft = st.config.Saved
						st.configError, st.configRetry, st.configRequest = "", false, nil
						owner.refreshMemoryCatalog()
					}
				},
				LoadEntry: func(id string, done func(settings.MemoryEntryItem, string, string)) {
					if target.Current() {
						owner.loadMemoryEntry(target, id, done)
					}
				},
				SaveEntry: func(draft settings.MemorySaveDraft, done func(bool, bool, string)) {
					if target.Current() {
						owner.saveMemoryEntry(draft, done)
					}
				},
				DeleteEntry: func(id string, revision uint64, done func(bool, bool, string)) {
					if target.Current() {
						owner.deleteMemoryEntry(id, revision, done)
					}
				},
				ForgetPending: func() {
					if target.Current() {
						st.pendingRequest, st.pendingOp = nil, ""
					}
				},
			}
			return settings.PageBinding{
				Follow:  owner.followMemorySettings,
				Recover: func() { st.loadFailed = false },
				Close: func() {
					if m.MemoryPageState != nil {
						m.MemoryPageState.CloseDialogs()
					}
					m.MemoryActions, m.MemorySettings = nil, settings.MemorySettingsState{}
					st.refreshQueued = false
					if !st.pendingBusy {
						st.pendingRequest, st.pendingOp = nil, ""
					}
				},
			}
		},
	}
}

func (r *Runtime) followMemorySettings() {
	m, st := r.App.Settings, r.memorySettings
	snap := r.snapshot()
	projectsChanged := !slices.EqualFunc(st.observedProjects, snap.Projects, func(a, b protocol.Project) bool { return a.ID == b.ID && a.Name == b.Name })
	if projectsChanged {
		st.observedProjects = snap.Projects
		st.projects = make([]settings.MemoryProjectOption, 0, len(snap.Projects))
		for _, p := range snap.Projects {
			st.projects = append(st.projects, settings.MemoryProjectOption{ID: p.ID.String(), Name: p.Name})
		}
	}
	if !slices.EqualFunc(st.observedRoles, snap.Roles, func(a, b protocol.RoleProfile) bool {
		return a.ID == b.ID && a.Revision == b.Revision && a.Name == b.Name && roleAvatar(a.Appearance) == roleAvatar(b.Appearance)
	}) {
		st.observedRoles = snap.Roles
		st.bots = make([]settings.MemoryBotOption, 0, len(snap.Roles))
		for _, role := range snap.Roles {
			st.bots = append(st.bots, settings.MemoryBotOption{ID: role.ID.String(), Name: role.Name, Avatar: roleAvatar(role.Appearance)})
		}
	}
	if ((!st.loaded && !st.loadFailed) || snap.MemoryRevision != st.observedRev || projectsChanged) && !st.loading {
		r.refreshMemoryCatalog()
	}

	m.MemorySettings = settings.MemorySettingsState{
		Config:      st.config,
		ConfigError: st.configError,
		ConfigRetry: st.configRetry,
		Loaded:      st.loaded,
		Loading:     st.loading,
		Connected:   true,
		Error:       st.loadError,
		View:        st.view,
		Scope:       st.scope,
		Query:       st.query,
		Projects:    st.projects,
		Bots:        st.bots,
		Bot:         st.bot,
		Entries:     st.entries,
		AllActive:   st.allActive,
	}
}

func (r *Runtime) refreshMemoryCatalog() {
	st := r.memorySettings
	page := r.currentSettingsPage(settings.Memory)
	if page == nil {
		return
	}
	if st.loading {
		st.refreshQueued = true
		return
	}
	st.loading = true
	st.loadFailed = false
	st.loadError = ""
	st.generation++
	gen := st.generation
	st.observedRev = r.snapshot().MemoryRevision
	view := st.view
	if view == "" {
		view = "active"
	}
	scope := st.scope
	if scope == "" {
		scope = "all"
	}
	bot, query := st.bot, st.query
	payload := protocol.CommandReadMemoryCatalogPayload{View: view, Query: query}
	if bot != "" {
		payload.Bot = &bot
	}
	switch scope {
	case "all":
	case "global":
		payload.GlobalOnly = true
	default:
		p := scope
		payload.Project = &p
	}
	// Merge candidates span every active entry, whatever the list shows.
	needAllActive := view != "active" || scope != "all" || bot != "" || strings.TrimSpace(query) != ""
	r.async(func() {
		out, err := r.controller.Do(page.target.Context, protocol.Command{Kind: "read_memory_catalog", Data: payload})
		var activeOut protocol.Output
		var activeErr error
		if err == nil && needAllActive {
			activeOut, activeErr = r.controller.Do(page.target.Context, protocol.Command{Kind: "read_memory_catalog", Data: protocol.CommandReadMemoryCatalogPayload{View: "active"}})
		}
		r.enqueue(func(c *ui.Context) {
			if st.generation != gen {
				return
			}
			st.loading = false
			if !page.target.Current() {
				st.loaded = false
				return
			}
			defer func() {
				if st.refreshQueued {
					st.refreshQueued = false
					r.refreshMemoryCatalog()
				}
			}()
			if bot != st.bot || query != st.query || scope != st.scope || view != st.view {
				return
			}
			if err != nil {
				st.loadFailed = true
				key := "memory_failed"
				if faultCode(err) == protocol.ErrorCodeInvalidRequest {
					key = "memory_search_too_long"
				}
				st.loadError = key
				kit.Toast(c, kit.Failed, i18n.T(c, key))
				return
			}
			cat, ok := detail[protocol.MemoryCatalog](out.Data)
			if !ok || out.Kind != "memory_catalog" {
				st.loadFailed = true
				st.loadError = "memory_failed"
				kit.Toast(c, kit.Failed, i18n.T(c, "memory_failed"))
				return
			}
			cfg := settings.MemoryConfig{
				Enabled:         cat.Settings.Enabled,
				AutoWrite:       cat.Settings.AutoWrite,
				ContextBytes:    cat.Settings.ContextBytes,
				ReviewAfterDays: cat.Settings.ReviewAfterDays,
			}
			if !st.loaded || (st.config.Draft == st.config.Saved && !st.config.Pending && !st.configRetry) {
				st.config.Draft = cfg
			}
			st.config.Saved = cfg
			st.config.Revision = cat.Settings.Revision
			st.loaded = true
			st.loadFailed = false
			st.entries = convertMemorySummaries(cat.Entries)
			st.entries = slices.DeleteFunc(st.entries, func(entry settings.MemoryEntryItem) bool {
				return bot != "" && entry.Bot != bot || scope == "global" && entry.Project != "" ||
					scope != "all" && scope != "global" && entry.Project != scope ||
					view == "active" && entry.Archived || view == "archived" && !entry.Archived
			})
			if !needAllActive {
				st.allActive = slices.Clone(st.entries)
			} else if activeErr == nil {
				if actCat, valid := detail[protocol.MemoryCatalog](activeOut.Data); valid && activeOut.Kind == "memory_catalog" {
					st.allActive = convertMemorySummaries(actCat.Entries)
				}
			}
		})
	})
}

func convertMemorySummaries(items []protocol.MemorySummary) []settings.MemoryEntryItem {
	out := make([]settings.MemoryEntryItem, 0, len(items))
	for _, item := range items {
		out = append(out, convertMemorySummary(item))
	}
	return out
}

func convertMemorySummary(item protocol.MemorySummary) settings.MemoryEntryItem {
	project := ""
	if item.Project != nil {
		project = *item.Project
	}
	bot := ""
	if item.Bot != nil {
		bot = *item.Bot
	}
	dup := ""
	if item.DuplicateOf != nil {
		dup = *item.DuplicateOf
	}
	return settings.MemoryEntryItem{
		ID:          item.ID,
		Project:     project,
		Bot:         bot,
		Title:       item.Title,
		Kind:        item.Kind,
		Archived:    item.Archived,
		Revision:    item.Revision,
		UpdatedAtMs: item.UpdatedAtMs,
		DuplicateOf: dup,
		NeedsReview: item.NeedsReview,
	}
}

func (r *Runtime) saveMemoryConfig() {
	st := r.memorySettings
	if st.config.Pending || !r.controller.Connected() {
		return
	}
	st.config.Pending = true
	st.configError = ""
	var req protocol.Request
	if st.configRequest != nil {
		req = *st.configRequest
	} else {
		req = r.controller.Prepare(protocol.Command{
			Kind: "save_memory_settings",
			Data: protocol.CommandSaveMemorySettingsPayload{
				ExpectedRevision: st.config.Revision,
				Enabled:          st.config.Draft.Enabled,
				AutoWrite:        st.config.Draft.AutoWrite,
				ContextBytes:     st.config.Draft.ContextBytes,
				ReviewAfterDays:  st.config.Draft.ReviewAfterDays,
			},
		})
		copied := req
		st.configRequest = &copied
	}
	r.async(func() {
		out, err := r.controller.Settle(r.ctx, req)
		r.enqueue(func(c *ui.Context) {
			st.config.Pending = false
			if r.memorySettings != st || settingsTargetUser(r) != st.user {
				return
			}
			if err != nil {
				code := faultCode(err)
				key := memoryErrorKey(code)
				if code == protocol.ErrorCodeRevisionConflict {
					key = "memory_settings_conflict"
				}
				st.configError = key
				if !client.Released(err) && memoryUncertain(code) {
					st.configRetry = true
				} else {
					st.configRetry = false
					st.configRequest = nil
					if client.Released(err) && code == protocol.ErrorCodeOutcomeUnknown {
						r.refreshMemoryCatalog()
					}
				}
				kit.Toast(c, kit.Failed, i18n.T(c, key))
				return
			}
			st.configRequest = nil
			st.configRetry = false
			st.configError = ""
			if saved, ok := detail[protocol.MemorySettings](out.Data); ok && out.Kind == "memory_settings" {
				cfg := settings.MemoryConfig{
					Enabled:         saved.Enabled,
					AutoWrite:       saved.AutoWrite,
					ContextBytes:    saved.ContextBytes,
					ReviewAfterDays: saved.ReviewAfterDays,
				}
				st.config.Saved = cfg
				st.config.Draft = cfg
				st.config.Revision = saved.Revision
			}
		})
	})
}

func (r *Runtime) loadMemoryEntry(target settings.PageTarget, id string, done func(entry settings.MemoryEntryItem, body string, errKey string)) {
	r.readPageCommand(target, protocol.Command{Kind: "read_memory_entry", Data: protocol.CommandReadMemoryEntryPayload{ID: id}}, func(c *ui.Context, out protocol.Output, err error) {
		if err != nil {
			key := memoryErrorKey(faultCode(err))
			kit.Toast(c, kit.Failed, i18n.T(c, key))
			done(settings.MemoryEntryItem{}, "", key)
			return
		}
		entry, ok := detail[protocol.MemoryEntry](out.Data)
		if !ok || out.Kind != "memory_entry" {
			kit.Toast(c, kit.Failed, i18n.T(c, "memory_failed"))
			done(settings.MemoryEntryItem{}, "", "memory_failed")
			return
		}
		done(convertMemorySummary(entry.Summary), entry.Body, "")
	})
}

func (r *Runtime) saveMemoryEntry(draft settings.MemorySaveDraft, done func(ok bool, retry bool, errKey string)) {
	st := r.memorySettings
	if st.pendingBusy || !r.controller.Connected() {
		done(false, false, "memory_failed")
		return
	}
	opKey := "save:" + draft.ID
	var req protocol.Request
	if st.pendingRequest != nil && st.pendingOp == opKey {
		req = *st.pendingRequest
	} else {
		payload := protocol.CommandSaveMemoryEntryPayload{
			ExpectedRevision: draft.ExpectedRevision,
			ClearBot:         draft.ClearBot,
			Title:            draft.Title,
			Kind:             draft.Kind,
			Body:             draft.Body,
			Archived:         draft.Archived,
		}
		if draft.ID != "" {
			id := draft.ID
			payload.ID = &id
		}
		if draft.Bot != "" {
			payload.Bot = &draft.Bot
		}
		if draft.Project != "" {
			proj := draft.Project
			payload.Project = &proj
		}
		if len(draft.MergeSources) > 0 {
			payload.MergeSources = make([]protocol.MemoryMergeSource, 0, len(draft.MergeSources))
			for _, src := range draft.MergeSources {
				payload.MergeSources = append(payload.MergeSources, protocol.MemoryMergeSource{ID: src.ID, Revision: src.Revision})
			}
		}
		req = r.controller.Prepare(protocol.Command{Kind: "save_memory_entry", Data: payload})
		copied := req
		st.pendingRequest = &copied
		st.pendingOp = opKey
	}
	st.pendingBusy = true
	r.async(func() {
		_, err := r.controller.Settle(r.ctx, req)
		r.enqueue(func(c *ui.Context) {
			st.pendingBusy = false
			if r.memorySettings != st || settingsTargetUser(r) != st.user {
				return
			}
			if err != nil {
				code := faultCode(err)
				key := memoryErrorKey(code)
				retry := !client.Released(err) && memoryUncertain(code)
				if !retry {
					st.pendingRequest = nil
					st.pendingOp = ""
					if client.Released(err) && code == protocol.ErrorCodeOutcomeUnknown {
						r.refreshMemoryCatalog()
					}
				}
				kit.Toast(c, kit.Failed, i18n.T(c, key))
				done(false, retry, key)
				return
			}
			st.pendingRequest = nil
			st.pendingOp = ""
			r.refreshMemoryCatalog()
			done(true, false, "")
		})
	})
}

func (r *Runtime) deleteMemoryEntry(id string, revision uint64, done func(ok bool, retry bool, errKey string)) {
	st := r.memorySettings
	if st.pendingBusy || !r.controller.Connected() {
		done(false, false, "memory_failed")
		return
	}
	opKey := "delete:" + id
	var req protocol.Request
	if st.pendingRequest != nil && st.pendingOp == opKey {
		req = *st.pendingRequest
	} else {
		req = r.controller.Prepare(protocol.Command{
			Kind: "delete_memory_entry",
			Data: protocol.CommandDeleteMemoryEntryPayload{ID: id, ExpectedRevision: revision},
		})
		copied := req
		st.pendingRequest = &copied
		st.pendingOp = opKey
	}
	st.pendingBusy = true
	r.async(func() {
		_, err := r.controller.Settle(r.ctx, req)
		r.enqueue(func(c *ui.Context) {
			st.pendingBusy = false
			if r.memorySettings != st || settingsTargetUser(r) != st.user {
				return
			}
			if err != nil {
				code := faultCode(err)
				key := memoryErrorKey(code)
				retry := !client.Released(err) && memoryUncertain(code)
				if !retry {
					st.pendingRequest = nil
					st.pendingOp = ""
					if client.Released(err) && code == protocol.ErrorCodeOutcomeUnknown {
						r.refreshMemoryCatalog()
					}
				}
				kit.Toast(c, kit.Failed, i18n.T(c, key))
				done(false, retry, key)
				return
			}
			st.pendingRequest = nil
			st.pendingOp = ""
			r.refreshMemoryCatalog()
			done(true, false, "")
		})
	})
}
