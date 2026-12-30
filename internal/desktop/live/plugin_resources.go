package live

import (
	"context"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/desktop/plugins"
)

// bindPluginPanes answers the SDK's pane calls. openPanel, when provided,
// opens the plugin's declared right-panel resource tab on the shared panel.
func bindPluginPanes(native *plugins.NativeBinding, openPanel ...func() bool) {
	native.Operations["sailry/ui.pane"] = func(context.Context, []json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage("null"), nil
	}
	native.Operations["sailry/ui.openPane"] = func(context.Context, []json.RawMessage) (json.RawMessage, error) {
		if len(openPanel) > 0 && openPanel[0] != nil && openPanel[0]() {
			return json.RawMessage("true"), nil
		}
		return json.RawMessage("false"), nil
	}
}
