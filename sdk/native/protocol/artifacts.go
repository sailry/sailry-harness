package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type (
	ArtifactID                  = protocol.ArtifactID
	ArtifactKind                = protocol.ArtifactKind
	ArtifactSummary             = protocol.ArtifactSummary
	ArtifactPage                = protocol.ArtifactPage
	CommandListArtifactsPayload = protocol.CommandListArtifactsPayload
)

const (
	ArtifactKindDocument = protocol.ArtifactKindDocument
	ArtifactKindPreview  = protocol.ArtifactKindPreview
)
