package api

import (
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// AIAdapter allows a native Module to implement a provider-specific wire
// format. A user selects it by setting the binding adapter to "module:<id>".
type AIAdapter = moduleapi.AIAdapter
type AIHTTPInput = moduleapi.AIHTTPInput
type AIHTTPOutput = moduleapi.AIHTTPOutput
type AIBinding = protocol.AIBinding
type AIDriver = protocol.AIDriver
type AIRequest = protocol.AIRequest
type AIResult = protocol.AIResult
type AICapability = protocol.AICapability

type AIUsage = protocol.AIUsage

const (
	AIVision        = protocol.AIVision
	AIImage         = protocol.AIImage
	AIVideo         = protocol.AIVideo
	AIOCR           = protocol.AIOCR
	AITranscription = protocol.AITranscription
	AISpeech        = protocol.AISpeech
	AIEmbedding     = protocol.AIEmbedding
	AIRerank        = protocol.AIRerank
	AIDecision      = protocol.AIDecision
)
