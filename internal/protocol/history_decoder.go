package protocol

// HistoryDecoder shares immutable tool display metadata across a single batch
// of read-only records. Its zero value is ready for use. Keep it local to the
// load so neither the index nor the input bytes outlive the query.
type HistoryDecoder struct {
	displays map[string]ToolDisplay
}

// Decode behaves like Decode, except that returned records must be read-only.
func (h *HistoryDecoder) Decode(data []byte, target interface{ DecodeJSON(*Decoder) error }) error {
	return decodeWithHistory(data, target, h)
}

func (h *HistoryDecoder) display(data []byte, target *ToolDisplay) error {
	// Match the full serialized value. A tool's presentation can change in
	// the middle of a session, even if its name and label stay the same.
	if previous, ok := h.displays[string(data)]; ok {
		*target = previous
		return nil
	}
	if err := target.UnmarshalJSON(data); err != nil {
		return err
	}
	// Bound the additional index even for many distinct plugin definitions.
	if len(h.displays) < 64 && len(data) <= 16<<10 {
		if h.displays == nil {
			h.displays = make(map[string]ToolDisplay)
		}
		h.displays[string(data)] = *target
	}
	return nil
}
