package node

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) exportSyncDocument(ctx context.Context, db *sql.Conn) (store.ConfigurationDocument, error) {
	doc, err := store.ExportConfigurationSync(ctx, db, node.ID())
	if err != nil {
		return doc, err
	}
	node.signSyncPackages(&doc)
	for _, mod := range node.modules.Modules {
		participant, ok := mod.(moduleapi.ConfigurationSyncParticipant)
		if !ok {
			continue
		}
		section, err := participant.ExportConfiguration(ctx, store.NewModuleConfigurationStore(ctx, db, mod.ID()))
		if err != nil {
			return doc, err
		}
		if section != nil {
			if doc.Modules == nil {
				doc.Modules = map[string]json.RawMessage{}
			}
			doc.Modules[mod.ID()] = section
		}
	}
	return doc, nil
}

func (node *Node) applySyncDocument(ctx context.Context, db *sql.Conn, doc store.ConfigurationDocument, targets store.ConfigurationTargets) (store.ConfigurationImport, error) {
	result, err := store.ApplyConfigurationSync(ctx, db, node.ID(), doc, targets)
	if err != nil {
		return result, err
	}
	for _, mod := range node.modules.Modules {
		participant, ok := mod.(moduleapi.ConfigurationSyncParticipant)
		if !ok {
			continue
		}
		writer := store.NewModuleConfigurationStore(ctx, db, mod.ID())
		if err := participant.ApplyConfiguration(ctx, writer, doc.Modules[mod.ID()]); err != nil {
			return result, err
		}
		if writer.Changed() {
			if mod.ID() == store.NativeMemoryNamespace {
				rev, err := store.ReadMemoryRevision(ctx, db)
				if err != nil {
					return result, err
				}
				result.Events = append(result.Events, protocol.Event{Kind: "memory_changed", Data: protocol.EventMemoryChangedPayload{Revision: rev}})
			} else {
				result.Events = append(result.Events, protocol.Event{Kind: "plugin_values_changed", Data: protocol.EventPluginValuesChangedPayload{Name: mod.ID()}})
			}
		}
	}
	return result, nil
}
