package store

import (
	"encoding/json/v2"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
)

// Tools still observe earlier workspace revisions after a readable handoff.
// Keep the original call, revision and metadata, but avoid pinning the source
// text of every superseded read. The latest turn can still need its complete
// results for continuation. Full history and tool-output reads use the store.
func (s *AgentState) trimReplayFiles(shared []canonical.Record) {
	if s.filePrefix >= s.replayPrefix {
		return
	}
	current := s.Records[len(s.Records)-1].Turn
	for ; s.filePrefix < s.replayPrefix; s.filePrefix++ {
		i := s.filePrefix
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
			receipt := replayFileReceipt(result)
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

func replayFileReceipt(result *canonical.ToolResponse) []byte {
	if result.Status != canonical.ToolSuccess || result.Format != canonical.JSON ||
		len(result.Result.Value) < 1024 || len(result.Result.Assets) != 0 || len(result.Attachments) != 0 {
		return nil
	}
	switch result.Name {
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
