package store

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"reflect"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Decode directly from the stored bytes instead of copying a full tool
// payload into a streaming decoder. Preserve UseNumber even in nested values.
var toolJSONOptions = jsonv2.JoinOptions(json.DefaultOptionsV1(), jsonv2.WithUnmarshalers(
	jsonv2.UnmarshalFromFunc(func(d *jsontext.Decoder, value *any) error {
		if d.PeekKind() != '0' {
			return errors.ErrUnsupported
		}
		number, err := d.ReadValue()
		if err == nil {
			*value = json.Number(number)
		}
		return err
	}),
))

func toolResultJSON(data json.RawMessage) any {
	// For small results the standard decoder's initial buffer suffices.
	// Fall back to its first-value semantics for noncanonical input.
	if len(data) > 512 {
		var value any
		if jsonv2.Unmarshal(data, &value, toolJSONOptions) == nil {
			return value
		}
	}
	return agentJSON(data)
}

func agentJSON(data json.RawMessage) any {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return nil
	}
	return value
}
func agentPointer(value any, path string) any {
	if path == "" {
		return value
	}
	if !strings.HasPrefix(path, "/") {
		return nil
	}
	for _, part := range strings.Split(path[1:], "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		switch x := value.(type) {
		case map[string]any:
			value = x[part]
		case []any:
			index := 0
			if part == "" || len(part) > 1 && part[0] == '0' {
				return nil
			}
			for _, c := range part {
				if c < '0' || c > '9' || index > len(x) {
					return nil
				}
				index = index*10 + int(c-'0')
			}
			if index >= len(x) {
				return nil
			}
			value = x[index]
		default:
			return nil
		}
	}
	return value
}
func agentObject(value any) map[string]any { v, _ := value.(map[string]any); return v }
func agentString(value any) *string {
	v, ok := value.(string)
	if !ok {
		return nil
	}
	return &v
}
func agentClip(text string, limit int, single bool) string {
	var out strings.Builder
	count := 0
	for _, c := range text {
		if count == limit || single && (c == '\r' || c == '\n') {
			break
		}
		out.WriteRune(c)
		count++
	}
	return out.String()
}
func agentLiteral(value any, arrays bool) *string {
	var text string
	switch x := value.(type) {
	case string:
		text = x
	case bool, json.Number:
		b, _ := json.Marshal(x)
		text = string(b)
	case []any:
		if !arrays {
			return nil
		}
		items := []string{}
		for _, item := range x {
			v, ok := item.(string)
			if !ok {
				return nil
			}
			items = append(items, v)
		}
		text = strings.Join(items, "\n")
	default:
		return nil
	}
	return &text
}
func (raw *rawAgentTool) value() any {
	value := raw.result()
	if raw.Format == canonical.MCP {
		if x, ok := agentObject(value)["structuredContent"]; ok {
			return x
		}
	}
	return value
}
func agentResultDisplay(value any) *protocol.ToolResultResultDisplay {
	raw, ok := agentObject(value)["sailry_result"]
	if !ok {
		return nil
	}
	body, _ := json.Marshal(raw)
	if len(body) > 2*1024*1024 {
		return nil
	}
	var result protocol.ToolResultResultDisplay
	if json.Unmarshal(body, &result) != nil || result.Version != 1 {
		return nil
	}
	if result.Status != nil && !validAgentNavigation(protocol.PluginDesktopNavigation{Label: result.Status.Label, Locales: result.Status.Locales}) {
		return nil
	}
	return &result
}
func (raw *rawAgentTool) errorText(metadata *protocol.ToolResultResultDisplay) *string {
	if metadata != nil && len(metadata.Diagnostics) > 0 {
		texts := []string{}
		for _, d := range metadata.Diagnostics {
			texts = append(texts, d.Text)
		}
		v := strings.Join(texts, "\n")
		return &v
	}
	if raw.Failure == nil {
		return nil
	}
	if raw.Error != nil {
		text := strings.TrimSpace(*raw.Error)
		if text != "" && !json.Valid([]byte(text)) {
			return &text
		}
		if message := protocol.ToolErrorMessage(json.RawMessage(text)); message != "" {
			return &message
		}
	}
	object := agentObject(raw.value())
	for _, v := range []any{object["error"], object["data"]} {
		body, _ := json.Marshal(v)
		var fault protocol.Fault
		if json.Unmarshal(body, &fault) == nil && fault.Details != nil && fault.Details.Kind == "system_diagnostic" {
			return nil
		}
	}
	if raw.Result != nil {
		if message := protocol.ToolErrorMessage(*raw.Result); message != "" {
			return &message
		}
	}
	return nil
}
func (raw *rawAgentTool) progress() *protocol.ConversationProgress {
	if raw.Presentation != protocol.ToolPresentationProgress || raw.Failure != nil {
		return nil
	}
	var expected protocol.ConversationProgress
	if json.Unmarshal(raw.Arguments, &expected) != nil || !ValidAgentProgress(expected) {
		return nil
	}
	value := agentObject(raw.value())
	if len(value) != 1 {
		return nil
	}
	body, _ := json.Marshal(value["progress"])
	var actual protocol.ConversationProgress
	if json.Unmarshal(body, &actual) != nil || !reflect.DeepEqual(expected, actual) {
		return nil
	}
	return &actual
}

// ValidAgentProgress reports whether a progress snapshot is non-empty and
// within the 64 KiB text budget.
func ValidAgentProgress(value protocol.ConversationProgress) bool {
	size := 0
	if value.Title != nil {
		if strings.TrimSpace(*value.Title) == "" {
			return false
		}
		size += len(*value.Title)
	}
	if len(value.Steps) == 0 {
		return false
	}
	for _, s := range value.Steps {
		if strings.TrimSpace(s.Description) == "" {
			return false
		}
		size += len(s.Description)
	}
	return size <= 64*1024
}
func (raw *rawAgentTool) delegation(args map[string]any) protocol.ToolDetailDelegation {
	value := protocol.DefaultToolDetailDelegation()
	if v, ok := args["session"]; ok {
		body, _ := json.Marshal(v)
		var id protocol.SessionID
		if json.Unmarshal(body, &id) != nil {
			value.Invalid = true
		} else {
			value.Session = &id
		}
	}
	if v, ok := args["worktree"]; ok && v != nil {
		body, _ := json.Marshal(v)
		var id protocol.WorktreeID
		if json.Unmarshal(body, &id) != nil {
			value.Invalid = true
		} else {
			value.Worktree = &id
		}
	}
	value.Background = raw.Delegation && args["background"] == true
	return value
}

// task is the background task a call started. A command sent to the
// background, at its start or while it ran, answers with its process, whose
// id names the command's evidence.
func (raw *rawAgentTool) task() *string {
	value := raw.value()
	if agentObject(value)["kind"] != "command_started" {
		return nil
	}
	id := agentString(agentPointer(value, "/data/id"))
	if id == nil {
		return nil
	}
	if _, err := protocol.ParseRequestID(*id); err != nil {
		return nil
	}
	task := "command:" + *id
	return &task
}
func (raw *rawAgentTool) summary() (*protocol.ToolDetailSummary, error) {
	data := raw.displayData()
	revision, resultBytes, err := raw.revision(data.args)
	if err != nil {
		return nil, err
	}
	value := protocol.DefaultToolDetailSummary()
	value.Revision = revision
	result, metadata := data.result, data.metadata
	value.Resolved = raw.resolved(false, data)
	value.Failure = raw.Failure
	value.Diagnostics = raw.Failure != nil || metadata != nil && len(metadata.Diagnostics) > 0
	value.Error = raw.errorText(metadata)
	if value.Error != nil {
		clipped := agentClip(*value.Error, 1024, false)
		value.Error = &clipped
	}
	if metadata != nil {
		value.Expected = metadata.Expected
	}
	value.Progress = raw.progress()
	content := raw.content()
	visible := false
	if content != nil {
		visible = agentContentDetails(*content, result)
	} else if value.Resolved != nil && value.Resolved.Output != nil {
		out := value.Resolved.Output
		visible = out.PreviewDeferred || strings.TrimSpace(out.Preview) != "" || len(out.Notices) > 0 || len(out.Paths) > 0
		if raw.Display != nil && raw.Display.Output != nil {
			recipe := raw.Display.Output
			visible = visible || recipe.Table != nil
			if body := recipe.Body; body != nil {
				if text := agentString(agentReference(body.Text, data.args, result, nil)); text != nil {
					visible = visible || *text != "" || body.Empty != nil
				}
			}
		}
	} else if raw.Display == nil || raw.Display.Output == nil {
		literal := agentLiteral(result, true)
		visible = literal != nil && *literal != ""
	}
	summarized := raw.Presentation == protocol.ToolPresentationSummary || raw.Presentation == protocol.ToolPresentationHidden
	value.HasDetails = raw.Result != nil && (value.Diagnostics || len(raw.Images) > 0 || value.Progress != nil || !summarized && (raw.Display != nil && raw.Display.RawResult || visible))
	if content != nil {
		for index, block := range content.Blocks {
			switch block.Kind {
			case "file", "artifact":
				value.Publications = append(value.Publications, protocol.ToolDetailPublication{Index: uint64(index), Block: block})
				fallthrough
			case "card":
				value.Published = true
			}
		}
		if value.Published && value.Publications == nil {
			value.Publications = []protocol.ToolDetailPublication{}
		}
		// A publication's cards are read from its details, so a result of
		// cards alone, as present_files returns, still has them.
		value.HasDetails = value.HasDetails || value.Published && raw.Result != nil
	}
	if raw.Display != nil {
		value.Icon = raw.Display.Icon
		value.RawResult = raw.Display.RawResult
	}
	value.Images = uint64(len(raw.Images))
	if raw.Result != nil {
		value.Bytes = &resultBytes
	}
	if text := agentString(agentObject(result)["text"]); text != nil {
		n := uint64(strings.Count(*text, "\n"))
		if *text != "" && !strings.HasSuffix(*text, "\n") {
			n++
		}
		value.Lines = &n
	}
	args := agentObject(data.args)
	if path := agentString(args["path"]); path != nil && *path != "" && !strings.ContainsAny(*path, "\r\n") {
		v := agentClip(*path, 200, true)
		value.Path = &v
	}
	for _, item := range []struct {
		v    any
		dest **string
	}{{args["title"], &value.Title}, {args["skill"], &value.Resource}, {agentObject(result)["summary_id"], &value.SummaryID}} {
		if v := agentString(item.v); v != nil && strings.TrimSpace(*v) != "" {
			text := agentClip(*v, 200, true)
			*item.dest = &text
		}
	}
	value.Delegation = raw.delegation(args)
	value.Task = raw.task()
	if raw.Name == "ask_user" || raw.Name == "mcp_elicitation" || raw.Name == "plan_review" {
		// An MCP request asks with a form or a link, which the model's own
		// questions may not.
		validate := validateQuestionSpec
		if raw.Name == "mcp_elicitation" {
			validate = validateMCPSpec
		}
		var spec protocol.ConversationQuestionSpec
		if json.Unmarshal(raw.Arguments, &spec) == nil && validate(spec) == nil {
			p := &spec
			value.Question = &p
		}
	}
	if value.Resolved != nil {
		boundAgentResolved(value.Resolved)
	}
	return &value, nil
}
