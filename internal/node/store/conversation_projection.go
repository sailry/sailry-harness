package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"maps"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

type rawAgentTool struct {
	ID           *string
	Name         string
	Arguments    json.RawMessage
	Result       *json.RawMessage
	Format       canonical.ToolFormat
	Display      *protocol.ToolDisplay
	Presentation protocol.ToolPresentation
	Grouping     protocol.ToolGrouping
	Images       []protocol.ConversationImage
	Failure      *protocol.ToolFailure
	Error        *string
	Delegation   bool
	// parsed is the decoded Result, kept because a summary reads it several
	// times. The tree is read-only.
	parsed     any
	parsedFrom *json.RawMessage
}

func (raw *rawAgentTool) result() any {
	if raw.Result == nil {
		return nil
	}
	if raw.parsedFrom != raw.Result {
		raw.parsed, raw.parsedFrom = toolResultJSON(*raw.Result), raw.Result
	}
	return raw.parsed
}

func rawTool(record canonical.Record, block canonical.Block) *rawAgentTool {
	raw := &rawAgentTool{Arguments: json.RawMessage("null"), Presentation: protocol.ToolPresentationSummary, Grouping: protocol.ToolGroupingSequence, Images: []protocol.ConversationImage{}}
	switch value := block.Data.(type) {
	case *canonical.ToolRequest:
		raw.ID = &value.ID
		raw.Name = value.Name
		raw.Arguments = value.Arguments
	case *canonical.ToolResponse:
		raw.ID = &value.ID
		raw.Name = value.Name
		raw.Result = &value.Result.Value
		raw.Format = value.Format
	default:
		return nil
	}
	if p := record.Metadata.Presentation; p != nil {
		for _, name := range p.Delegations {
			if name == raw.Name {
				raw.Delegation = true
			}
		}
		if v, ok := p.Displays[raw.Name]; ok {
			raw.Display = &v
		}
		if v, ok := p.Tools[raw.Name]; ok {
			raw.Presentation = v
		}
		if v, ok := p.Groupings[raw.Name]; ok {
			raw.Grouping = v
		}
		for _, v := range p.Failures {
			if v.Index == block.Index && raw.ID != nil && v.ID == *raw.ID && v.Name == raw.Name {
				raw.Failure = &v.Failure
				if v.Message != nil {
					raw.Error = v.Message
				}
			}
		}
	}
	if raw.Display == nil {
		// A listed MCP tool's call recorded without a display reads by its
		// alias's server and tool, for every client.
		if display, ok := mcp.AliasDisplay(raw.Name); ok {
			raw.Display = &display
		}
	}
	if response, ok := block.Data.(*canonical.ToolResponse); ok && raw.Failure == nil && response.Status == canonical.ToolErrorStatus {
		raw.Failure = new(agentToolFailure(response))
	}
	return raw
}

// revisionWriter counts normalized result bytes as they enter the hash. The
// original JSON can differ in escaping, object order and duplicate keys.
type revisionWriter struct {
	hash *blake3.Hasher
	size uint64
}

func (w *revisionWriter) Write(data []byte) (int, error) {
	n, err := w.hash.Write(data)
	w.size += uint64(n)
	return n, err
}

func (raw *rawAgentTool) revision(args any) (string, uint64, error) {
	before, err := encode([]any{raw.ID, raw.Name, args})
	if err != nil {
		return "", 0, err
	}
	after, err := encode([]any{raw.Display, raw.Presentation, raw.Grouping, raw.Images, raw.Failure, raw.Error})
	if err != nil {
		return "", 0, err
	}
	// Keep the same compact JSON array without materializing its largest part.
	before[len(before)-1], after[0] = ',', ','
	h := blake3.New(32, nil)
	h.Write(before)
	result := revisionWriter{hash: h}
	if err := jsonv2.MarshalWrite(&result, raw.result(), json.DefaultOptionsV1()); err != nil {
		return "", 0, err
	}
	h.Write(after)
	var digest [32]byte
	return hex.EncodeToString(h.Sum(digest[:0])), result.size, nil
}
func (raw *rawAgentTool) part() (protocol.ConversationPart, error) {
	summary, err := raw.summary()
	if err != nil {
		return protocol.ConversationPart{}, err
	}
	if raw.Result == nil {
		return protocol.ConversationPart{Kind: "tool_call", Data: &protocol.ConversationPartToolCallPayload{ID: raw.ID, Name: raw.Name, Summary: summary, Presentation: raw.Presentation, Grouping: raw.Grouping}}, nil
	}
	return protocol.ConversationPart{Kind: "tool_result", Data: &protocol.ConversationPartToolResultPayload{ID: raw.ID, Name: raw.Name, Summary: summary, Images: raw.Images}}, nil
}
func CanonicalEntry(record canonical.Record, sequence uint64) (protocol.ConversationEntry, error) {
	return canonicalEntry(record, sequence, nil)
}
func canonicalEntry(record canonical.Record, sequence uint64, resolve func(canonical.Block) (*rawAgentTool, error)) (protocol.ConversationEntry, error) {
	value := protocol.DefaultConversationEntry()
	value.Sequence = sequence
	value.ID = record.ID
	value.Turn = record.Turn
	value.Author = record.Provenance.Author
	value.Branch = record.Provenance.Branch
	value.TimestampMs = record.Created.UnixMilli()
	if record.Provenance.Author == "system" && (record.Kind == "configuration" || record.Metadata.Context != nil && record.Metadata.Context.Captured) {
		return value, nil
	}
	message := record.Message()
	if message != nil {
		skip := uint64(0)
		if input := record.Metadata.Input; input != nil {
			if len(input.References) > 0 {
				skip++
			}
		}
		for i := skip; i < message.PartCount; i++ {
			if input := record.Metadata.Input; input != nil && ((input.CapabilityPart != nil && i == *input.CapabilityPart) || (input.NoticePart != nil && i == *input.NoticePart) || (input.ContextPart != nil && i == *input.ContextPart)) {
				continue
			}
			var block *canonical.Block
			for index := range message.Content {
				if message.Content[index].Index == i {
					block = &message.Content[index]
					break
				}
			}
			if block == nil {
				value.Parts = append(value.Parts, resourcePart(map[string]any{"type": "provider_context"}))
				continue
			}
			if redundantErrorText(message, *block) {
				continue
			}
			var part protocol.ConversationPart
			switch v := block.Data.(type) {
			case *canonical.TextContent:
				if p := record.Metadata.Presentation; p != nil && value.Author == "assistant" && message.Role == canonical.Assistant {
					value.Speaker = p.Speaker
					if p.SpeakerRole != nil {
						id := *p.SpeakerRole
						value.SpeakerRole = &id
					}
				}
				part = protocol.ConversationPart{Kind: "text", Data: v.Text}
			case *canonical.Thinking:
				part = protocol.ConversationPart{Kind: "thinking", Data: v.Text}
			case *canonical.RedactedThinking:
				part = resourcePart(map[string]any{"type": "provider_context"})
			case *canonical.AssetContent:
				part = resourcePart(map[string]any{"type": block.Kind, "mime_type": v.Asset.Mime, "size": v.Asset.Size, "uri": v.Asset.URI})
			case *canonical.FileContent:
				part = resourcePart(map[string]any{"file_uri": v.File.URI, "mime_type": v.File.Mime})
			case *canonical.ToolRequest, *canonical.ToolResponse:
				// The request may already be on screen. Preserve its result slot
				// without sending an error summary or advertising tool details.
				if response, ok := v.(*canonical.ToolResponse); ok && response.SteeredBeforeStart() {
					part = resourcePart(map[string]any{"type": "tool_skipped", "id": response.ID, "name": response.Name})
					break
				}
				var raw *rawAgentTool
				var err error
				if resolve == nil {
					raw = rawTool(record, *block)
				} else {
					raw, err = resolve(*block)
					if err != nil {
						return value, err
					}
				}
				part, err = raw.part()
				if err != nil {
					return value, err
				}
			default:
				continue
			}
			value.Parts = append(value.Parts, part)
		}
		// The output limit ended this reply. One that requested tools goes on
		// to their results, so only an answer cut short says so.
		if runtime := record.Metadata.Runtime; runtime != nil && runtime.OutputLimitReached && !slices.ContainsFunc(message.Content, func(block canonical.Block) bool {
			_, call := block.Data.(*canonical.ToolRequest)
			return call
		}) {
			value.Parts = append(value.Parts, resourcePart(map[string]any{"type": "output_limit"}))
		}
		if message.Usage != nil {
			u := message.Usage
			value.Usage = &protocol.ConversationUsage{Input: optionalUint(u.Input), Output: optionalUint(u.Output), CachedInput: optionalUint(u.CacheRead), Reasoning: optionalUint(u.Reasoning)}
		}
		value.Citations = projectSources(message)
		value.SearchSuggestions = message.Sources.SearchSuggestions
	}
	if runtime := record.Metadata.Runtime; runtime != nil && runtime.Notes != nil && runtime.Notes.TurnLimit {
		value.Parts = append(value.Parts, resourcePart(map[string]any{"type": "turn_limit"}))
	}
	if record.Kind == "compaction" {
		if c, ok := record.Data.(*canonical.Compaction); ok {
			text := []string{}
			for _, b := range c.Summary.Content {
				if t, ok := b.Data.(*canonical.TextContent); ok {
					text = append(text, t.Text)
				}
			}
			value.Parts = append(value.Parts, protocol.ConversationPart{Kind: "compaction", Data: strings.Join(text, "\n")})
		}
	}
	if record.Metadata.Input != nil {
		value.ExternalSender = record.Metadata.Input.ExternalSender
		if record.Metadata.Input.TurnOrigin != nil {
			origin := *record.Metadata.Input.TurnOrigin
			origin.Locales = maps.Clone(origin.Locales)
			value.TurnOrigin = &origin
		}
		for _, ref := range record.Metadata.Input.References {
			value.Parts = append(value.Parts, protocol.ConversationPart{Kind: "reference", Data: ref})
		}
	}
	if p := record.Metadata.Presentation; p != nil {
		if speaker, result := record.AddressedChildReply(); result != nil {
			text := *result.Response
			if result.ResponseTruncated {
				text += "\n\n..."
			}
			value.Speaker = speaker
			if p.SpeakerRole != nil {
				id := *p.SpeakerRole
				value.SpeakerRole = &id
			}
			value.Parts = append(value.Parts, protocol.ConversationPart{Kind: "text", Data: text})
		}
		for _, failure := range p.Failures {
			value.Parts = append(value.Parts, resourcePart(map[string]any{"type": "tool_failed", "index": failure.Index, "id": failure.ID, "name": failure.Name, "failure": failure.Failure}))
		}
	}
	if c := record.Metadata.Compaction; c != nil && c.Failure != nil {
		value.Parts = append(value.Parts, resourcePart(map[string]any{"type": "compaction_failure", "failure": c.Failure}))
	}
	if execution := record.Metadata.Execution; execution != nil {
		if execution.Retry != nil {
			body, _ := encode(execution.Retry)
			var object map[string]json.RawMessage
			_ = json.Unmarshal(body, &object)
			object["type"] = json.RawMessage(`"model_retry"`)
			// Records identify attempts; the observation identifies their shared request.
			if execution.Observation != nil {
				object["id"], _ = encode(execution.Observation.ID)
			}
			value.Parts = append(value.Parts, resourcePart(object))
		}
		if execution.ToolStarted != nil {
			value.Parts = append(value.Parts, resourcePart(map[string]any{"type": "tool_started", "id": execution.ToolStarted.ID, "name": execution.ToolStarted.Name}))
		}
	}
	parts, err := reviewParts(record)
	if err != nil {
		return value, err
	}
	value.Parts = append(value.Parts, parts...)
	return value, nil
}

// Earlier failures copied their structured diagnostic into assistant text.
// Suppress only that exact duplicate without changing canonical history.
func redundantErrorText(message *canonical.Message, block canonical.Block) bool {
	text, ok := block.Data.(*canonical.TextContent)
	return ok && message.Error != nil && text.Text == message.Error.Message
}

func optionalUint(v *uint64) uint64 {
	if v == nil {
		return 0
	}
	return *v
}
func resourcePart(v any) protocol.ConversationPart {
	b, _ := encode(v)
	return protocol.ConversationPart{Kind: "resource", Data: json.RawMessage(b)}
}

// projectStoredEntry resolves a record's tool responses together when no page
// supplies requests, so its turn is read once rather than once per response.
func projectStoredEntry(ctx context.Context, db *sql.Conn, record canonical.Record, sequence uint64, requests toolRequests) (protocol.ConversationEntry, error) {
	if requests == nil {
		requests = recordToolRequests(record)
	}
	entry, err := canonicalEntry(record, sequence, func(block canonical.Block) (*rawAgentTool, error) {
		return storedAgentTool(ctx, db, record, sequence, block, requests)
	})
	if err != nil {
		return entry, err
	}
	message := record.Message()
	if message == nil || len(entry.Parts) == 0 {
		return entry, nil
	}
	skip := uint64(0)
	if input := record.Metadata.Input; input != nil {
		if len(input.References) > 0 {
			skip++
		}
	}
	position := 0
parts:
	for i := skip; i < message.PartCount; i++ {
		if input := record.Metadata.Input; input != nil && ((input.CapabilityPart != nil && i == *input.CapabilityPart) || (input.NoticePart != nil && i == *input.NoticePart) || (input.ContextPart != nil && i == *input.ContextPart)) {
			continue
		}
		for _, block := range message.Content {
			if block.Index != i {
				continue
			}
			if redundantErrorText(message, block) {
				continue parts
			}
			if file, ok := block.Data.(*canonical.FileContent); ok && strings.HasPrefix(file.File.URI, "sailry-attachment://") {
				id, err := protocol.ParseAttachmentID(strings.TrimPrefix(file.File.URI, "sailry-attachment://"))
				if err != nil {
					return entry, err
				}
				attachment, err := GetTurnAttachment(ctx, db, record.Turn, id)
				if err != nil {
					return entry, err
				}
				entry.Parts[position] = protocol.ConversationPart{Kind: "attachment", Data: attachment}
				continue
			}
			if block.Kind != "image" {
				continue
			}
			asset, ok := block.Data.(*canonical.AssetContent)
			if !ok || !supportedAgentImage(asset.Asset) {
				return entry, invalid("invalid image in canonical history")
			}
			run, e := ReadAgentRun(ctx, db, record.Turn)
			if e != nil {
				return entry, e
			}
			image, e := describeAgentImage(record.Turn, run.Worktree, record.ID, i, 0, asset.Asset)
			if e != nil {
				return entry, e
			}
			entry.Parts[position] = protocol.ConversationPart{Kind: "image", Data: &image}
		}
		position++
	}
	return entry, nil
}
