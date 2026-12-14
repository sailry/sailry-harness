package api_test

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sailry/sailry-harness/sdk/native/node/api"
)

const extract api.AICapability = "acme.extract"

type extractor struct{}

func (extractor) AIManifest() api.AIDriver {
	return api.AIDriver{
		Label:        "Example extractor",
		Capabilities: []api.AICapability{extract},
		Models:       map[api.AICapability][]string{extract: {"extract-v1"}},
		Schema:       json.RawMessage(`{"type":"object","properties":{"language":{"title":"Language","type":"string","enum":["en","zh"]}},"additionalProperties":false}`),
	}
}
func (extractor) PrepareAI(_ context.Context, b api.AIBinding, r api.AIRequest) (api.AIHTTPInput, error) {
	options := json.RawMessage(b.Options)
	if len(options) == 0 {
		options = json.RawMessage(`{}`)
	}
	body, err := json.Marshal(map[string]any{"model": b.Model, "options": options, "document": r.Input})
	return api.AIHTTPInput{Path: "/extract", ContentType: "application/json", Body: body}, err
}
func (extractor) DecodeAI(_ context.Context, _ api.AIBinding, _ api.AIRequest, out api.AIHTTPOutput) (api.AIResult, error) {
	var obj struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(out.Body, &obj); err != nil {
		return api.AIResult{}, err
	}
	return api.AIResult{Output: obj.Result}, nil
}

func ExampleAIExtension() {
	feature := api.AIExtension("document-tools", api.AICapabilitySpec{
		ID: extract, Label: "Document extraction",
		Input:  json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
		Output: json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"}},"required":["title"]}`),
	})
	driver := api.AIDriverModule("example-codec", extractor{})
	assembly := api.Assembly{Modules: []api.Module{feature, driver}}
	fmt.Println(assembly.Modules[0].ID(), assembly.Modules[1].ID())
	// Output: document-tools example-codec
}
