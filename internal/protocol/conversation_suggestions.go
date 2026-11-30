// Hand-maintained v1 protocol declarations; keep them consistent with the fixtures and tolerance tests.

package protocol

import (
	"encoding/json"
)

// ConversationSuggestionSettings controls the follow-up prompts the Node
// requests after a completed reply. Model is absent to use each completed
// turn's own provider and model.
type ConversationSuggestionSettings struct {
	Revision uint64                       `json:"revision"`
	Enabled  bool                         `json:"enabled"`
	Model    *ConversationSuggestionModel `json:"model,omitempty"`
}

func DefaultConversationSuggestionSettings() ConversationSuggestionSettings {
	return ConversationSuggestionSettings{
		Revision: 0,
		Enabled:  true,
		Model:    nil,
	}
}
func (value *ConversationSuggestionSettings) UnmarshalJSON(data []byte) error {
	type plain ConversationSuggestionSettings
	decoded := plain{}
	decoded.Model = nil
	if err := DecodeObject(data, &decoded, []string{"revision", "enabled"}, true); err != nil {
		return err
	}
	*value = ConversationSuggestionSettings(decoded)
	return nil
}
func (value ConversationSuggestionSettings) MarshalJSON() ([]byte, error) {
	type plain ConversationSuggestionSettings
	encoded := plain(value)
	return json.Marshal(encoded)
}

type ConversationSuggestionModel struct {
	Provider ProviderID `json:"provider"`
	Model    string     `json:"model"`
}

func DefaultConversationSuggestionModel() ConversationSuggestionModel {
	return ConversationSuggestionModel{
		Provider: ProviderID{},
		Model:    "",
	}
}
func (value *ConversationSuggestionModel) UnmarshalJSON(data []byte) error {
	type plain ConversationSuggestionModel
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{"provider", "model"}, true); err != nil {
		return err
	}
	*value = ConversationSuggestionModel(decoded)
	return nil
}
func (value ConversationSuggestionModel) MarshalJSON() ([]byte, error) {
	type plain ConversationSuggestionModel
	encoded := plain(value)
	return json.Marshal(encoded)
}

type EventSuggestionSettingsChangedPayload struct {
	Revision uint64 `json:"revision"`
}

func (value *EventSuggestionSettingsChangedPayload) UnmarshalJSON(data []byte) error {
	type plain EventSuggestionSettingsChangedPayload
	decoded := plain{}
	if err := DecodeObject(data, &decoded, []string{"revision"}, false); err != nil {
		return err
	}
	*value = EventSuggestionSettingsChangedPayload(decoded)
	return nil
}
