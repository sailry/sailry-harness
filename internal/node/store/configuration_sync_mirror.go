package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func ExportConfigurationSync(ctx context.Context, db *sql.Conn, node protocol.NodeID) (ConfigurationDocument, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return ConfigurationDocument{}, err
	}
	if !user.Local {
		return ConfigurationDocument{}, fault(protocol.ErrorCodePermissionDenied, "only the local desktop user can supply configuration")
	}
	doc := ConfigurationDocument{Format: configurationFormat, Version: configurationVersion, Node: node, Mirror: true}
	for _, export := range []func(context.Context, *sql.Conn, protocol.NodeID, *ConfigurationDocument) error{exportProviders, exportSyncDefaults, exportSearch, exportMedia, exportCompaction, exportTeamSettings, exportRoles, exportTeams, exportPlugins, exportSyncConnections} {
		if err := export(ctx, db, node, &doc); err != nil {
			return ConfigurationDocument{}, err
		}
	}
	return doc, nil
}

func exportSyncDefaults(ctx context.Context, db *sql.Conn, _ protocol.NodeID, doc *ConfigurationDocument) error {
	defaults, err := ReadDefaults(ctx, db)
	if err != nil || defaults.Config == nil {
		return err
	}
	config := *defaults.Config
	// Removing a channel can leave older defaults pointing at its retained
	// history. Only a channel in this user's current mirror can be selected.
	if slices.ContainsFunc(doc.Providers, func(p ConfigurationProvider) bool { return p.Provider.ID == config.Provider }) {
		config.Credential, config.Resource, config.Assistant, config.Silent = nil, nil, nil, false
		doc.Defaults = &config
	}
	return nil
}

func (doc ConfigurationDocument) SyncFingerprints() (string, string, error) {
	doc.ExportedAt = ""
	body, err := json.Marshal(doc)
	if err != nil {
		return "", "", err
	}
	configuration := sha256.Sum256(body)
	type packageVersion struct {
		Name    string  `json:"name"`
		Digest  string  `json:"digest"`
		Version *string `json:"version"`
	}
	inventory := make([]packageVersion, 0, len(doc.Plugins))
	for _, p := range doc.Plugins {
		inventory = append(inventory, packageVersion{p.Name, p.Digest, p.Version})
	}
	slices.SortFunc(inventory, func(a, b packageVersion) int { return strings.Compare(a.Name, b.Name) })
	body, err = json.Marshal(inventory)
	if err != nil {
		return "", "", err
	}
	packages := sha256.Sum256(body)
	return hex.EncodeToString(configuration[:]), hex.EncodeToString(packages[:]), nil
}

// The caller owns the transaction and commits only after module participants
// and installation records have also succeeded.
func ApplyConfigurationSync(ctx context.Context, db *sql.Conn, node protocol.NodeID, doc ConfigurationDocument, targets ConfigurationTargets) (ConfigurationImport, error) {
	var empty ConfigurationImport
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return empty, err
	}
	if user.Local || user.Controller == nil || *user.Controller != doc.Node {
		return empty, fault(protocol.ErrorCodePermissionDenied, "configuration source does not own this user")
	}
	if !doc.Mirror || doc.Format != configurationFormat || doc.Version != configurationVersion || doc.Search == nil || doc.Media == nil || doc.Team == nil || doc.Compaction == nil {
		return empty, invalid("a complete configuration sync document is required")
	}
	if doc.Power != nil || doc.Python != nil || doc.Sandbox != nil || doc.Instructions != nil {
		return empty, invalid("configuration sync cannot change machine settings")
	}
	// Remapping operates on a private document. The original content remains
	// available for fingerprint verification and retries.
	body, err := json.Marshal(doc)
	if err != nil {
		return empty, err
	}
	var local ConfigurationDocument
	if err = json.Unmarshal(body, &local); err != nil {
		return empty, err
	}
	if err = mapSyncIDs(ctx, db, user, &local); err != nil {
		return empty, err
	}
	importer := &configurationImporter{ctx: ctx, db: db, node: node, targets: targets, mirror: true}
	for _, section := range []func(*configurationImporter, ConfigurationDocument) error{mirrorPlugins, importProviders, mirrorDefaults, importSearch, importMedia, importCompaction, importTeamSettings, importRoles, importTeams, importSyncConnections, pruneConfiguration} {
		if err := section(importer, local); err != nil {
			return empty, err
		}
	}
	for _, item := range importer.result.Items {
		if item.Action == protocol.ConfigurationImportSkipped {
			reason := "configuration entry could not be applied"
			if item.Reason != nil {
				reason = *item.Reason
			}
			return empty, fault(protocol.ErrorCodeNotConfigured, reason)
		}
	}
	return importer.result, nil
}

// The SQL tables have Node-wide primary keys. A copied profile can supply the
// same IDs as a different desktop. Its stable user-local UUID keeps references
// intact across future syncs, including after the first desktop drops its row.
func mirrorID[T ~[16]byte](ctx context.Context, db *sql.Conn, user protocol.User, table string, id T) (T, error) {
	name := uuid.UUID(id).String()
	alias := T(uuid.NewSHA1(uuid.UUID(user.ID), []byte(table+"/"+name)))
	aliasOwner, found, err := configurationOwner(ctx, db, table, uuid.UUID(alias).String())
	if err != nil {
		return id, err
	}
	if found && aliasOwner == user.ID {
		return alias, nil
	}
	owner, present, err := configurationOwner(ctx, db, table, name)
	if err != nil || !present || owner == user.ID {
		return id, err
	}
	if found {
		return id, fault(protocol.ErrorCodeConflict, "configuration identity is already in use")
	}
	return alias, nil
}

func mapSyncIDs(ctx context.Context, db *sql.Conn, user protocol.User, doc *ConfigurationDocument) error {
	providers := map[protocol.ProviderID]protocol.ProviderID{}
	for i, entry := range doc.Providers {
		id, err := mirrorID(ctx, db, user, "providers", entry.Provider.ID)
		if err != nil {
			return err
		}
		providers[entry.Provider.ID] = id
		doc.Providers[i].Provider.ID = id
		if account := entry.Account; account != nil {
			if account.Provider == nil || *account.Provider != entry.Provider.ID {
				return invalid("synchronized account belongs to a different provider")
			}
			account.Provider = &id
		}
	}
	if config := doc.Defaults; config != nil {
		id, ok := providers[config.Provider]
		if !ok || config.Credential != nil || config.Resource != nil || config.Assistant != nil || config.Silent {
			return invalid("synchronized model defaults require a provider in the mirror and no session bindings")
		}
		config.Provider = id
	}
	mapModel := func(m *protocol.RoleModel) {
		if m != nil {
			if id, ok := providers[m.Provider]; ok {
				m.Provider = id
			}
		}
	}
	for _, binding := range doc.Media.Bindings {
		if binding != nil {
			if id, ok := providers[binding.Provider]; ok {
				binding.Provider = id
			}
		}
	}
	roles := map[protocol.RoleID]protocol.RoleID{}
	for i, role := range doc.Roles {
		id, err := mirrorID(ctx, db, user, "roles", role.ID)
		if err != nil {
			return err
		}
		roles[role.ID] = id
		doc.Roles[i].ID = id
		mapModel(role.Model)
	}
	for i := range doc.Teams {
		team := &doc.Teams[i]
		id, err := mirrorID(ctx, db, user, "teams", team.ID)
		if err != nil {
			return err
		}
		team.ID = id
		mapModel(team.Model)
		if team.Lead != nil {
			if local, ok := roles[*team.Lead]; ok {
				*team.Lead = local
			}
		}
		for j, member := range team.Members {
			if local, ok := roles[member]; ok {
				team.Members[j] = local
			}
		}
		models := maps.Clone(team.MemberModels)
		for member, model := range team.MemberModels {
			delete(models, member)
			mapModel(&model)
			if local, ok := roles[member]; ok {
				member = local
			}
			models[member] = model
		}
		team.MemberModels = models
	}
	return nil
}

func mirrorDefaults(im *configurationImporter, doc ConfigurationDocument) error {
	current, err := ReadDefaults(im.ctx, im.db)
	if err != nil {
		return err
	}
	if config := doc.Defaults; config != nil {
		provider, err := listedRoleProvider(im.ctx, im.db, config.Provider)
		if err != nil {
			return err
		}
		config.Credential = provider.Credential
	}
	if sameJSON(current.Config, doc.Defaults) {
		return nil
	}
	if doc.Defaults == nil {
		user, err := CurrentUser(im.ctx, im.db)
		if err != nil {
			return err
		}
		if _, err := im.db.ExecContext(im.ctx, "DELETE FROM user_defaults WHERE user=?", user.ID.String()); err != nil {
			return err
		}
		current = protocol.DefaultDefaults()
	} else {
		current.Config = doc.Defaults
		current, err = SaveDefaults(im.ctx, im.db, im.node, current)
		if err != nil {
			return err
		}
	}
	im.result.Events = append(im.result.Events, protocol.Event{Kind: "defaults_changed", Data: current})
	return nil
}

func pruneConfiguration(im *configurationImporter, doc ConfigurationDocument) error {
	providers, roles, teams, pkgs := map[protocol.ProviderID]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, entry := range doc.Providers {
		providers[entry.Provider.ID] = true
	}
	for _, entry := range doc.Roles {
		roles[entry.Key] = true
	}
	for _, entry := range doc.Teams {
		teams[entry.Key] = true
	}
	for _, entry := range doc.Plugins {
		pkgs[entry.Name] = true
	}
	currentTeams, err := ReadTeams(im.ctx, im.db)
	if err != nil {
		return err
	}
	for _, entry := range currentTeams {
		if !teams[entry.Key] {
			_, events, err := ExecuteTeamCommand(im.ctx, im.db, protocol.Command{Kind: "remove_team", Data: &protocol.CommandRemoveTeamPayload{Team: entry.ID, ExpectedRevision: entry.Revision}})
			if err != nil {
				return err
			}
			im.result.Events = append(im.result.Events, events...)
		}
	}
	currentRoles, err := ReadRoles(im.ctx, im.db)
	if err != nil {
		return err
	}
	for _, entry := range currentRoles {
		if !roles[entry.Key] {
			_, events, err := ExecuteTeamCommand(im.ctx, im.db, protocol.Command{Kind: "remove_role", Data: &protocol.CommandRemoveRolePayload{Role: entry.ID, ExpectedRevision: entry.Revision}})
			if err != nil {
				return err
			}
			im.result.Events = append(im.result.Events, events...)
		}
	}
	configured, err := providerList(im.ctx, im.db)
	if err != nil {
		return err
	}
	for _, entry := range configured {
		if !providers[entry.ID] {
			_, events, err := ExecuteProviderCommand(im.ctx, im.db, im.node, protocol.Request{Command: protocol.Command{Kind: "remove_provider", Data: &protocol.CommandRemoveProviderPayload{Provider: entry.ID, ExpectedRevision: entry.Revision}}}, nil)
			if err != nil {
				return err
			}
			im.result.Events = append(im.result.Events, events...)
		}
	}
	installed, err := ReadPlugins(im.ctx, im.db)
	if err != nil {
		return err
	}
	for _, entry := range installed {
		if !pkgs[entry.Name] {
			_, err := removePlugin(im.ctx, im.db, entry.Name, entry.Revision, false)
			if err != nil {
				return err
			}
			im.result.Events = append(im.result.Events, protocol.Event{Kind: "plugin_removed", Data: protocol.EventPluginRemovedPayload{Name: entry.Name}})
		}
	}
	return nil
}
