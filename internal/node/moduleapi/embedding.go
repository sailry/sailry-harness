package moduleapi

import "context"

// EmbeddingInput distinguishes background indexing from interactive search.
type EmbeddingInput string

const (
	EmbeddingDocument EmbeddingInput = "document"
	EmbeddingQuery    EmbeddingInput = "query"
)

// EmbeddingModel replaces the implementation of a registered embedding ID.
// Revision identifies the weights and encoding policy. Tokenizer identifies
// the tokenizer revision and chunking conventions. Change either when its
// output changes so existing vectors are rebuilt before reuse.
type EmbeddingModel struct {
	ID, Revision, Tokenizer string
	Dimension               int
}

// EmbeddingProvider is an optional capability of one explicitly selected
// native module. It does not select a model or enable semantic indexing.
// EmbeddingModel is immutable for the lifetime of the Node. Implementations
// must support concurrent calls and respect cancellation.
//
// AllowEmbedding must explicitly authorize each use before any text is
// released, including tokenization. A host using an external service must
// require separate consent for sending background documents and queries.
// Do not retain inputs. Return caller-owned outputs in input order.
// Offsets are ordered, half-open UTF-8 byte ranges in the original document.
// Embed receives up to four texts and returns Dimension finite values per text.
type EmbeddingProvider interface {
	EmbeddingModel() EmbeddingModel
	AllowEmbedding(context.Context, EmbeddingInput) bool
	EmbeddingOffsets(context.Context, string) ([][2]int, error)
	Embed(context.Context, EmbeddingInput, []string) ([][]float32, error)
}
