package store

import (
	"encoding/json/v2"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
)

// Tools still observe earlier workspace revisions after a readable handoff.
// Keep the original call, revision and metadata without pinning superseded
// file or command output. The latest turn can still need its complete
// results for continuation. Full history and tool-output reads use the store.
func (s *AgentState) trimReplayTools(shared []canonical.Record) {
	if s.toolPrefix >= s.replayPrefix {
		return
	}
	current := s.Records[len(s.Records)-1].Turn
	for ; s.toolPrefix < s.replayPrefix; s.toolPrefix++ {
		i := s.toolPrefix
		if s.Records[i].Turn == current {
			return
		}
		if s.Records[i].Provenance.Author != "tool" {
			continue
		}
		message, ok := s.Records[i].Data.(*canonical.Message)
		if !ok || message.Role != canonical.User {
			continue
		}
		for j, block := range message.Content {
			result, ok := block.Data.(*canonical.ToolResponse)
			if !ok {
				continue
			}
			receipt := replayToolReceipt(result)
			if receipt == nil {
				continue
			}
			s.releasedBytes += uint64(len(result.Result.Value) - len(receipt))
			if i >= len(shared) {
				result.Result.Value = receipt
				continue
			}
			message = s.editReplayMessage(shared, i, message)
			clone := *result
			clone.Result.Value = receipt
			message.Content[j].Data = &clone
		}
	}
}

func replayToolReceipt(result *canonical.ToolResponse) []byte {
	if result.Status != canonical.ToolSuccess || result.Format != canonical.JSON ||
		len(result.Result.Value) < 1024 || len(result.Result.Assets) != 0 || len(result.Attachments) != 0 {
		return nil
	}
	switch result.Name {
	case "run_command":
		return replayCommandReceipt(result)
	case "read_file", "write_file", "edit_file":
	default:
		return nil
	}
	var file struct {
		Kind string `json:"kind"`
		Data struct {
			Path     string `json:"path"`
			Revision string `json:"revision"`
		} `json:"data"`
	}
	if json.Unmarshal(result.Result.Value, &file) != nil || file.Data.Path == "" || file.Data.Revision == "" {
		return nil
	}
	switch file.Kind {
	case "file_content", "file_lines", "file_written":
	default:
		return nil
	}
	small, err := json.Marshal(file)
	if err != nil || len(small) >= len(result.Result.Value) {
		return nil
	}
	return small
}

// A completed command can carry the same output in stdout and the retained
// stream preview. Decode only the receipt fields, so trimming long histories
// never materializes those strings again. Leave failures and notices intact.
func replayCommandReceipt(result *canonical.ToolResponse) []byte {
	if result.ID == "" || len(result.ID) > 4096 || len(result.Revision) != 64 || !agentHex(result.Revision) {
		return nil
	}
	var command struct {
		Kind string `json:"kind"`
		Data struct {
			Outcome struct {
				Kind string `json:"kind"`
				Code *int32 `json:"data"`
			} `json:"outcome"`
			Elapsed *uint64 `json:"elapsed_ms,omitempty"`
			Notice  string  `json:"notice,omitempty"`
			Stdout  struct {
				Truncated *bool `json:"truncated"`
			} `json:"stdout"`
			Stderr struct {
				Text      string `json:"text"`
				Truncated *bool  `json:"truncated"`
			} `json:"stderr"`
		} `json:"data"`
		Stream *struct {
			ID string `json:"id"`
		} `json:"sailry_command,omitempty"`
	}
	if json.Unmarshal(result.Result.Value, &command) != nil || command.Kind != "command_result" ||
		command.Data.Outcome.Kind != "exited" || command.Data.Outcome.Code == nil || *command.Data.Outcome.Code != 0 ||
		command.Data.Notice != "" || command.Data.Stderr.Text != "" || command.Data.Stderr.Truncated == nil ||
		*command.Data.Stderr.Truncated || command.Data.Stdout.Truncated == nil {
		return nil
	}
	small, err := json.Marshal(command)
	if err != nil || len(small) >= len(result.Result.Value) {
		return nil
	}
	return small
}
