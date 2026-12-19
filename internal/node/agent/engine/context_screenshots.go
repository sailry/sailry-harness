package engine

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Bound replayed screenshots in groups rather than sliding one image out of
// the cached prefix with each browser action. Keep two entire recent batches
// for before/after comparisons, even if they exceed the soft media budget.
const (
	screenshotHighCount = 8
	screenshotHighBytes = 8 << 20
)

type screenshot struct {
	record, block, batch int
	size                 uint64
}

type screenshotHistory struct {
	shots []screenshot
	bytes uint64
}

func (h *screenshotHistory) add(records []canonical.Record, i, j, batch int, original canonical.Record, tool *canonical.ToolResponse) {
	if tool.Format != canonical.JSON || tool.Status != canonical.ToolSuccess || len(tool.Attachments) != 1 || len(tool.Result.Assets) != 0 {
		return
	}
	asset := tool.Attachments[0].Asset
	if !strings.HasPrefix(asset.Mime, "image/") || asset.Digest == "" || asset.Size == 0 || len(asset.Annotations) != 0 {
		return
	}
	// Only lifted, single-image screen captures. Never treat user attachments,
	// display assets, file reads, PDF pages or untyped content as screens.
	var envelope struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(tool.Result.Value, &envelope) != nil || (envelope.Kind != "browser" && envelope.Kind != "external_browser" && envelope.Kind != "computer") {
		return
	}
	call := cmp.Or(tool.OriginalID, tool.ID)
	if call == "" || !utf8.ValidString(call) || len(call) > 4096 || len(tool.Revision) != 64 {
		return
	}
	if _, err := hex.DecodeString(tool.Revision); err != nil {
		return
	}
	stored := original.Message()
	if stored == nil {
		return
	}
	index := records[i].Message().Content[j].Index
	at := slices.IndexFunc(stored.Content, func(b canonical.Block) bool { return b.Index == index })
	if at < 0 {
		return
	}
	source, ok := stored.Content[at].Data.(*canonical.ToolResponse)
	if !ok || source == nil || source.ID != call || source.Revision != tool.Revision || source.Name != tool.Name ||
		source.Status != canonical.ToolSuccess || source.Format != canonical.JSON || len(source.Result.Assets) != 1 ||
		source.Result.Assets[0].Pointer != "/data/inline_data/0/data" || source.Result.Assets[0].Asset.Digest != asset.Digest {
		return
	}
	h.shots = append(h.shots, screenshot{i, j, batch, asset.Size})
	h.bytes += asset.Size
	if len(h.shots) <= screenshotHighCount && h.bytes <= screenshotHighBytes {
		return
	}
	keep := len(h.shots) - 1
	for keep > 0 && h.shots[keep-1].batch == batch {
		keep--
	}
	if keep > 0 {
		prior := h.shots[keep-1].batch
		for keep > 0 && h.shots[keep-1].batch == prior {
			keep--
		}
	}
	if keep < 2 {
		return
	}
	for _, old := range h.shots[:keep] {
		omitScreenshot(&records[old.record], old.block)
		h.bytes -= old.size
	}
	h.shots = h.shots[keep:]
}

func omitScreenshot(record *canonical.Record, index int) {
	m := *record.Message()
	tool := *m.Content[index].Data.(*canonical.ToolResponse)
	asset := tool.Attachments[0].Asset
	body, err := json.Marshal(map[string]any{
		"result":             tool.Result.Value,
		"screenshot_omitted": map[string]any{"mime": asset.Mime, "bytes": asset.Size, "digest": asset.Digest},
		"output":             protocol.ToolOutputOutputReference{Call: cmp.Or(tool.OriginalID, tool.ID), Revision: tool.Revision},
		"read":               "Earlier screenshot omitted. read_tool_output returns the original JSON including encoded image data, not a visual rendering. A new capture may differ.",
	})
	if err != nil {
		return
	}
	tool.Attachments = nil
	tool.Result.Value = body
	m.Content = slices.Clone(m.Content)
	m.Content[index].Data = &tool
	record.Data = &m
}
