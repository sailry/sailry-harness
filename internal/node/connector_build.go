package node

import (
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const connectorsCompiled = store.ConnectorsEnabled

func connectorsUnavailable() *protocol.Fault {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "connectors are unavailable in this build"}
}

func connectorCommand(kind string) bool {
	switch kind {
	case "read_plugin_connection", "list_connector_types", "list_connections", "start_connector_login", "submit_connector_input", "cancel_connector_login",
		"update_connection", "set_connection_enabled", "disconnect_connection", "remove_connection", "confirm_connector_consent",
		"probe_connection", "inspect_connector_cli":
		return true
	}
	return false
}
