package protocol

import (
	"bytes"
	"hash/maphash"
	"reflect"
	"slices"
)

// HistoryDecoder shares strings, raw JSON and tool displays across one batch
// of read-only records. Its zero value is ready for use. Keep it local to the
// load so neither the index nor the input bytes outlive the query.
type HistoryDecoder struct {
	displays  map[string]ToolDisplay
	maps      map[string]reflect.Value
	text      map[string]string
	textBytes int
	raw       map[uint64][]byte
	rawSeed   maphash.Seed
	rawBytes  int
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

// Even with shared display definitions, each single-tool map occupies a full
// map group. Share only freshly decoded maps with identical types and complete
// JSON, after validation. Keep a copy of the map header, not its parent field.
func (h *HistoryDecoder) sharePresentationMap(data []byte, value reflect.Value) {
	if len(data) > 16<<10 || value.Len() == 0 {
		return
	}
	switch value.Interface().(type) {
	case map[string]ToolDisplay, map[string]ToolGrouping, map[string]ToolPresentation:
	default:
		return
	}
	if previous, ok := h.maps[string(data)]; ok {
		if previous.Type() == value.Type() {
			value.Set(previous)
		}
		return
	}
	if len(h.maps) < 64 {
		if h.maps == nil {
			h.maps = make(map[string]reflect.Value)
		}
		h.maps[string(data)] = reflect.ValueOf(value.Interface())
	}
}

// Compare decoded bytes so escaped and unescaped strings can share storage.
// Never retain SQL buffers or decoder scratch. The index uses the same string
// as the record and only lives for the current read-only history load.
func (d *Decoder) decodedString(data []byte) string {
	h := d.history
	if h == nil || len(data) < 1024 {
		return string(data)
	}
	if text, ok := h.text[string(data)]; ok {
		return text
	}
	text := string(data)
	if len(h.text) < 512 && len(text)+h.textBytes <= 8<<20 {
		if h.text == nil {
			h.text = make(map[string]string)
		}
		h.text[text] = text
		h.textBytes += len(text)
	}
	return text
}

// Repeated tool arguments and results may occupy many pages. Compare the
// entire validated value on a hash hit, and index only owned immutable
// bytes. Clip spare capacity so even an append must allocate its own copy.
func (h *HistoryDecoder) rawMessage(data []byte) []byte {
	if h.raw == nil {
		h.raw = make(map[uint64][]byte)
		h.rawSeed = maphash.MakeSeed()
	}
	key := maphash.Bytes(h.rawSeed, data)
	if prev := h.raw[key]; bytes.Equal(prev, data) {
		return prev
	}
	owned := slices.Clip(bytes.Clone(data))
	if len(h.raw) < 512 && h.rawBytes+len(data) <= 8<<20 {
		h.raw[key] = owned
		h.rawBytes += len(data)
	}
	return owned
}
