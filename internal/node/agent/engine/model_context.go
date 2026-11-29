package engine

import "charm.land/fantasy"

// Attach only to the outgoing model call. Persisting this part as shared
// conversation history would disclose it after switching Bot or forking a turn.
func attachModelContext(call *fantasy.Call, parts []string) {
	if len(parts) == 0 {
		return
	}
	for i := len(call.Prompt) - 1; i >= 0; i-- {
		if call.Prompt[i].Role == fantasy.MessageRoleUser {
			content := make([]fantasy.MessagePart, 0, len(parts)+len(call.Prompt[i].Content))
			for _, part := range parts {
				content = append(content, fantasy.TextPart{Text: part})
			}
			call.Prompt[i].Content = append(content, call.Prompt[i].Content...)
			return
		}
	}
}
