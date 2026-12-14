package node

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func aiManifest(id string, adapter moduleapi.AIAdapter) (protocol.AIDriver, *jsonschema.Schema, bool) {
	d := adapter.AIManifest()
	d.ID = "module:" + id
	if strings.TrimSpace(d.Label) == "" || len(d.Label) > 128 || len(d.Capabilities) == 0 || len(d.Capabilities) > 64 {
		return protocol.AIDriver{}, nil, false
	}
	for i, c := range d.Capabilities {
		if !c.Valid() || slices.Contains(d.Capabilities[:i], c) {
			return protocol.AIDriver{}, nil, false
		}
	}
	for k, names := range d.Models {
		if !slices.Contains(d.Capabilities, k) || len(names) > 64 {
			return protocol.AIDriver{}, nil, false
		}
		for _, name := range names {
			if strings.TrimSpace(name) == "" || len(name) > 256 {
				return protocol.AIDriver{}, nil, false
			}
		}
	}
	if len(d.Schema) == 0 {
		return d, nil, true
	}
	schema, ok := compileAISchema(d.Schema, true)
	return d, schema, ok
}

// Do not resolve remote or filesystem references in a module declaration.
func compileAISchema(raw json.RawMessage, binding bool) (*jsonschema.Schema, bool) {
	var document any
	if len(raw) > 16<<10 || json.Unmarshal(raw, &document) != nil {
		return nil, false
	}
	if binding {
		object, ok := document.(map[string]any)
		if !ok || object["type"] != "object" {
			return nil, false
		}
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	const location = "urn:sailry:ai:schema"
	if err := compiler.AddResource(location, document); err != nil {
		return nil, false
	}
	schema, err := compiler.Compile(location)
	return schema, err == nil
}

func validateAIPayload(raw, value json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	schema, ok := compileAISchema(raw, false)
	var v any
	return ok && json.Unmarshal(value, &v) == nil && schema.Validate(v) == nil
}

// aiDrivers lists installed wire adapters. Provider catalogs own the selectable models.
func (node *Node) aiDrivers(kinds []protocol.AICapability) []protocol.AIDriver {
	if len(kinds) == 0 {
		return nil
	}
	var drivers []protocol.AIDriver
	for _, codec := range []struct {
		id, label string
		api       protocol.ConversationModelApi
	}{
		{"openai", "OpenAI compatible", protocol.ConversationModelApiChatCompletions},
		{"gemini", "Gemini", protocol.ConversationModelApiGemini},
	} {
		d := protocol.AIDriver{ID: codec.id, Label: codec.label}
		for _, k := range kinds {
			if codec.api.SupportsAI(k) {
				d.Capabilities = append(d.Capabilities, k)
			}
		}
		if len(d.Capabilities) > 0 {
			drivers = append(drivers, d)
		}
	}
	for _, m := range node.modules.Modules {
		a, ok := m.(moduleapi.AIAdapter)
		if !ok || !node.moduleActive(m) {
			continue
		}
		if d, _, ok := aiManifest(m.ID(), a); ok {
			drivers = append(drivers, d)
		}
	}
	enabled := drivers[:0]
	for _, d := range drivers {
		d.Capabilities = slices.DeleteFunc(slices.Clone(d.Capabilities), func(c protocol.AICapability) bool { return !slices.Contains(kinds, c) })
		if len(d.Capabilities) == 0 {
			continue
		}
		models := map[protocol.AICapability][]string{}
		for _, k := range d.Capabilities {
			if choices := d.Models[k]; len(choices) > 0 {
				models[k] = slices.Clone(choices)
			}
		}
		d.Models = models
		enabled = append(enabled, d)
	}
	return enabled
}
