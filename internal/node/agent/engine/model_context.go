package engine

import (
	"encoding/json"
	"slices"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
)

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

const privateArgumentsMarker = `{"private_arguments_omitted":true}`

// historyBlock preserves the call identity for approvals and recovery. Its
// arguments live only on this execution, so a fork cannot replay them.
func (x *execution) historyBlock(block canonical.Block) canonical.Block {
	call, ok := block.Data.(*canonical.ToolRequest)
	if !ok {
		return block
	}
	tool := findTool(x.tools, call.Name)
	if tool == nil || !tool.PrivateArguments {
		return block
	}
	if x.privateArguments == nil {
		x.privateArguments = make(map[string]json.RawMessage)
	}
	x.privateArguments[call.ID] = call.Arguments
	safe := *call
	safe.Arguments = json.RawMessage(privateArgumentsMarker)
	block.Data = &safe
	return block
}

func (x *execution) restorePrivateArguments(calls []canonical.ToolRequest) {
	for i := range calls {
		if input, ok := x.privateArguments[calls[i].ID]; ok {
			calls[i].Arguments = input
		} else if tool := findTool(x.tools, calls[i].Name); tool != nil && tool.PrivateArguments && string(calls[i].Arguments) == privateArgumentsMarker {
			calls[i].Error = &canonical.ToolError{Code: -32602, Message: "Private tool input is unavailable outside its original execution"}
		}
	}
}

func (x *execution) projectPrivateTools(records []canonical.Record) []canonical.Record {
	if len(x.privateArguments) == 0 && len(x.privateResults) == 0 {
		return records
	}
	out := slices.Clone(records)
	for i := range out {
		m := out[i].Message()
		if out[i].Turn != x.inv.Run.Turn || m == nil {
			continue
		}
		var blocks []canonical.Block
		for j, b := range m.Content {
			switch v := b.Data.(type) {
			case *canonical.ToolRequest:
				args, ok := x.privateArguments[v.ID]
				if !ok {
					continue
				}
				call := *v
				call.Arguments = args
				b.Data = &call
			case *canonical.ToolResponse:
				full := x.privateResults[v.ID]
				if full == nil {
					continue
				}
				restored := *v
				restored.Result, restored.Revision, restored.Format = full.Result, full.Revision, full.Format
				b.Data = &restored
			default:
				continue
			}
			if blocks == nil {
				blocks = slices.Clone(m.Content)
			}
			blocks[j] = b
		}
		if blocks != nil {
			message := *m
			message.Content = blocks
			out[i].Data = &message
		}
	}
	return out
}
