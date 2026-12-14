//go:build !sailry_with_onnx || sailry_no_onnx

package node

import "github.com/sailry/sailry-harness/internal/localmodels"

func registerEmbedding(localmodels.Capabilities) {}
