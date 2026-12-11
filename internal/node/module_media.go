package node

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// moduleMediaRoute resolves only enabled channels and keeps credentials inside
// the Node. A persisted reference never falls back to a new default provider.
func (h nodeModuleHost) moduleMediaRoute(ctx context.Context, kind protocol.MediaKind, ref string) (mediaRoute, error) {
	if h.node == nil || h.node.profile == nil || h.node.profile.Store == nil {
		return mediaRoute{}, mediaFault(protocol.ErrorCodeUnavailable, "node storage is unavailable")
	}
	var route mediaRoute
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var b protocol.MediaBinding
		if ref == "" {
			settings, err := store.ReadMediaSettings(ctx, db)
			if err != nil {
				return err
			}
			configured := settings.Bindings[kind]
			if configured == nil {
				configured, err = store.DefaultManagedMediaBinding(ctx, db, kind)
				if err != nil {
					return err
				}
			}
			if configured == nil {
				return mediaFault(protocol.ErrorCodeNotConfigured, "select a compatible model in Media settings")
			}
			b = *configured
		} else {
			provider, name, ok := strings.Cut(ref, "/")
			id, err := protocol.ParseProviderID(provider)
			if !ok || err != nil || name == "" {
				return mediaFault(protocol.ErrorCodeInvalidRequest, "expected provider-id/model reference")
			}
			b.Provider = id
			b.Model = name
		}
		p, _, err := store.MediaProvider(ctx, db, kind, b)
		if err != nil {
			return err
		}
		if p == nil {
			return mediaFault(protocol.ErrorCodeNotConfigured, "selected media model is unavailable or lacks this capability")
		}
		// Native workbenches may use profile-configured API keys or a
		// product-managed cloud model runtime, never a personal OAuth sign-in.
		managed := strings.TrimSpace(p.ManagedSource) != "" &&
			p.ID == store.ManagedProviderID(p.ManagedSource) &&
			h.node.hasManagedRuntime(p.ManagedSource)
		if !managed && (p.Authentication != protocol.AuthenticationApiKey || p.Credential == nil) {
			return mediaFault(protocol.ErrorCodeNotConfigured, "select a user API-key media provider")
		}
		for _, m := range p.Models {
			if m.ID == b.Model && !m.Locked {
				if ch, ok := model.MediaChannelFor(kind, *p, m); ok {
					route = mediaRoute{provider: *p, model: b.Model, channel: ch, assigned: true}
					return nil
				}
			}
		}
		return mediaFault(protocol.ErrorCodeNotConfigured, "unsupported media capability")
	})
	return route, err
}
func (h nodeModuleHost) ResolveMedia(ctx context.Context, kind, ref string) (string, error) {
	if kind != "image" && kind != "video" {
		return "", mediaFault(protocol.ErrorCodeInvalidRequest, "unknown media purpose")
	}
	r, err := h.moduleMediaRoute(ctx, protocol.MediaKind(kind), ref)
	if err != nil {
		return "", err
	}
	return r.provider.ID.String() + "/" + r.model, nil
}
func (h nodeModuleHost) moduleMediaBinding(ctx context.Context, kind protocol.MediaKind, ref string) (model.Binding, model.MediaChannel, error) {
	if ref == "" {
		return model.Binding{}, "", mediaFault(protocol.ErrorCodeInvalidRequest, "missing captured media model")
	}
	r, err := h.moduleMediaRoute(ctx, kind, ref)
	if err != nil {
		return model.Binding{}, "", err
	}
	b, err := h.node.assignedMediaBinding(ctx, r.provider, r.model, protocol.NewSessionID(), protocol.TurnID{})
	return b, r.channel, err
}
func checkModulePrompt(prompt string) error {
	if strings.TrimSpace(prompt) == "" || len(prompt) > mediaPromptBytes || !utf8.ValidString(prompt) {
		return mediaFault(protocol.ErrorCodeInvalidRequest, "invalid media prompt")
	}
	return nil
}
func (h nodeModuleHost) CreateImage(ctx context.Context, ref, prompt string) ([]byte, error) {
	return h.CreateImageWithOptions(ctx, ref, prompt, "", 0, 0)
}
func (h nodeModuleHost) CreateImageWithOptions(ctx context.Context, ref, prompt, ratio string, width, height int) ([]byte, error) {
	if err := checkModulePrompt(prompt); err != nil {
		return nil, err
	}
	b, ch, err := h.moduleMediaBinding(ctx, protocol.MediaKindImage, ref)
	if err != nil {
		return nil, err
	}
	out, err := model.GenerateImageWithOptions(ctx, b, ch, prompt, ratio, width, height)
	return out.Data, err
}
func (h nodeModuleHost) SubmitVideo(ctx context.Context, ref, prompt, key string) (string, error) {
	if err := checkModulePrompt(prompt); err != nil {
		return "", err
	}
	b, _, err := h.moduleMediaBinding(ctx, protocol.MediaKindVideo, ref)
	if err != nil {
		return "", err
	}
	return model.SubmitVideoJob(ctx, b, prompt, key)
}
func (h nodeModuleHost) SubmitVideoWithOptions(ctx context.Context, ref, prompt, key, ratio string, durationMS int, resolution string) (string, error) {
	if err := checkModulePrompt(prompt); err != nil {
		return "", err
	}
	b, _, err := h.moduleMediaBinding(ctx, protocol.MediaKindVideo, ref)
	if err != nil {
		return "", err
	}
	return model.SubmitVideoJobWithOptions(ctx, b, prompt, key, ratio, durationMS, resolution)
}
func (h nodeModuleHost) ReadVideo(ctx context.Context, ref, job string) (string, error) {
	b, _, err := h.moduleMediaBinding(ctx, protocol.MediaKindVideo, ref)
	if err != nil {
		return "", err
	}
	return model.ReadVideoJob(ctx, b, job)
}
func (h nodeModuleHost) DownloadVideo(ctx context.Context, ref, job string) ([]byte, error) {
	b, _, err := h.moduleMediaBinding(ctx, protocol.MediaKindVideo, ref)
	if err != nil {
		return nil, err
	}
	return model.DownloadVideoJob(ctx, b, job)
}
