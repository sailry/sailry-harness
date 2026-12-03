package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type ModuleConfigurationValue struct {
	Value json.RawMessage              `json:"value"`
	Index *protocol.PluginStorageIndex `json:"index,omitempty"`
}

type ModuleConfigurationStore struct {
	ctx     context.Context
	db      *sql.Conn
	module  string
	changed *bool
}

func NewModuleConfigurationStore(ctx context.Context, db *sql.Conn, module string) ModuleConfigurationStore {
	return ModuleConfigurationStore{ctx: ctx, db: db, module: module, changed: new(bool)}
}

func (s ModuleConfigurationStore) Changed() bool {
	return s.changed != nil && *s.changed
}

func (s ModuleConfigurationStore) Values(prefix string) (map[string]ModuleConfigurationValue, error) {
	space, err := pluginValueSpace(s.ctx, s.db)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(s.ctx, `SELECT key,value,index_data FROM plugin_space_values WHERE space=?1 AND name=?2 AND value IS NOT NULL AND substr(key,1,length(?3))=?3 ORDER BY key`, space, s.module, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]ModuleConfigurationValue{}
	for rows.Next() {
		var key string
		var raw, index []byte
		if err := rows.Scan(&key, &raw, &index); err != nil {
			return nil, err
		}
		rec := ModuleConfigurationValue{Value: raw}
		if len(index) > 0 {
			if err := json.Unmarshal(index, &rec.Index); err != nil {
				return nil, err
			}
		}
		result[key] = rec
	}
	return result, rows.Err()
}

func (s ModuleConfigurationStore) Replace(prefix string, values map[string]ModuleConfigurationValue) error {
	current, err := s.Values(prefix)
	if err != nil {
		return err
	}
	// Module configuration uses its own namespace even when it has no
	// synthetic plugin declaration. Declared collections keep schema checks.
	info, ok := NativeStorageInfo(s.module)
	if !ok {
		info = protocol.DefaultPluginInfo()
		info.Summary.Name = s.module
	}
	for key, value := range values {
		if !strings.HasPrefix(key, prefix) {
			return invalid("module configuration key is outside its selected prefix")
		}
		if err := pluginKey(key, false); err != nil {
			return err
		}
		previous, exists := current[key]
		if exists {
			normalized, normErr := plugins.NormalizeStorageValue(plugins.StorageCollection(info, pluginValueScope(s.ctx), key), previous.Value, value.Value)
			if normErr == nil && bytes.Equal(previous.Value, normalized) && sameModuleConfigurationIndex(previous.Index, value.Index) {
				continue
			}
		}
		entry, err := readPluginValue(s.ctx, s.db, s.module, key)
		if err != nil {
			return err
		}
		if _, err = writePluginConfigurationValue(s.ctx, s.db, info, key, value.Value, entry.Revision, value.Index); err != nil {
			return err
		}
		if s.changed != nil {
			*s.changed = true
		}
	}
	for key := range current {
		if _, keep := values[key]; keep {
			continue
		}
		entry, err := readPluginValue(s.ctx, s.db, s.module, key)
		if err != nil {
			return err
		}
		if _, err = removePluginConfigurationValue(s.ctx, s.db, s.module, key, entry.Revision); err != nil {
			return err
		}
		if s.changed != nil {
			*s.changed = true
		}
	}
	return nil
}

func sameModuleConfigurationIndex(a, b *protocol.PluginStorageIndex) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}

// RoleKeys maps personal role identities to the stable role keys used across Nodes.
func (s ModuleConfigurationStore) RoleKeys() (map[string]string, error) {
	roles, err := ReadRoles(s.ctx, s.db)
	if err != nil {
		return nil, err
	}
	keys := make(map[string]string, len(roles))
	for _, role := range roles {
		keys[role.ID.String()] = role.Key
	}
	return keys, nil
}
