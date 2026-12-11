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
	managed := strings.TrimSpace(r.provider.ManagedSource) != ""
	switch capability {
	case "image.generate", "video.text":
		return true
	case "image.reference", "image.edit", "image.inpaint":
		return r.channel == model.MediaImages && (managed || r.model == "gpt-image-1" || r.model == "gpt-image-1-mini" || r.model == "gpt-image-1.5")
	case "video.start_frame":
		return r.channel == model.MediaVideos && (managed || r.model == "sora-2" || r.model == "sora-2-pro")
	case "video.start_end_frames":
		return r.channel == model.MediaVideos && managed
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
	if pose != "" {
		return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid image input roles")
	}
	switch capability {
	case "image.inpaint":
		if ref == "" || inputs["source"] == "" || inputs["mask"] == "" || len(inputs) != 2 {
			return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid image input roles")
		}
		return h.editImagesWithCapability(ctx, ref, "image.inpaint", prompt, []string{inputs["source"]}, inputs["mask"], "", 0, 0)
	case "image.reference", "image.edit":
		reference := inputs["reference"]
		if ref == "" || inputs["source"] == "" || !(len(inputs) == 1 || (reference != "" && len(inputs) == 2)) {
			return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid image input roles")
		}
		imagePaths := []string{inputs["source"]}
		if reference != "" {
			imagePaths = append(imagePaths, reference)
		}
		return h.editImagesWithCapability(ctx, ref, capability, prompt, imagePaths, "", "", 0, 0)
	default:
		return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid image input roles")
	}
}

func (h nodeModuleHost) EditImagesWithOptions(ctx context.Context, ref, prompt string, imagePaths []string, maskPath, ratio string, width, height int) ([]byte, error) {
	capName := "image.edit"
	if strings.TrimSpace(maskPath) != "" {
		capName = "image.inpaint"
	}
	return h.editImagesWithCapability(ctx, ref, capName, prompt, imagePaths, maskPath, ratio, width, height)
}

func (h nodeModuleHost) editImagesWithCapability(ctx context.Context, ref, capName, prompt string, imagePaths []string, maskPath, ratio string, width, height int) ([]byte, error) {
	if err := checkModulePrompt(prompt); err != nil {
		return nil, err
	}
	if ref == "" || len(imagePaths) == 0 || len(imagePaths) > 8 {
		return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid image input paths")
	}
	boundedPaths := make([]string, len(imagePaths))
	for i, rawPath := range imagePaths {
		p := strings.TrimSpace(rawPath)
		if p == "" {
			return nil, mediaFault(protocol.ErrorCodeInvalidRequest, "invalid image input paths")
		}
		if h.node != nil {
			bounded, err := h.node.boundedProjectFile(p)
			if err != nil {
				return nil, err
			}
			boundedPaths[i] = bounded
		} else {
			boundedPaths[i] = p
		}
	}
	boundedMask := strings.TrimSpace(maskPath)
	if boundedMask != "" && h.node != nil {
		var err error
		if boundedMask, err = h.node.boundedProjectFile(boundedMask); err != nil {
			return nil, err
		}
	}
	r, err := h.moduleCapabilityRoute(ctx, capName, ref)
	if err != nil {
		return nil, err
	}
	b, err := h.node.assignedMediaBinding(ctx, r.provider, r.model, protocol.NewSessionID(), protocol.TurnID{})
	if err != nil {
		return nil, err
	}
	return model.EditReferenceImagesWithOptions(ctx, b, prompt, boundedPaths, boundedMask, ratio, width, height)
}

func (h nodeModuleHost) SubmitVideoWithFrames(ctx context.Context, ref, prompt, key, ratio string, durationMS int, startPath, endPath string) (string, error) {
	return h.SubmitVideoWithFramesAndOptions(ctx, ref, prompt, key, ratio, durationMS, "", startPath, endPath)
}

func (h nodeModuleHost) SubmitVideoWithFramesAndOptions(ctx context.Context, ref, prompt, key, ratio string, durationMS int, resolution, startPath, endPath string) (string, error) {
	if err := checkModulePrompt(prompt); err != nil {
		return "", err
	}
	startPath = strings.TrimSpace(startPath)
	endPath = strings.TrimSpace(endPath)
	if ref == "" || startPath == "" {
		return "", mediaFault(protocol.ErrorCodeInvalidRequest, "this video driver requires a start frame")
	}
	if h.node != nil {
		var err error
		if startPath, err = h.node.boundedProjectFile(startPath); err != nil {
			return "", err
		}
		if endPath != "" {
			if endPath, err = h.node.boundedProjectFile(endPath); err != nil {
				return "", err
			}
		}
	}
	capName := "video.start_frame"
	if endPath != "" {
		capName = "video.start_end_frames"
	}
	r, err := h.moduleCapabilityRoute(ctx, capName, ref)
	if err != nil {
		return "", err
	}
	b, err := h.node.assignedMediaBinding(ctx, r.provider, r.model, protocol.NewSessionID(), protocol.TurnID{})
	if err != nil {
		return "", err
	}
	return model.SubmitVideoReferenceWithOptions(ctx, b, prompt, key, ratio, durationMS, resolution, startPath, endPath)
}
