package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ReadAISettings returns only the authenticated user's references and policy.
// Never serialize the resolved channel or any authorization with a binding.
func ReadAISettings(ctx context.Context, db *sql.Conn) (protocol.AISettings, error) {
	settings, err := readPersonalSetting[protocol.AISettings](ctx, db, "ai")
	if err != nil || settings == nil {
		return protocol.DefaultAISettings(), err
	}
	return *settings, nil
}

// SaveAISettings compares revisions in the caller's write transaction.
// Keep unchanged, temporarily unavailable bindings so one missing channel
// never prevents removal or configuration of a different one.
func SaveAISettings(ctx context.Context, db *sql.Conn, input protocol.AISettings) (protocol.AISettings, error) {
	current, err := ReadAISettings(ctx, db)
	if err != nil {
		return protocol.AISettings{}, err
	}
	if current.Revision != input.Revision {
		return protocol.AISettings{}, fault(protocol.ErrorCodeRevisionConflict, "AI settings changed")
	}
	saved := protocol.DefaultAISettings()
	saved.Revision, err = nextRevision(current.Revision)
	if err != nil {
		return protocol.AISettings{}, invalid("AI settings revision exhausted")
	}
	for kind, b := range input.Bindings {
		if previous, ok := current.Bindings[kind]; !ok || previous != b {
			p, err := CaptureAIProvider(ctx, db, kind, b)
			if err != nil {
				return protocol.AISettings{}, err
			}
			b.ProviderRevision = p.Revision
		}
		saved.Bindings[kind] = b
	}
	body, err := encode(saved)
	if err != nil {
		return protocol.AISettings{}, err
	}
	return saved, writePersonalSetting(ctx, db, "ai", body)
}

func ValidateAIBinding(ctx context.Context, db *sql.Conn, kind protocol.AICapability, b protocol.AIBinding) error {
	_, err := CaptureAIProvider(ctx, db, kind, b)
	return err
}

func validAIName(s string) bool {
	return s != "" && len(s) <= 256 && utf8.ValidString(s) && strings.TrimSpace(s) == s && !strings.ContainsFunc(s, unicode.IsControl)
}

// CaptureAIProvider enforces owner scope, availability and admission rules.
// A personal API-key account can refer to models outside its chat catalog.
// This local projection never changes the saved provider's model list.
func CaptureAIProvider(ctx context.Context, db *sql.Conn, kind protocol.AICapability, b protocol.AIBinding) (protocol.ConversationProvider, error) {
	var empty protocol.ConversationProvider
	custom := strings.HasPrefix(b.Adapter, "module:")
	if !kind.Valid() {
		return empty, invalid("invalid AI capability")
	}
	switch kind {
	case protocol.AIOCR, protocol.AITranscription, protocol.AISpeech, protocol.AIEmbedding, protocol.AIRerank, protocol.AIDecision:
	default:
		if !custom {
			return empty, invalid("AI capability requires a module adapter")
		}
	}
	if b.Options != "" && (!custom || len(b.Options) > 16<<10 || !json.Valid([]byte(b.Options)) || !strings.HasPrefix(strings.TrimSpace(b.Options), "{")) {
		return empty, invalid("invalid AI adapter options")
	}
	if b.Provider == (protocol.ProviderID{}) || !validAIName(b.Model) || b.Voice != "" && (kind != protocol.AISpeech || !validAIName(b.Voice)) || b.Dimension < 0 || b.Dimension > math.MaxUint16 || b.Dimension != 0 && kind != protocol.AIEmbedding {
		return empty, invalid("invalid AI model binding")
	}
	saved, err := readProviderConfiguration(ctx, db, b.Provider)
	if err != nil {
		return empty, err
	}
	if saved == nil || !saved.Listed || saved.Provider == nil || !saved.Provider.Enabled {
		return empty, fault(protocol.ErrorCodeNotConfigured, "AI provider is unavailable")
	}
	p, err := CaptureProvider(ctx, db, *saved.Provider)
	if err != nil {
		return empty, fault(protocol.ErrorCodeNotConfigured, "AI provider configuration is unavailable")
	}
	if b.ProviderRevision != 0 && p.Revision != b.ProviderRevision {
		return empty, fault(protocol.ErrorCodeRevisionConflict, "AI provider changed")
	}
	gemini := p.Api == protocol.ConversationModelApiGemini
	switch b.Adapter {
	case "", "auto", "openai", "siliconflow", "gemini":
		if b.Adapter == "gemini" && !gemini || gemini && (b.Adapter == "openai" || b.Adapter == "siliconflow" || kind == protocol.AIRerank) {
			return empty, invalid("AI adapter does not match provider or capability")
		}
		if !p.Api.SupportsAI(kind) {
			return empty, invalid("AI provider requires a compatible adapter")
		}
	default:
		id, found := strings.CutPrefix(b.Adapter, "module:")
		if !found || !validAIName(id) {
			return empty, invalid("unknown AI adapter")
		}
	}
	for _, entry := range p.Models {
		if entry.ID == b.Model {
			if !custom && kind == protocol.AISpeech && entry.MusicOnly() {
				return empty, invalid("music model does not support speech synthesis")
			}
			if entry.Locked {
				return empty, fault(protocol.ErrorCodePermissionDenied, "AI model is locked")
			}
			return p, nil
		}
	}
	if p.ManagedSource != "" || p.Authentication != protocol.AuthenticationApiKey || p.Source != nil {
		return empty, fault(protocol.ErrorCodeNotConfigured, "AI model is not available on this account")
	}
	p.Models = nil
	return p, nil
}
