package api

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

// EmbeddingProvider can be implemented by one active native Module to serve
// an existing knowledge model selection, including in sailry_no_onnx builds.
type EmbeddingProvider = moduleapi.EmbeddingProvider
type EmbeddingModel = moduleapi.EmbeddingModel
type EmbeddingInput = moduleapi.EmbeddingInput

const (
	EmbeddingDocument = moduleapi.EmbeddingDocument
	EmbeddingQuery    = moduleapi.EmbeddingQuery
)
