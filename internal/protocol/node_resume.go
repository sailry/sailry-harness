package protocol

import "encoding/json"

// NodeResumeTopic requests an incremental Node subscription starting after
// Cursor. Older Nodes that do not recognize "node_resume" reject the topic so
// Clients can fall back transparently to a full "node" subscription.
type NodeResumeTopic struct {
	Cursor uint64  `json:"cursor"`
	User   *UserID `json:"user,omitempty"`
}

func (value *NodeResumeTopic) UnmarshalJSON(data []byte) error {
	type plain NodeResumeTopic
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{"cursor"}, false); err != nil {
		return err
	}
	*value = NodeResumeTopic(decoded)
	return nil
}

func (value NodeResumeTopic) MarshalJSON() ([]byte, error) {
	type plain NodeResumeTopic
	return json.Marshal(plain(value))
}

// UpdateEventsPayload delivers an ordered batch of committed Node events in a
// single wire frame. An empty slice confirms that a resumed subscription is
// already caught up at the requested cursor.
type UpdateEventsPayload struct {
	Events []EventEnvelope `json:"events"`
}

func (value *UpdateEventsPayload) UnmarshalJSON(data []byte) error {
	type plain UpdateEventsPayload
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{"events"}, false); err != nil {
		return err
	}
	*value = UpdateEventsPayload(decoded)
	return nil
}

func (value UpdateEventsPayload) MarshalJSON() ([]byte, error) {
	type plain UpdateEventsPayload
	encoded := plain(value)
	encoded.Events = normalizeCollections(encoded.Events)
	return json.Marshal(encoded)
}
