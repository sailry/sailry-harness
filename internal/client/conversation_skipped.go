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
	for i := range entries {
		if entries[i].Author == "tool" {
			for _, p := range entries[i].Parts {
				if p.Kind == "resource" && resourceValue(p.Data).Type == "tool_skipped" {
					return maskSkippedTools(entries)
				}
			}
		}
	}
	return entries
}

func maskSkippedTools(entries []protocol.ConversationEntry) []protocol.ConversationEntry {
	type candidate struct {
		entry, part int
		name        string
	}
	calls := map[callIdentity]candidate{}
	visible := slices.Clone(entries)
	copied := map[int]bool{}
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
				if !copied[call.entry] {
					visible[call.entry].Parts = slices.Clone(entries[call.entry].Parts)
					copied[call.entry] = true
				}
				visible[call.entry].Parts[call.part] = protocol.ConversationPart{Kind: "resource", Data: json.RawMessage(`{"type":"provider_context"}`)}
			}
		}
	}
	return visible
}
