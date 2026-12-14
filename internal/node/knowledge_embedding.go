//go:build !sailry_no_knowledge

package node

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/sailry/sailry-harness/internal/localmodels"
	knowledgeservice "github.com/sailry/sailry-harness/internal/node/knowledge/service"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// configureKnowledgeEmbedding preserves collection pins and local registry
// choices. Only an unpinned collection can use an authorized remote encoder.
// Never mix another encoder into a failed batch.
func (node *Node) configureKnowledgeEmbedding(options *knowledgeOptions) error {
	options.RemoteEmbedding = node.knowledgeAIEmbedding
	provider, owner, err := activeInferenceProvider[moduleapi.EmbeddingProvider](node, "knowledge embedding")
	if err != nil {
		return err
	}
	if provider == nil {
		return nil
	}
	model := provider.EmbeddingModel()
	if !localmodels.ValidID(model.ID) || strings.TrimSpace(model.Revision) == "" || strings.TrimSpace(model.Tokenizer) == "" || model.Dimension <= 0 || model.Dimension > math.MaxUint16 {
		return fmt.Errorf("invalid native embedding model declaration")
	}
	local := *options
	if _, _, found := local.Dimension(model.ID); !found {
		return fmt.Errorf("unregistered native embedding model %q", model.ID)
	}
	descriptor, _ := json.Marshal([]any{owner, model})
	identity := fmt.Sprintf("native-%x", sha256.Sum256(descriptor))
	options.Dimension = func(id string) (int, string, bool) {
		if id != model.ID {
			return local.Dimension(id)
		}
		return model.Dimension, identity, true
	}
	options.Installed = func() (map[string]bool, error) {
		models, err := local.Installed()
		if err != nil {
			return nil, err
		}
		models[model.ID] = true
		return models, nil
	}
	allow := func(ctx context.Context, choice protocol.ModelsLocalChoice, input moduleapi.EmbeddingInput) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !localmodels.SameChoice(choice, local.Choice()) {
			return &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "embedding selection changed"}
		}
		if !provider.AllowEmbedding(ctx, input) {
			return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "embedding access denied"}
		}
		return ctx.Err()
	}
	// Provider errors may include private input or remote response bodies.
	failed := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "native embedding failed"}
	}
	options.Offsets = func(ctx context.Context, id string, choice protocol.ModelsLocalChoice, text string) ([][2]int, error) {
		if id != model.ID {
			return local.Offsets(ctx, id, choice, text)
		}
		if err := allow(ctx, choice, moduleapi.EmbeddingDocument); err != nil {
			return nil, err
		}
		offsets, err := provider.EmbeddingOffsets(ctx, text)
		if err != nil || ctx.Err() != nil || (len(offsets) == 0 && strings.TrimSpace(text) != "") {
			return nil, failed(ctx)
		}
		// knowledge.Split validates monotonicity and UTF-8 boundaries.
		return offsets, nil
	}
	options.Encode = func(ctx context.Context, id string, choice protocol.ModelsLocalChoice, texts []string, query bool) ([][]float32, error) {
		if id != model.ID {
			return local.Encode(ctx, id, choice, texts, query)
		}
		if len(texts) == 0 || len(texts) > 4 {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid embedding batch size"}
		}
		input := moduleapi.EmbeddingDocument
		if query {
			input = moduleapi.EmbeddingQuery
		}
		if err := allow(ctx, choice, input); err != nil {
			return nil, err
		}
		vectors, err := provider.Embed(ctx, input, texts)
		if err != nil || ctx.Err() != nil || len(vectors) != len(texts) {
			return nil, failed(ctx)
		}
		for _, v := range vectors {
			if len(v) != model.Dimension {
				return nil, failed(ctx)
			}
			for _, component := range v {
				if math.IsInf(float64(component), 0) || math.IsNaN(float64(component)) {
					return nil, failed(ctx)
				}
			}
		}
		return vectors, nil
	}
	return nil
}

// knowledgeAIEmbedding captures one authenticated route per indexing pass or
// query. Documents require background consent even if the caller can perform
// interactive AI requests.
func (node *Node) knowledgeAIEmbedding(ctx context.Context) (*knowledgeservice.RemoteEmbedding, error) {
	if !node.hasAICapability(protocol.AIEmbedding) {
		return nil, nil
	}
	user, ok := store.UserFromContext(ctx)
	if !ok || user.State != "active" {
		return nil, nil
	}
	settings, err := node.inferenceSettings(ctx)
	if err != nil {
		return nil, err
	}
	binding := settings.Bindings[protocol.AIEmbedding]
	id := store.KnowledgeEmbeddingID(ctx, binding)
	if id == "" {
		return nil, nil
	}
	remote := &knowledgeservice.RemoteEmbedding{Model: id, Dimension: binding.Dimension, Owner: user.ID}
	remote.Encode = func(ctx context.Context, texts []string, query bool) ([][]float32, error) {
		if store.KnowledgeEmbeddingID(ctx, binding) != id {
			return nil, permissionDenied()
		}
		request := protocol.AIRequest{Capability: protocol.AIEmbedding, Dimension: remote.Dimension, ExpectedRevision: &settings.Revision, Texts: texts, Query: query}
		result, err := node.runAI(ctx, request, !query)
		if err != nil {
			return nil, err
		}
		// Settings or authorization can change while the response is in flight.
		if _, _, _, err := node.resolveAIRoute(ctx, protocol.AIEmbedding, &settings.Revision, !query); err != nil {
			return nil, err
		}
		return result.Vectors, nil
	}
	return remote, nil
}
