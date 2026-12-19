package output

import (
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Admit limits a new result before its first model request. Unlike a historical
// receipt it must carry readable evidence. The same validation as Processed
// excludes failures, protected tools, restricted audiences and binary payloads.
func Admit(record, original canonical.Record, budget int) canonical.Record {
	projected, _ := projectStored(record, original, func(source *canonical.ToolResponse) json.RawMessage {
		raw := source.Result.Value
		if len(raw) <= budget || source.Format != canonical.JSON {
			return nil
		}
		switch source.Name {
		case "read_session", "search_session", "read_tool_output", "read_command":
			return nil // Explicit recovery pages carry their own cursors and budgets.
		}
		receipt := processedPage(source)
		if receipt == nil {
			return nil
		}
		preview := object(decode(receipt))
		switch preview["processed"] {
		case "file_lines":
			return admitFile(raw, budget)
		case "search_results":
			return nil // Keep the search renderer's complete rows and cursor.
		case "command_result":
			command := *source
			if name := commandToolName(source.Name); name == "run_command" && projectCommandBudget(&command, name, resultSource(source), min(budget, commandPreviewBytes)) {
				return command.Result.Value
			}
			return nil
		}
		// Keep original byte ranges rather than reserializing untrusted JSON.
		// Offsets therefore also work for escaped and multibyte content.
		preview["preview_truncated"] = true
		preview["read"] = "Incomplete JSON excerpts. Read missing bytes with read_tool_output using output and offset=head_bytes; continue with next_offset."
		preview["head_bytes"], preview["tail_offset"] = len(raw), len(raw)
		preview["head"], preview["tail"] = "", ""
		remaining := budget - len(commandJSON(preview))
		if remaining < 1024 {
			return nil
		}
		head := fitEncodedText(string(raw), remaining*2/3, MaxLines/2, false)
		tail := fitEncodedText(string(raw), remaining-(len(commandJSON(head))-2), MaxLines/2, true)
		if len(head)+len(tail) >= len(raw) {
			return nil
		}
		preview["head"], preview["tail"] = head, tail
		preview["head_bytes"], preview["tail_offset"] = len(head), len(raw)-len(tail)
		return commandJSON(preview)
	})
	return projected
}

// Keep numbered file rows in the normal renderer so visible coverage and
// unchanged-read suppression include only lines actually shown to the model.
func admitFile(raw json.RawMessage, budget int) json.RawMessage {
	var value struct {
		Kind string             `json:"kind"`
		Data protocol.FileLines `json:"data"`
	}
	if json.Unmarshal(raw, &value) != nil || value.Data.Truncated {
		return nil
	}
	page := &value.Data
	if !contiguousRows(page.Lines) {
		return nil
	}
	remaining := budget - 640 - len(encoded(page.Path)) - len(encoded(page.Revision))
	for i, line := range page.Lines {
		row, _ := fileRow(line, false)
		remaining -= len(encoded(row)) - 2
		if remaining < 0 && i > 0 {
			page.Lines = page.Lines[:i]
			page.NextOffset = new(line.Number - 1)
			return commandJSON(value)
		}
	}
	return nil
}
