package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// KnowledgeEmbeddingID keeps provider details out of shared progress. The
// prefix cannot collide with a local model ID. Unrelated AI settings edits
// do not require a rebuild, but changing adapters, options or channels does.
func KnowledgeEmbeddingID(ctx context.Context, binding protocol.AIBinding) string {
	user, ok := UserFromContext(ctx)
	if !ok || user.State != "active" || !binding.AllowBackground || binding.Dimension <= 0 || binding.Dimension > math.MaxUint16 || binding.ProviderRevision == 0 {
		return ""
	}
	if captured, ok := CapturedUserFromContext(ctx); ok && captured != user.ID {
		return ""
	}
	data, _ := json.Marshal([]any{user.ID, binding})
	return fmt.Sprintf("ai:%d:%x", binding.Dimension, sha256.Sum256(data))
}

// KnowledgeEmbeddingDimension lets a reader check a citation against its
// indexed model without access to the owner's AI account.
func KnowledgeEmbeddingDimension(id string) (int, bool) {
	raw, ok := strings.CutPrefix(id, "ai:")
	if !ok {
		return 0, false
	}
	dimension, digest, ok := strings.Cut(raw, ":")
	n, err := strconv.ParseUint(dimension, 10, 16)
	return int(n), ok && len(digest) == 2*sha256.Size && err == nil && n != 0
}
