package live

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (h *windowViewHost) readMemories(ctx context.Context, node protocol.NodeID, filter view.MemoryFilter) ([]view.MemorySummary, error) {
	entry, ok := h.entryFor(node)
	if !ok || entry.client == nil || !entry.client.Connected() {
		return nil, fileActionFault(protocol.ErrorCodeUnavailable, "memory Node is unavailable")
	}
	revision := entry.client.Revision()
	user := entry.client.Snapshot().User
	if user == nil {
		return nil, fileActionFault(protocol.ErrorCodePermissionDenied, "memory owner is unavailable")
	}
	req := entry.client.Prepare(protocol.Command{Kind: "read_memory_catalog", Data: protocol.CommandReadMemoryCatalogPayload{
		View: "active", Bot: filter.Bot, Project: filter.Project,
	}})
	out, err := windowRequestOn(h, entry.client, ctx, req, entry.client.Execute)
	if err != nil {
		return nil, err
	}
	current, ok := h.entryFor(node)
	if !h.open() || !ok || current.client != entry.client || !entry.client.Connected() {
		return nil, context.Canceled
	}
	if revision != entry.client.Revision() {
		if latest := entry.client.Snapshot().User; latest == nil || latest.ID != user.ID {
			return nil, context.Canceled
		}
	}
	catalog, ok := protocol.DataAs[protocol.MemoryCatalog](out.Data)
	if !ok || out.Kind != "memory_catalog" {
		return nil, fileActionFault(protocol.ErrorCodeInvalidRequest, "invalid memory catalog")
	}
	// An older Node may ignore a filter it does not understand.
	rows := make([]view.MemorySummary, 0, len(catalog.Entries))
	for _, row := range catalog.Entries {
		if !row.Archived && (filter.Bot == nil || row.Bot != nil && *row.Bot == *filter.Bot) &&
			(filter.Project == nil || row.Project != nil && *row.Project == *filter.Project) {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b protocol.MemorySummary) int {
		if updated := cmp.Compare(b.UpdatedAtMs, a.UpdatedAtMs); updated != 0 {
			return updated
		}
		return strings.Compare(a.ID, b.ID)
	})
	if filter.Limit > 0 && len(rows) > filter.Limit {
		rows = rows[:filter.Limit]
	}
	return rows, nil
}

func (h *windowViewHost) openMemory(node protocol.NodeID, filter view.MemoryFilter, create bool) bool {
	if !h.open() {
		return false
	}
	root := h.runtime.localRuntime()
	owner := root
	if node != (protocol.NodeID{}) {
		owner = root.runtimeFor(node.String())
	}
	app := root.App
	if owner != root || app.DemoOn() || !app.Settings.HasNativePage(settings.Memory) ||
		!slices.ContainsFunc(root.settingsPages, func(p liveSettingsPage) bool {
			return p.section == settings.Memory && p.window.Mount != nil && p.status(owner) == ""
		}) {
		return false
	}
	snap := owner.snapshot()
	if snap.User == nil || create && (filter.Bot != nil && !slices.ContainsFunc(snap.Roles, func(role protocol.RoleProfile) bool { return role.ID.String() == *filter.Bot }) ||
		filter.Project != nil && !slices.ContainsFunc(snap.Projects, func(p protocol.Project) bool { return p.ID.String() == *filter.Project })) {
		return false
	}
	st := owner.memoryForOwner()
	st.view, st.scope, st.bot, st.query = "active", "all", "", ""
	if filter.Project != nil {
		st.scope = *filter.Project
	}
	if filter.Bot != nil {
		st.bot = *filter.Bot
	}
	st.loaded, st.loadFailed, st.refreshQueued = false, false, st.loading
	st.entries, st.allActive = nil, nil
	app.Settings.ManagedNode = owner.controller.Target().String()
	app.Navigate(shell.SettingsPage)
	app.Settings.Open(settings.Memory)
	root.syncSettingsPages()
	if owner.currentSettingsPage(settings.Memory) == nil {
		return false
	}
	kind := "catalog"
	if create {
		kind = "new"
	} else if filter.Entry != "" {
		kind = "entry"
	}
	opened := app.Settings.OpenNativeEditor(settings.Memory, kind, filter.Entry)
	root.wake()
	return opened
}
