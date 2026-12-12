package memorynode

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestGroupMemoryBoundToVerifiedDirectoryAcrossSessions(t *testing.T) {
	h, owner := newMemoryTestHost(t)
	ctx := store.WithUser(t.Context(), owner)
	controller := storageClient{host: h}
	alice, bob := h.saveBot(t, ctx, "alice"), h.saveBot(t, ctx, "bob")
	team := protocol.NewTeamID()
	invocation := func(team protocol.TeamID, speaker protocol.RoleProfile) *store.AgentInvocation {
		inv := &store.AgentInvocation{User: owner, StorageUser: owner.ID, Turn: protocol.DefaultQueuedTurn()}
		inv.FullConversationTools = true
		inv.Run.Turn = protocol.NewTurnID()
		inv.Run.Kind = protocol.ConversationRunKindTask
		inv.Session.ID = protocol.NewSessionID()
		inv.Session.Association = &protocol.ConversationAssociation{Namespace: "studio", Kind: "group", ID: team.String(), Directory: store.DirectoryTeam}
		inv.Turn.Roles = protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam, Team: &protocol.TeamReference{ID: team, Revision: 1}, SelectedRole: speaker.ID, Profiles: []protocol.RoleProfile{alice, bob}}
		inv.Message.Text = "handbook"
		return inv
	}
	original := invocation(team, alice)
	mine := turnMemoryClient(h, original)
	aid := alice.ID.String()
	_, _, err := controller.saveEntryCommand(ctx, protocol.CommandSaveMemoryEntryPayload{Bot: &aid, Title: "Private", Kind: "reference", Body: "Personal handbook secret"})
	if err != nil {
		t.Fatal(err)
	}
	common, _, err := controller.saveEntryCommand(ctx, protocol.CommandSaveMemoryEntryPayload{Title: "Common", Kind: "user", Body: "Shared handbook preference"})
	if err != nil {
		t.Fatal(err)
	}
	state := turnState{storage: mine, settings: defaultMemorySettings(), remaining: 8192, mode: protocol.WorkModeCode}
	call := func(args map[string]any) bool {
		raw, _ := json.Marshal(args)
		result := state.execSave(ctx, canonical.ToolRequest{Arguments: raw})
		return result.Failure == nil && !result.ReturnedError
	}
	if !call(map[string]any{"title": "Team", "kind": "feedback", "global": true, "body": "Group handbook decision"}) {
		t.Fatal("failed to create group memory")
	}
	if call(map[string]any{"title": "Other", "kind": "feedback", "bot": aid, "body": "Override"}) {
		t.Fatal("accepted caller-supplied identity")
	}
	if _, err := mine.removeOperations(ctx, common.Summary.ID, int64(common.Summary.Revision), nil); err == nil {
		t.Fatal("group deleted personal preference")
	}
	entries, err := mine.searchMemories(ctx, nil, "handbook", true)
	if err != nil || len(entries) != 2 {
		t.Fatalf("group keyword search: %+v %v", entries, err)
	}
	var id string
	for _, entry := range entries {
		if entry.Body == "Group handbook decision" && groupOwner(entry.Summary.Bot) {
			id = entry.Summary.ID
		}
	}
	if id == "" {
		t.Fatal("group memory not persisted privately")
	}
	same := invocation(team, bob)
	other := invocation(protocol.NewTeamID(), alice)
	otherApp := invocation(team, alice)
	otherApp.Session.Association.Namespace = "other-app"
	dm := invocation(team, alice)
	dm.Session.Association = nil
	dm.Turn.Roles.Team = nil
	hint := invocation(team, bob)
	hint.Session.Association.Directory = ""
	hint.Session.Association.RequestedDirectory = store.DirectoryTeam
	mismatch := invocation(team, alice)
	mismatch.Turn.Roles.Team.ID = protocol.NewTeamID()
	if tools, err := Module().ToolsForTurn(ctx, h, same); err != nil || len(tools) == 0 {
		t.Fatalf("group memory tools unavailable: %v", err)
	}
	if tools, err := Module().ToolsForTurn(ctx, h, mismatch); err != nil || len(tools) != 0 {
		t.Fatalf("invalid group acquired fallback tools: %v", err)
	}
	for _, test := range []struct {
		name           string
		inv            *store.AgentInvocation
		group, private bool
	}{
		{"same group", same, true, false}, {"other group", other, false, false}, {"other app", otherApp, false, false}, {"private", dm, false, true}, {"unverified", hint, false, false}, {"mismatched team", mismatch, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			parts, err := (module{}).ModelContextForTurn(ctx, h, test.inv)
			packet := strings.Join(parts, " ")
			if err != nil || strings.Contains(packet, "Group handbook decision") != test.group || strings.Contains(packet, "Personal handbook secret") != test.private {
				t.Fatalf("context %q: %v", packet, err)
			}
			client := turnMemoryClient(h, test.inv)
			entries, err := client.searchMemories(ctx, nil, id, false)
			if err != nil || (len(entries) == 1) != test.group {
				t.Fatalf("search by ID: %v %v", entries, err)
			}
			if _, err := client.readMemory(ctx, id, nil); (err == nil) != test.group {
				t.Fatalf("direct read: %v", err)
			}
		})
	}
	def := invocation(team, bob)
	def.Session.Association.ID = store.DefaultTeamContactID
	def.Turn.Roles.Team = nil
	defaultClient := turnMemoryClient(h, def)
	if !groupOwner(defaultClient.bot) || sameID(defaultClient.bot, mine.bot) {
		t.Fatal("default group has no distinct identity")
	}
	if _, _, err := controller.saveEntryCommand(ctx, protocol.CommandSaveMemoryEntryPayload{Bot: mine.bot, Title: "Injected", Kind: "reference", Body: "Group injection"}); err == nil {
		t.Fatal("controller assigned group memory without a captured identity")
	}
}

func TestGroupNotesStayLocalAcrossConfigurationSync(t *testing.T) {
	ctx := t.Context()
	group := groupPrefix + protocol.NewTeamID().String()
	const id = "11111111-2222-4333-8444-555555555555"
	note := memoryEntry{Summary: memorySummary{ID: id, Bot: &group, Title: "Group", Kind: "feedback", Revision: 1}, Body: "secret group preference"}
	page, _ := json.Marshal(storedBodyPage{V: 1, Bodies: map[string]storedBody{id: {Body: note.Body, Revision: 1}}})
	op := makeIndexOp(protocol.PluginStorageEntry{Key: entryKey(id)}, note, "0", 1).Data.(protocol.PluginTransactionOperationIndexPayload)
	f := &memorySyncStoreFixture{values: map[string]moduleapi.ConfigurationValue{
		op.Key: {Value: op.Value, Index: &op.Index}, bodyKey("0"): {Value: page},
	}}
	exporter := module{}
	payload, err := exporter.ExportConfiguration(ctx, f)
	if err != nil || strings.Contains(string(payload), "secret group preference") {
		t.Fatalf("export %s %v", payload, err)
	}
	if err := exporter.ApplyConfiguration(ctx, f, payload); err != nil {
		t.Fatal(err)
	}
	notes, err := notebookEntries(f.values)
	if err != nil || len(notes) != 1 || notes[0].Body != note.Body || !sameID(notes[0].Summary.Bot, &group) {
		t.Fatalf("sync dropped local group note: %+v %v", notes, err)
	}
}
