package node

import (
	"context"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (h nodeModuleHost) moduleCapabilityRoute(ctx context.Context, capability, ref string) (mediaRoute, error) {
	kind := protocol.MediaKindImage
	if strings.HasPrefix(capability, "video.") {
		kind = protocol.MediaKindVideo
	}
	r, err := h.moduleMediaRoute(ctx, kind, ref)
	if err != nil {
		return mediaRoute{}, err
	}
	if !moduleMediaSupports(r, capability) {
		return mediaRoute{}, mediaFault(protocol.ErrorCodeNotConfigured, "selected media model does not support "+capability)
	}
	return r, nil
}

// An image/video output tag alone says nothing about input roles. Only
// advertise the multipart contracts implemented by the current driver.
func moduleMediaSupports(r mediaRoute, capability string) bool {
	switch capability {
	case "image.generate", "video.text":
		return true
	case "image.reference", "image.edit", "image.inpaint":
		return r.channel == model.MediaImages && (strings.TrimSpace(r.provider.ManagedSource) != "" || r.model == "gpt-image-1" || r.model == "gpt-image-1-mini" || r.model == "gpt-image-1.5")
	case "video.start_frame":
		return r.channel == model.MediaVideos && (strings.TrimSpace(r.provider.ManagedSource) != "" || r.model == "sora-2" || r.model == "sora-2-pro")
	default:
		return false
	}
}

func (h nodeModuleHost) ResolveMediaCapability(ctx context.Context, capability, ref string) (string, error) {
	r, err := h.moduleCapabilityRoute(ctx, capability, ref)
	if err != nil {
		return "", err
	}
	return r.provider.ID.String() + "/" + r.model, nil
}

func (h nodeModuleHost) CreateImageWithInputs(ctx context.Context, ref, capability, prompt, pose string, inputs map[string]string) ([]byte, error) {
	if err := checkModulePrompt(prompt); err != nil {
		return nil, err
	}
	mask := inputs["mask"]
	if ref == "" || pose != "" || inputs["source"] == "" ||
		!(capability == "image.inpaint" && mask != "" && len(inputs) == 2 || (capability == "image.reference" || capability == "image.edit") && len(inputs) == 1) {
		return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid image input roles")
	}
	if h.node != nil {
		var err error
		if inputs["source"], err = h.node.boundedProjectFile(inputs["source"]); err != nil {
			return nil, err
		}
		if mask != "" {
			if mask, err = h.node.boundedProjectFile(mask); err != nil {
				return nil, err
			}
		}
	}
	r, err := h.moduleCapabilityRoute(ctx, capability, ref)
	if err != nil {
		return nil, err
	}
	b, err := h.node.assignedMediaBinding(ctx, r.provider, r.model, protocol.NewSessionID(), protocol.TurnID{})
	if err != nil {
		return nil, err
	}
	return model.EditReferenceImage(ctx, b, prompt, inputs["source"], mask)
}

func (h nodeModuleHost) SubmitVideoWithFrames(ctx context.Context, ref, prompt, key, ratio string, durationMS int, startPath, endPath string) (string, error) {
	if err := checkModulePrompt(prompt); err != nil {
		return "", err
	}
	if ref == "" || startPath == "" || endPath != "" {
		return "", mediaFault(protocol.ErrorCodeInvalidRequest, "this video driver requires exactly one start frame")
	}
	if h.node != nil {
		var err error
		if startPath, err = h.node.boundedProjectFile(startPath); err != nil {
			return "", err
		}
	}
	r, err := h.moduleCapabilityRoute(ctx, "video.start_frame", ref)
	if err != nil {
		return "", err
	}
	b, err := h.node.assignedMediaBinding(ctx, r.provider, r.model, protocol.NewSessionID(), protocol.TurnID{})
	if err != nil {
		return "", err
	}
	return model.SubmitVideoReference(ctx, b, prompt, key, ratio, durationMS, startPath)
}
