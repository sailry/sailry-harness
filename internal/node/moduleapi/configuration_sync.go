package moduleapi

import (
	"context"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/contract"
)

// ConfigurationSyncParticipant contributes one versioned JSON section to a
// user's configuration. Missing source sections are delivered as nil so a
// module can remove settings it previously mirrored.
type ConfigurationSyncParticipant interface {
	ExportConfiguration(context.Context, ConfigurationReader) (json.RawMessage, error)
	ApplyConfiguration(context.Context, ConfigurationWriter, json.RawMessage) error
}

type ConfigurationValue = contract.ModuleConfigurationValue

// Keys are personal to the current user and constrained to the registered module.
type ConfigurationReader interface {
	RoleKeys() (map[string]string, error)
	Values(prefix string) (map[string]ConfigurationValue, error)
}
type ConfigurationWriter interface {
	ConfigurationReader
	Replace(prefix string, values map[string]ConfigurationValue) error
}
