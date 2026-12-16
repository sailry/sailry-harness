package output

import (
	"encoding/json"
	"maps"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Display collections default to empty, even when the source omits them.
func cloneDisplayMap[V any](src map[string]V) map[string]V {
	if len(src) == 0 {
		return map[string]V{}
	}
	return maps.Clone(src)
}

func cloneDisplayIcon(src *protocol.PluginDesktopIcon) *protocol.PluginDesktopIcon {
	if src == nil {
		return nil
	}
	// Normalize payloads to the pointer variants produced by the wire decoder.
	switch src.Kind {
	case "Name":
		if data := displayIconPayload[string](src.Data); data != nil {
			return &protocol.PluginDesktopIcon{Kind: src.Kind, Data: data}
		}
	case "Svg":
		if data := displayIconPayload[protocol.PluginDesktopIconSvgPayload](src.Data); data != nil {
			return &protocol.PluginDesktopIcon{Kind: src.Kind, Data: data}
		}
	}
	return clone(src)
}

func displayIconPayload[T any](data any) *T {
	switch v := data.(type) {
	case T:
		return &v
	case *T:
		return clonePtr(v)
	}
	return nil
}

func cloneDisplayMessage(src protocol.PluginDesktopNavigation) protocol.PluginDesktopNavigation {
	src.Locales = cloneDisplayMap(src.Locales)
	src.Icon = cloneDisplayIcon(src.Icon)
	return src
}

func cloneDisplayCondition(src *protocol.ToolDisplayProjectionCondition) *protocol.ToolDisplayProjectionCondition {
	if src == nil {
		return nil
	}
	copyRules := func(rules []protocol.ToolDisplayProjectionComparison) []protocol.ToolDisplayProjectionComparison {
		result := make([]protocol.ToolDisplayProjectionComparison, len(rules))
		for i, rule := range rules {
			rule.Item = clonePtr(rule.Item)
			// Preserve JSON compaction, HTML escaping and nil-to-null conversion.
			raw, err := json.Marshal(rule.Equals)
			if err != nil {
				panic(err)
			}
			rule.Equals = raw
			result[i] = rule
		}
		return result
	}
	return &protocol.ToolDisplayProjectionCondition{All: copyRules(src.All), Any: copyRules(src.Any)}
}

func cloneDisplayText(src protocol.ToolDisplayProjectionText, depth int) protocol.ToolDisplayProjectionText {
	// Delegate unusually deep or cyclic rows to the standard JSON checks.
	if depth >= 16 {
		return clone(src)
	}
	parts := make([]protocol.ToolDisplayProjectionPart, len(src.Parts))
	for i, part := range src.Parts {
		part.Take = clonePtr(part.Take)
		part.Text = clonePtr(part.Text)
		part.Value = clonePtr(part.Value)
		part.Format = clonePtr(part.Format)
		part.When = cloneDisplayCondition(part.When)
		if part.Rows != nil {
			part.Rows = clonePtr(part.Rows)
			part.Rows.Text = cloneDisplayText(part.Rows.Text, depth+1)
		}
		parts[i] = part
	}
	src.Parts = parts
	return src
}

func cloneDisplayOutput(src *protocol.ToolDisplayProjectionOutput) *protocol.ToolDisplayProjectionOutput {
	if src == nil {
		return nil
	}
	dst := clonePtr(src)
	if src.Preview != nil {
		dst.Preview = new(cloneDisplayText(*src.Preview, 0))
	}
	dst.Notices = make([]protocol.ToolDisplayProjectionNotice, len(src.Notices))
	for i, notice := range src.Notices {
		notice.Message = cloneDisplayMessage(notice.Message)
		notice.When = cloneDisplayCondition(notice.When)
		dst.Notices[i] = notice
	}
	if body := src.Body; body != nil {
		dst.Body = clonePtr(body)
		dst.Body.Path = clonePtr(body.Path)
		if body.Empty != nil {
			dst.Body.Empty = new(cloneDisplayMessage(*body.Empty))
		}
		if body.Diff != nil {
			dst.Body.Diff = clonePtr(body.Diff)
			dst.Body.Diff.When = cloneDisplayCondition(body.Diff.When)
		}
	}
	if src.Paths != nil {
		dst.Paths = clonePtr(src.Paths)
		dst.Paths.Item = clonePtr(src.Paths.Item)
	}
	if src.Table != nil {
		dst.Table = clonePtr(src.Table)
		dst.Table.Truncated = clonePtr(src.Table.Truncated)
		dst.Table.Cell.Bytes = clonePtr(src.Table.Cell.Bytes)
	}
	return dst
}
