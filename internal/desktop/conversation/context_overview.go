package conversation

// ContextStats.Parts spans multiple requests. Only the most recent step
// can explain the current window, and it may lag behind a model switch.
func currentContextParts(d *ContextStats) []ContextPart {
	if len(d.Steps) == 0 || d.Tokens == nil || *d.Tokens == 0 {
		return nil
	}
	last := d.Steps[len(d.Steps)-1]
	if last.Tokens == nil || *last.Tokens != *d.Tokens || last.Estimated != d.Estimated ||
		last.Model != "" && d.Model != "" && last.Model != d.Model ||
		last.Limit != 0 && d.Limit != 0 && last.Limit != d.Limit {
		return nil
	}
	var parts []ContextPart
	other := *d.Tokens
	for _, part := range last.Parts {
		if part.Key != "" && part.Tokens != nil && *part.Tokens > 0 {
			parts = append(parts, part)
			other -= min(other, *part.Tokens)
		}
	}
	if len(parts) > 0 && other > 0 {
		parts = append(parts, ContextPart{Key: "meter_other", Tokens: &other, Chart: 8})
	}
	return parts
}
