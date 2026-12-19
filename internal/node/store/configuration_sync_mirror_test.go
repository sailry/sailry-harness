package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationMirrorPreservesUnchangedRosterSelections(t *testing.T) {
	target, executor, desktop, remote := controllerCacheFixture(t)
	_, _, source := schemaFixture(t)
	ctx := t.Context()
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), "reviewer", "Reviewer"
	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), "reviewers", "Reviewers"
	team.Members, team.Lead = []protocol.RoleID{role.ID}, &role.ID
	var doc ConfigurationDocument
	if err := source.Node.Write(ctx, func(db *sql.Conn) error {
		if _, err := putRole(ctx, db, role, 0); err != nil {
			return err
		}
		if _, err := putTeam(ctx, db, team, 0); err != nil {
			return err
		}
		var err error
		doc, err = ExportConfigurationSync(ctx, db, desktop)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	apply := func(wantRole, wantTeam uint64, roleChanged, teamChanged bool) {
		t.Helper()
		err := target.Node.Write(remote, func(db *sql.Conn) error {
			result, err := ApplyConfigurationSync(remote, db, executor, doc, ConfigurationTargets{})
			if err != nil {
				return err
			}
			var roleEvent, teamEvent bool
			for _, event := range result.Events {
				roleEvent = roleEvent || event.Kind == "role_changed"
				teamEvent = teamEvent || event.Kind == "team_changed"
			}
			if roleEvent != roleChanged || teamEvent != teamChanged {
				t.Errorf("roster change events: role=%t team=%t, want %t %t", roleEvent, teamEvent, roleChanged, teamChanged)
			}
			if _, err := readSelectedRole(remote, db, protocol.RoleReference{ID: role.ID, Revision: wantRole}); err != nil {
				return err
			}
			_, err = readSelectedTeam(remote, db, protocol.TeamSelection{ID: team.ID, Revision: &wantTeam})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	apply(1, 1, true, true)
	doc.Compaction.Percent = 72
	apply(1, 1, false, false)
	doc.Roles[0].Name = "Updated reviewer"
	apply(2, 1, true, false)
	doc.Teams[0].Name = "Updated reviewers"
	apply(2, 2, false, true)
	apply(2, 2, false, false)
}

func TestConfigurationMirrorUserScopeDeletionAndFailure(t *testing.T) {
	target, targetID, sourceID, remote := controllerCacheFixture(t)
	_, _, desktop := schemaFixture(t)
	ctx := t.Context()
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), "reviewer", "Desktop reviewer"
	var doc ConfigurationDocument
	if err := desktop.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		if _, err = putRole(ctx, db, role, 0); err != nil {
			return err
		}
		doc, err = ExportConfigurationSync(ctx, db, sourceID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if doc.Power != nil || doc.Python != nil || doc.Sandbox != nil || doc.Instructions != nil {
		t.Fatal("machine settings entered sync")
	}
	configBefore, pkgBefore, err := doc.SyncFingerprints()
	if err != nil {
		t.Fatal(err)
	}
	doc.ExportedAt = "another date"
	configAfter, pkgAfter, err := doc.SyncFingerprints()
	if err != nil || configAfter != configBefore || pkgAfter != pkgBefore {
		t.Fatal("export time changed fingerprints")
	}
	if err := target.Node.Write(ctx, func(db *sql.Conn) error {
		local := role
		local.Name = "Executor owner's reviewer"
		_, err := putRole(ctx, db, local, 0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	apply := func(doc ConfigurationDocument) error {
		return target.Node.Write(remote, func(db *sql.Conn) error {
			_, err := ApplyConfigurationSync(remote, db, targetID, doc, ConfigurationTargets{})
			return err
		})
	}
	check := func(actor context.Context, want string) {
		t.Helper()
		if err := target.Node.Read(actor, func(db *sql.Conn) error {
			roles, err := ReadRoles(actor, db)
			if err != nil {
				return err
			}
			for _, r := range roles {
				if r.Key == "reviewer" {
					if r.Name != want {
						return fmt.Errorf("role = %q, want %q", r.Name, want)
					}
					return nil
				}
			}
			if want != "" {
				return fmt.Errorf("missing role %q", want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := apply(doc); err != nil {
		t.Fatal(err)
	}
	check(remote, "Desktop reviewer")
	check(ctx, "Executor owner's reviewer")
	changed := doc
	changed.Roles = nil
	changed.Plugins = []ConfigurationPlugin{{Name: "missing", Digest: strings.Repeat("a", 64)}}
	if err := apply(changed); err == nil {
		t.Fatal("missing package committed a partial sync")
	}
	check(remote, "Desktop reviewer")
	changed.Plugins = nil
	if err := apply(changed); err != nil {
		t.Fatal(err)
	}
	check(remote, "")
	check(ctx, "Executor owner's reviewer")
	changed.Node = protocol.NodeID{101}
	if err := apply(changed); err == nil {
		t.Fatal("another desktop wrote this user's settings")
	}
}

func TestConfigurationMirrorInstallsModelPresetBeforeBindingProvider(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("package_enabled_%t", enabled), func(t *testing.T) {
			target, executor, desktop, remote := controllerCacheFixture(t)
			_, _, source := schemaFixture(t)
			ctx := t.Context()
			var preset pluginLoginFixture
			var doc ConfigurationDocument
			if err := source.Node.Write(ctx, func(db *sql.Conn) error {
				var err error
				preset, err = newPluginLoginFixture(ctx, db, desktop)
				if err != nil {
					return err
				}
				if !enabled {
					if _, err := SetPluginEnabled(ctx, db, preset.info.Summary.Name, preset.info.Summary.Revision, false); err != nil {
						return err
					}
				}
				doc, err = ExportConfigurationSync(ctx, db, desktop)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			name := preset.info.Summary.Name
			targets := ConfigurationTargets{Packages: map[string]protocol.PluginInfo{name: preset.info}, Plugins: map[string]map[string]string{name: {}}}
			if err := target.Node.Write(remote, func(db *sql.Conn) error {
				if _, err := ApplyConfigurationSync(remote, db, executor, doc, targets); err != nil {
					return err
				}
				info, err := ReadPlugin(remote, db, name)
				if err != nil {
					return err
				}
				provider, err := currentProvider(remote, db, preset.provider.ID, nil)
				if err != nil {
					return err
				}
				binding := provider.Provider.Binding
				if info == nil || info.Summary.Enabled != enabled || binding == nil || *binding == nil || (*binding).Package == nil || *(*binding).Package != plugins.PackageReference(*info) {
					return fmt.Errorf("model provider did not bind its mirrored package")
				}
				settings, err := ResolvePluginSettings(remote, db, *(*binding).Package)
				if err == nil && string(settings.Values["client"]) != `"fixture-client"` {
					return fmt.Errorf("provider bound a package before its settings were applied")
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestConfigurationMirrorPublishesOnlyChangedPackageRevisions(t *testing.T) {
	target, executor, desktop, remote := controllerCacheFixture(t)
	form, mcp := pluginTestInfo("form", 'a'), pluginTestInfo("server", 'b')
	server := protocol.PluginMcp{Name: "server", Transport: protocol.PluginMcpTransportStreamableHttp, Allowed: true, Availability: protocol.PluginMcpAvailabilityAvailable}
	declared := protocol.PluginMcpConfiguration{Schema: pluginMCPSchema, Servers: map[string]protocol.PluginMcpServer{"server": {
		Kind: "streamable-http", Data: &protocol.PluginMcpServerHttpPayload{Url: "https://fixture.example/mcp", Headers: map[string]string{"Authorization": ""}},
	}}}
	schema, err := plugins.ValidateSettings([]byte(`{"$schema":"`+plugins.SettingsSchema+`","type":"object","additionalProperties":false,"properties":{"mode":{"type":"string"},"token":{"type":"string","x-sailry-secret":{"server":"server","header":"Authorization"}}}}`), declared.Servers)
	if err != nil {
		t.Fatal(err)
	}
	form.Settings, form.Mcp, mcp.Mcp = &schema, []protocol.PluginMcp{server}, []protocol.PluginMcp{server}
	targets := ConfigurationTargets{Packages: map[string]protocol.PluginInfo{"form": form, "server": mcp}, Plugins: map[string]map[string]string{"form": MCPSettingsTargets(form.Settings, declared)}}
	var doc ConfigurationDocument
	if err := target.Node.Read(t.Context(), func(db *sql.Conn) error {
		var err error
		doc, err = ExportConfigurationSync(t.Context(), db, desktop)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	doc.Plugins = []ConfigurationPlugin{
		{Name: "form", Digest: form.Summary.Digest, Enabled: true, Values: map[string]json.RawMessage{"mode": json.RawMessage(`"fast"`)}, Secrets: map[string]protocol.Secret{"token": protocol.NewSecret("fixture-one")}},
		{Name: "server", Digest: mcp.Summary.Digest, Enabled: false},
	}
	apply := func(want ...string) map[string]protocol.PluginSummary {
		t.Helper()
		changed := map[string]protocol.PluginSummary{}
		if err := target.Node.Write(remote, func(db *sql.Conn) error {
			result, err := ApplyConfigurationSync(remote, db, executor, doc, targets)
			if err != nil {
				return err
			}
			for _, event := range result.Events {
				if event.Kind == "plugin_changed" {
					summary := event.Data.(protocol.PluginSummary)
					if _, found := changed[summary.Name]; found {
						return fmt.Errorf("published an intermediate revision for %s", summary.Name)
					}
					changed[summary.Name] = summary
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if len(changed) != len(want) {
			t.Fatalf("changed packages = %+v, want %v", changed, want)
		}
		for _, name := range want {
			if _, found := changed[name]; !found {
				t.Fatalf("missing package event for %s", name)
			}
		}
		return changed
	}
	first := apply("form", "server")
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), "fixture", "Fixture"
	doc.Roles = []protocol.RoleProfile{role}
	apply()
	doc.Plugins[0].Values["mode"] = json.RawMessage(`"slow"`)
	doc.Plugins[1].MCPAllowed = map[string]bool{"server": false}
	next := apply("form", "server")
	for name, summary := range next {
		if summary.SettingsRevision != first[name].SettingsRevision+1 {
			t.Fatalf("%s acquired an extra settings revision during an unrelated sync", name)
		}
	}
	doc.Plugins[0].Secrets["token"] = protocol.NewSecret("fixture-two")
	apply("form")
	targets.Plugins["form"]["token"] = `["streamable-http","https://changed.example/mcp"]`
	apply("form")
	apply()
	doc.Plugins[0].Secrets = nil
	final := apply("form")
	apply()
	if err := target.Node.Read(remote, func(db *sql.Conn) error {
		summary := final["form"]
		settings, err := ResolvePluginSettings(remote, db, protocol.PluginReference{Name: summary.Name, Digest: summary.Digest, SettingsRevision: summary.SettingsRevision})
		if err == nil && (len(settings.Secrets) != 0 || string(settings.Values["mode"]) != `"slow"`) {
			return fmt.Errorf("cleared secret or updated setting was not mirrored")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	mcp.Summary.Digest = strings.Repeat("c", 64)
	targets.Packages["server"], doc.Plugins[1].Digest = mcp, mcp.Summary.Digest
	if change := apply("server")["server"]; change.Digest != mcp.Summary.Digest || change.Enabled {
		t.Fatal("disabled package update did not publish its new digest")
	}
}

func TestConfigurationMirrorRetainsUnavailableModelsWithoutAuthorizingThem(t *testing.T) {
	target, executor, desktop, remote := controllerCacheFixture(t)
	_, _, source := schemaFixture(t)
	ctx := t.Context()
	var doc ConfigurationDocument
	if err := source.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		doc, err = ExportConfigurationSync(ctx, db, desktop)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	missing := protocol.RoleModel{Provider: protocol.NewProviderID(), Model: "removed"}
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name, role.Model = protocol.NewRoleID(), "reviewer", "Reviewer", &missing
	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), "reviewers", "Reviewers"
	team.Members, team.Lead, team.Model = []protocol.RoleID{role.ID}, &role.ID, &missing
	team.MemberModels = map[protocol.RoleID]protocol.RoleModel{role.ID: missing}
	doc.Roles, doc.Teams = []protocol.RoleProfile{role}, []protocol.TeamProfile{team}
	doc.Media.Bindings = map[protocol.MediaKind]*protocol.MediaBinding{protocol.MediaKindImage: {Provider: missing.Provider, Model: missing.Model}}
	if err := target.Node.Write(remote, func(db *sql.Conn) error {
		if _, err := putRole(remote, db, role, 0); !isFault(err, protocol.ErrorCodeNotConfigured) {
			t.Fatalf("ordinary role write accepted missing model: %v", err)
		}
		if _, _, err := saveMediaSettings(remote, db, *doc.Media); !isFault(err, protocol.ErrorCodeNotConfigured) {
			t.Fatalf("ordinary media write accepted missing model: %v", err)
		}
		_, err := ApplyConfigurationSync(remote, db, executor, doc, ConfigurationTargets{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := target.Node.Read(remote, func(db *sql.Conn) error {
		saved, err := ReadTeam(remote, db, team.ID)
		if err != nil || saved == nil || !sameJSON(saved.Model, missing) || !sameJSON(saved.MemberModels[role.ID], missing) {
			t.Fatalf("lost team selection: %+v, %v", saved, err)
		}
		bot, err := readUserConfiguration[protocol.RoleProfile](remote, db, "roles", role.ID.String())
		if err != nil || bot == nil || !sameJSON(bot.Model, missing) {
			t.Fatalf("lost role selection: %+v, %v", bot, err)
		}
		if _, err := routedTaskModelConfig(remote, db, protocol.DefaultSessionConfig(), *bot.Model); !isFault(err, protocol.ErrorCodeNotConfigured) {
			t.Fatalf("unexpected execution result: %v", err)
		}
		media, err := ReadMediaSettings(remote, db)
		if err != nil || len(media.Unavailable) != 1 || media.Unavailable[0] != protocol.MediaKindImage {
			t.Fatalf("missing media binding not marked unavailable: %+v, %v", media, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
