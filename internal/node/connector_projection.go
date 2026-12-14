//go:build !sailry_no_connectors

package node

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func attachConnectorSecrets(value *protocol.PluginConnectorConnection, record store.ConnectorRecord) {
	if len(record.Secrets) == 0 {
		return
	}
	if value.Fields == nil {
		value.Fields = map[string]string{}
	}
	for name, secret := range record.Secrets {
		if raw := secret.Expose(); raw != "" {
			value.Fields[name] = raw
		}
	}
}

func (node *Node) connectorConnections(ctx context.Context, includeSecrets bool) ([]protocol.PluginConnectorConnection, error) {
	var values []protocol.PluginConnectorConnection
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		values, err = store.Connections(ctx, db)
		return err
	})
	if err != nil {
		return nil, err
	}
	for index, value := range values {
		var previous store.ConnectorRecord
		var capture store.ConnectorLoginCapture
		var hasRecord bool
		var captureErr error
		_ = node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			previous, err = store.ReadConnectorRecord(ctx, db, value.ID)
			if err != nil {
				return err
			}
			hasRecord = true
			capture, captureErr = store.PrepareConnectorConsent(ctx, db, value.ID, value.Revision)
			return nil
		})
		if hasRecord && captureErr == nil {
			if err := node.captureConnectorTargets(ctx, &capture); err != nil {
				if previous.Bound != nil {
					values[index] = store.ProjectConnectorConsent(value, previous.Bound, nil)
				}
			} else {
				values[index] = store.ProjectConnectorConsent(value, previous.Bound, capture.Record.Bound)
			}
		}
		if includeSecrets && hasRecord {
			attachConnectorSecrets(&values[index], previous)
		}
	}
	return values, nil
}
