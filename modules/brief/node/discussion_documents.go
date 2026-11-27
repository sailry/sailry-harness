package briefnode

import (
	"context"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/agent/prompt"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const discussionDocumentInstruction = `Use an HTML document when the user requests or accepts one. For a complex development, design or refactor plan, give the full plain-text plan in the conversation first, then offer an HTML version once and wait for acceptance. Write a fragment for the document's main content; omit the page wrapper, scripts, styles, event handlers and external resources. The returned card already delivers the document. Do not invent a file path, duplicate the card with a link or repeat the full HTML. A document does not authorize execution.`

func (module) DiscussionDocumentTools(_ context.Context, host moduleapi.Host, inv *store.AgentInvocation) ([]engine.Tool, error) {
	if !inv.Session.IsSailryBotDiscussion() {
		return nil, nil
	}
	catalog, err := loadCatalog()
	if err != nil {
		return nil, err
	}
	var tools []engine.Tool
	for _, spec := range catalog.Tools {
		switch spec.Operation {
		case protocol.ToolOperationWriteArtifact:
			spec.Description = "Create or revise a sanitized HTML document requested or accepted by the user in this conversation. Supply title, optional short summary, and the HTML fragment for the main content. Omit id and expected_revision to create. To revise, read the latest document and supply its exact id and revision; if it changed, read it again and reconcile before retrying. Returns a document card, not a file."
			spec.Parameters, err = discussionWriteParameters(spec.Parameters)
			if err != nil {
				return nil, err
			}
		case protocol.ToolOperationReadArtifact:
			spec.Description = "Read a document's HTML fragment and metadata in this conversation. Omit revision for the latest version. A historical read does not establish the current revision for a write."
		case protocol.ToolOperationListArtifacts:
			spec.Description = "List documents owned by this conversation without reading their HTML. Pass the returned next_after as after for another page."
		default:
			continue
		}
		spec.Initial, spec.LegacyPackage = true, ""
		tool, err := host.WorkspaceTool(inv, moduleapi.WorkspaceToolConfig{
			Spec:            spec,
			ArtifactPackage: ArtifactReference(),
			TurnInstruction: prompt.Part{Key: "discussion_documents", Text: discussionDocumentInstruction},
		})
		if err != nil {
			return nil, err
		}
		tools = append(tools, tool)
	}
	return tools, nil
}

func discussionWriteParameters(raw json.RawMessage) (json.RawMessage, error) {
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(schema["properties"], &properties); err != nil {
		return nil, err
	}
	properties["kind"] = json.RawMessage(`{"type":"string","enum":["document"],"default":"document"}`)
	encoded, err := json.Marshal(properties)
	if err != nil {
		return nil, err
	}
	schema["properties"] = encoded
	return json.Marshal(schema)
}
