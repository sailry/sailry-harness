package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// mediaKinds lists the purposes a model can be assigned to, in display order.
var mediaKinds = []protocol.MediaKind{protocol.MediaKindVision, protocol.MediaKindImage, protocol.MediaKindVideo, protocol.MediaKindSpeech}

type MediaAssignment = contract.MediaAssignment
type MediaCapture = contract.MediaCapture

// ReadMediaSettings returns the saved bindings and names every bound purpose
// whose model cannot run now.
func ReadMediaSettings(ctx context.Context, db *sql.Conn) (protocol.MediaSettings, error) {
	saved, err := readPersonalSetting[protocol.MediaSettings](ctx, db, "media")
	if err != nil || saved == nil {
		return protocol.DefaultMediaSettings(), err
	}
	capture, err := captureMedia(ctx, db, *saved)
	if err != nil {
		return protocol.DefaultMediaSettings(), err
	}
	saved.Unavailable = nil
	for _, kind := range mediaKinds {
		if assignment, bound := capture[kind]; bound && assignment.Provider == nil {
			saved.Unavailable = append(saved.Unavailable, kind)
		}
	}
	return *saved, nil
}

// CapturePinnedSpeech checks both routing layers in the same read as the
// provider capture. No credentials or unrelated media models are resolved.
func CapturePinnedSpeech(ctx context.Context, db *sql.Conn, expected protocol.SpeechBindingPin) (MediaCapture, error) {
	ai, err := ReadAISettings(ctx, db)
	if err != nil {
		return nil, err
	}
	conflict := func() error { return fault(protocol.ErrorCodeRevisionConflict, "speech configuration changed") }
	if _, bound := ai.Bindings[protocol.AISpeech]; bound || ai.Revision != expected.AIRevision {
		return nil, conflict()
	}
	media, err := readPersonalSetting[protocol.MediaSettings](ctx, db, "media")
	if err != nil {
		return nil, err
	}
	if media == nil || media.Revision != expected.MediaRevision {
		return nil, conflict()
	}
	b := media.Bindings[protocol.MediaKindSpeech]
	if b == nil || b.Provider != expected.Provider || b.Model != expected.Model {
		return nil, conflict()
	}
	provider, _, err := MediaProvider(ctx, db, protocol.MediaKindSpeech, *b)
	if err != nil {
		return nil, err
	}
	if provider == nil || provider.ID != expected.Provider || provider.Revision != expected.ProviderRevision {
		return nil, conflict()
	}
	return MediaCapture{protocol.MediaKindSpeech: {Model: b.Model, Provider: provider}}, nil
}

// CaptureMedia freezes the per-purpose assignments for one admitted turn.
func CaptureMedia(ctx context.Context, db *sql.Conn) (MediaCapture, error) {
	saved, err := readPersonalSetting[protocol.MediaSettings](ctx, db, "media")
	if err != nil {
		return nil, err
	}
	capture := MediaCapture{}
	if saved != nil {
		capture, err = captureMedia(ctx, db, *saved)
		if err != nil {
			return nil, err
		}
	}
	ai, err := ReadAISettings(ctx, db)
	if err != nil {
		return nil, err
	}
	for _, kind := range []protocol.MediaKind{protocol.MediaKindVision, protocol.MediaKindImage, protocol.MediaKindVideo} {
		k := protocol.AICapability(kind)
		b, ok := ai.Bindings[k]
		if !ok {
			continue
		}
		assignment := MediaAssignment{Model: b.Model, AIRevision: &ai.Revision}
		if p, err := CaptureAIProvider(ctx, db, k, b); err == nil {
			assignment.Provider = &p
		}
		capture[kind] = assignment
	}
	return capture, nil
}

func captureMedia(ctx context.Context, db *sql.Conn, settings protocol.MediaSettings) (MediaCapture, error) {
	capture := MediaCapture{}
	for kind, binding := range settings.Bindings {
		if binding == nil {
			continue
		}
		provider, _, err := MediaProvider(ctx, db, kind, *binding)
		if err != nil {
			return nil, err
		}
		capture[kind] = MediaAssignment{Model: binding.Model, Provider: provider}
	}
	return capture, nil
}

// MediaProvider captures the bound provider. present reports that the enabled
// provider still lists the model; the provider is returned only when that
// model can also run the purpose.
func MediaProvider(ctx context.Context, db *sql.Conn, kind protocol.MediaKind, binding protocol.MediaBinding) (captured *protocol.ConversationProvider, present bool, err error) {
	saved, err := readProviderConfiguration(ctx, db, binding.Provider)
	if err != nil {
		return nil, false, err
	}
	if saved == nil || !saved.Listed || saved.Provider == nil || !saved.Provider.Enabled {
		return nil, false, nil
	}
	provider, err := CaptureProvider(ctx, db, *saved.Provider)
	if err != nil {
		// A provider whose channel declaration no longer resolves cannot run.
		return nil, false, nil
	}
	if kind == protocol.MediaKindVision {
		if err := fillProviderVision(ctx, db, &provider, binding.Model); err != nil {
			return nil, false, err
		}
	}
	for _, entry := range provider.Models {
		if entry.ID == binding.Model {
			if entry.Locked {
				return nil, true, nil
			}
			if _, supported := model.MediaChannelFor(kind, provider, entry); supported {
				return &provider, true, nil
			}
			return nil, true, nil
		}
	}
	return nil, false, nil
}

// MediaConfig selects one assigned model outside any session.
func MediaConfig(provider protocol.ProviderID, name string) protocol.SessionConfig {
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model = provider, name
	config.Mode, config.Permission = protocol.WorkModeCode, protocol.PermissionAsk
	return config
}

// ResolveMediaBinding binds a captured API-key provider to its current key.
func ResolveMediaBinding(ctx context.Context, db *sql.Conn, node protocol.NodeID, provider protocol.ConversationProvider, name string, session protocol.SessionID) (model.Binding, error) {
	var secret *protocol.Secret
	if provider.Credential != nil {
		var err error
		if secret, err = resolveCapturedProviderKey(ctx, db, node, *provider.Credential, provider); err != nil {
			return model.Binding{}, err
		}
	}
	return model.Capture(provider, MediaConfig(provider.ID, name), secret, session)
}

// MediaModels lists, per purpose, the enabled models whose capability tags
// include it and whose channel has a driver for it.
func MediaModels(ctx context.Context, db *sql.Conn) ([]protocol.MediaCandidate, error) {
	listed, err := providerList(ctx, db)
	if err != nil {
		return nil, err
	}
	candidates := []protocol.MediaCandidate{}
	for _, provider := range listed {
		if !provider.Enabled {
			continue
		}
		provider, err := CaptureProvider(ctx, db, provider)
		if err != nil {
			continue
		}
		for _, entry := range provider.Models {
			if entry.Locked {
				continue
			}
			kinds := []protocol.MediaKind{}
			for _, kind := range mediaKinds {
				if _, supported := model.MediaChannelFor(kind, provider, entry); supported {
					kinds = append(kinds, kind)
				}
			}
			if len(kinds) > 0 {
				candidates = append(candidates, protocol.MediaCandidate{Provider: provider.ID, ProviderName: provider.Name, Model: entry.ID, Kinds: kinds})
			}
		}
	}
	return candidates, nil
}

// DefaultManagedMediaBinding returns the highest-priority enabled managed
// provider model that can run kind, or nil when no managed model matches.
func DefaultManagedMediaBinding(ctx context.Context, db *sql.Conn, kind protocol.MediaKind) (*protocol.MediaBinding, error) {
	return defaultManagedMediaBinding(ctx, db, kind)
}

// DefaultManagedMusicBinding uses the music endpoint independently of TTS.
func DefaultManagedMusicBinding(ctx context.Context, db *sql.Conn) (*protocol.MediaBinding, error) {
	return defaultManagedMediaBinding(ctx, db, model.MusicKind)
}

func defaultManagedMediaBinding(ctx context.Context, db *sql.Conn, kind protocol.MediaKind) (*protocol.MediaBinding, error) {
	listed, err := providerList(ctx, db)
	if err != nil {
		return nil, err
	}
	var best *protocol.MediaBinding
	bestProviderPriority, bestModelPriority := -1<<30, -1<<30
	for _, provider := range listed {
		if !provider.Enabled || strings.TrimSpace(provider.ManagedSource) == "" {
			continue
		}
		captured, err := CaptureProvider(ctx, db, provider)
		if err != nil {
			continue
		}
		for _, entry := range captured.Models {
			if entry.Locked {
				continue
			}
			if _, supported := model.MediaChannelFor(kind, captured, entry); !supported {
				continue
			}
			if best == nil || captured.Priority > bestProviderPriority ||
				(captured.Priority == bestProviderPriority && entry.Priority > bestModelPriority) {
				bestProviderPriority, bestModelPriority = captured.Priority, entry.Priority
				b := protocol.MediaBinding{Provider: captured.ID, Model: entry.ID}
				best = &b
			}
		}
	}
	return best, nil
}

func saveMediaSettings(ctx context.Context, db *sql.Conn, input protocol.MediaSettings) (protocol.Output, []protocol.Event, error) {
	return storeMediaSettings(ctx, db, input, false)
}

func storeMediaSettings(ctx context.Context, db *sql.Conn, input protocol.MediaSettings, mirror bool) (protocol.Output, []protocol.Event, error) {
	current, err := readPersonalSetting[protocol.MediaSettings](ctx, db, "media")
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if current == nil {
		empty := protocol.DefaultMediaSettings()
		current = &empty
	}
	if current.Revision != input.Revision {
		return protocol.Output{}, nil, fault(protocol.ErrorCodeRevisionConflict, "media settings changed")
	}
	bindings := map[protocol.MediaKind]*protocol.MediaBinding{}
	input.Unavailable = nil
	for kind, binding := range input.Bindings {
		if binding == nil {
			continue
		}
		if !slices.Contains(mediaKinds, kind) {
			return protocol.Output{}, nil, invalid("media purpose is unknown")
		}
		bindings[kind] = binding
		// A binding that is kept as saved may already be unavailable; only a
		// new choice has to run.
		if previous := current.Bindings[kind]; previous != nil && *previous == *binding {
			continue
		}
		provider, present, err := MediaProvider(ctx, db, kind, *binding)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		// A mirrored assignment is an existing choice even on a fresh host.
		// Its provider may disappear or lose a capability. Keep the binding;
		// ReadMediaSettings marks it unavailable and capture cannot run it.
		if mirror && provider == nil && binding.Provider != (protocol.ProviderID{}) && strings.TrimSpace(binding.Model) != "" {
			continue
		}
		if !present {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeNotConfigured, "media model is unavailable")
		}
		if provider == nil {
			return protocol.Output{}, nil, invalid("model does not support this media purpose")
		}
	}
	input.Bindings = bindings
	if input.Revision, err = nextRevision(input.Revision); err != nil {
		return protocol.Output{}, nil, invalid("media settings revision exhausted")
	}
	body, err := encode(input)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	if err = writePersonalSetting(ctx, db, "media", body); err != nil {
		return protocol.Output{}, nil, err
	}
	saved, err := ReadMediaSettings(ctx, db)
	return protocol.Output{Kind: "media_settings", Data: saved}, []protocol.Event{{Kind: "media_settings_changed", Data: saved}}, err
}
