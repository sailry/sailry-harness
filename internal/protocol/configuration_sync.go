package protocol

import "encoding/json"

// The sync operation is carried only by the direct, authenticated resource
// channel. Neither the local user nor the destination peer is supplied on wire.
type ConfigurationSyncRequest struct {
	Package       string `json:"package,omitempty"`
	Digest        string `json:"digest,omitempty"`
	Offset        int64  `json:"offset,omitempty"`
	State         string `json:"state,omitempty"`
	Action        string `json:"action"`
	Configuration string `json:"configuration,omitempty"`
	Plugins       string `json:"plugins,omitempty"`
	Cached        int    `json:"cached,omitempty"`
	Failure       string `json:"failure,omitempty"`
}

type ConfigurationSyncReply struct {
	Chunk         []byte          `json:"chunk,omitempty"`
	Size          int64           `json:"size,omitempty"`
	Configuration string          `json:"configuration,omitempty"`
	Plugins       string          `json:"plugins,omitempty"`
	Document      json.RawMessage `json:"document,omitempty"`
}

func (value *ConfigurationSyncRequest) UnmarshalJSON(data []byte) error { return Decode(data, value) }
func (value *ConfigurationSyncRequest) DecodeJSON(decoder *Decoder) error {
	type plain ConfigurationSyncRequest
	decoded := plain{}
	if err := decoder.Object(&decoded, []string{"action"}, true); err != nil {
		return err
	}
	*value = ConfigurationSyncRequest(decoded)
	return nil
}

func (value *ConfigurationSyncReply) UnmarshalJSON(data []byte) error { return Decode(data, value) }
func (value *ConfigurationSyncReply) DecodeJSON(decoder *Decoder) error {
	type plain ConfigurationSyncReply
	decoded := plain{}
	if err := decoder.Object(&decoded, nil, true); err != nil {
		return err
	}
	*value = ConfigurationSyncReply(decoded)
	return nil
}

func init() {
	commandVariants["configuration_sync"] = func() any { return new(ConfigurationSyncRequest) }
	outputVariants["configuration_sync"] = func() any { return new(ConfigurationSyncReply) }
}
