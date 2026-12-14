//go:build sailry_with_onnx && !sailry_no_onnx

package node

import (
	"context"

	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/localmodels/embedding"
	"github.com/sailry/sailry-harness/internal/localmodels/onnx"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func registerEmbedding(caps localmodels.Capabilities) {
	caps[protocol.ModelsKindEmbedding] = localmodels.Capability{
		Load: func(resource localmodels.Resource, _ bool) (localmodels.Engine, error) {
			engine, err := embedding.Load(resource.Definition, resource.Directory)
			if err != nil {
				return localmodels.Engine{}, err
			}
			return localmodels.Engine{Value: engine, Release: engine.Close}, nil
		},
		Available: onnx.Available,
		// An installation encodes one text with each prefix.
		Probe: func(_ context.Context, engine any) error {
			for _, input := range []embedding.Input{embedding.Query, embedding.Document} {
				if _, err := engine.(*embedding.Engine).Encode(input, []string{"Model compatibility check"}); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
