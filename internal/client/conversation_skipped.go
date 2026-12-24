package client

import (
	"encoding/json"
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// VisibleToolEntries masks requests withdrawn by a later tool_skipped receipt.
// Keep the original part offsets for approvals, children and detail reads. A
// page can acquire the matching request later when older history is loaded.
func VisibleToolEntries(entries []protocol.ConversationEntry) []protocol.ConversationEntry {
	mask := SkippedToolMask(entries)
	if len(mask) == 0 {
		return entries
	}
	visible := slices.Clone(entries)
	for i, entry := range mask {
		visible[i] = *entry
	}
	return visible
}

// ToolEntryMask holds only entries changed by withdrawal receipts. The
// original page and the visible entries are both read-only.
type ToolEntryMask map[int]*protocol.ConversationEntry

// Entry returns the visible entry at i in the page used to construct m.
func (m ToolEntryMask) Entry(entries []protocol.ConversationEntry, i int) *protocol.ConversationEntry {
	if m != nil {
		if entry := m[i]; entry != nil {
			return entry
		}
	}
	return &entries[i]
}

// SkippedToolMask lets streaming views project a page without cloning its
// entire history on each update. Unmatched receipts need no overrides.
func SkippedToolMask(entries []protocol.ConversationEntry) ToolEntryMask {
	for i := range entries {
		if entries[i].Author == "tool" {
			for _, p := range entries[i].Parts {
				if p.Kind == "resource" && resourceValue(p.Data).Type == "tool_skipped" {
					return maskSkippedTools(entries)
				}
			}
		}
	}
	return nil
}

func maskSkippedTools(entries []protocol.ConversationEntry) ToolEntryMask {
	type candidate struct {
		entry, part int
		name        string
	}
	calls := map[callIdentity]candidate{}
	var mask ToolEntryMask
	for i, e := range entries {
		for j, p := range e.Parts {
			switch p.Kind {
			case "tool_call":
				v, err := payload[protocol.ConversationPartToolCallPayload](p.Data)
				if err == nil && v.ID != nil && *v.ID != "" {
					key := callIdentity{e.Turn, e.Branch, *v.ID}
					if _, duplicate := calls[key]; duplicate {
						calls[key] = candidate{entry: -1}
					} else {
						calls[key] = candidate{i, j, v.Name}
					}
				}
			case "tool_result":
				v, err := payload[protocol.ConversationPartToolResultPayload](p.Data)
				if err == nil && v.ID != nil {
					delete(calls, callIdentity{e.Turn, e.Branch, *v.ID})
				}
			case "resource":
				if e.Author != "tool" {
					continue
				}
				skip := resourceValue(p.Data)
				if skip.Type != "tool_skipped" {
					continue
				}
				key := callIdentity{e.Turn, e.Branch, skip.ID}
				call, found := calls[key]
				if !found || call.entry < 0 || call.name != skip.Name {
					continue
				}
				delete(calls, key)
				if mask == nil {
					mask = make(ToolEntryMask)
				}
				if mask[call.entry] == nil {
					entry := entries[call.entry]
					entry.Parts = slices.Clone(entry.Parts)
					mask[call.entry] = &entry
				}
				mask[call.entry].Parts[call.part] = protocol.ConversationPart{Kind: "resource", Data: json.RawMessage(`{"type":"provider_context"}`)}
			}
		}
	}
	return mask
}
