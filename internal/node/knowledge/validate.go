package knowledge

import (
	"github.com/sailry/sailry-harness/internal/node/knowledge/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	DefaultLimit   = contract.DefaultLimit
	PageLimit      = contract.PageLimit
	CitationLimit  = contract.CitationLimit
	MaxPrefixBytes = contract.MaxPrefixBytes
)

func ValidateDefinition(definition protocol.KnowledgeDefinition) error {
	return contract.ValidateDefinition(definition)
}
func ValidateQuery(query protocol.KnowledgeQuery) error { return contract.ValidateQuery(query) }
func Hash(value string) bool                            { return contract.Hash(value) }
func ValidateCitation(request protocol.KnowledgeCitationRequest) error {
	return contract.ValidateCitation(request)
}
func CitationURL(citation protocol.KnowledgeCitation) string { return contract.CitationURL(citation) }
