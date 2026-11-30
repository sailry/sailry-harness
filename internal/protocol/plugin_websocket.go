package protocol

// PluginWebSocketHandlers names the host JS callbacks invoked by the Node's
// managed WebSocket supervisor.
type PluginWebSocketHandlers struct {
	Connect string `json:"connect"`
	OnFrame string `json:"on_frame"`
	OnTick  string `json:"on_tick,omitempty"`
}

// PluginWebSocketDeclaration declares a Node-managed long-lived WebSocket
// connection whose frames are dispatched to stateless plugin host callbacks.
type PluginWebSocketDeclaration struct {
	Origins       []string                `json:"origins"`
	MaxFrameBytes int                     `json:"max_frame_bytes,omitempty"`
	Handlers      PluginWebSocketHandlers `json:"handlers"`
}

// PluginWorkSourceField describes one declarative configuration field rendered
// by Desktop for a work_source plugin binding.
type PluginWorkSourceField struct {
	Key         string                   `json:"key"`
	Label       PluginDesktopNavigation  `json:"label"`
	Placeholder *PluginDesktopNavigation `json:"placeholder,omitempty"`
	Required    bool                     `json:"required,omitempty"`
	Secret      bool                     `json:"secret,omitempty"`
}

// PluginWorkSourceDeclaration declares a plugin-provided external work source
// or IM channel driver (e.g. WeCom, Feishu, DingTalk, Slack, Jira).
type PluginWorkSourceDeclaration struct {
	ID              string                  `json:"id"`
	Label           PluginDesktopNavigation `json:"label"`
	Scope           string                  `json:"scope,omitempty"`
	Capabilities    []string                `json:"capabilities,omitempty"`
	DeliveryHandler string                  `json:"delivery_handler,omitempty"`
	Fields          []PluginWorkSourceField `json:"fields,omitempty"`
}
