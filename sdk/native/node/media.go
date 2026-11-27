package node

import "context"

// MediaHost is available on live native module hosts. ResolveMedia returns a
// provider-qualified model reference that a task can persist across restarts.
// Provider credentials and transport configuration remain inside the Node.
type MediaHost interface {
	ResolveMedia(ctx context.Context, kind, ref string) (string, error)
	CreateImage(ctx context.Context, ref, prompt string) ([]byte, error)
	SubmitVideo(ctx context.Context, ref, prompt, key string) (string, error)
	ReadVideo(ctx context.Context, ref, job string) (string, error)
	DownloadVideo(ctx context.Context, ref, job string) ([]byte, error)
}

// CapabilityMediaHost is the optional input-aware native media API. Resolve
// checks support for the exact capability; it never falls back to a text
// route or account authorization. Input paths name validated local assets
// owned by the native caller, never paths supplied by a tool/client.
type CapabilityMediaHost interface {
	MediaHost
	ResolveMediaCapability(ctx context.Context, capability, ref string) (string, error)
	// An inpainting mask matches the source dimensions and uses white for areas to edit,
	// black for areas to preserve, and gray for partial coverage.
	CreateImageWithInputs(ctx context.Context, ref, capability, prompt, pose string, inputs map[string]string) ([]byte, error)
	SubmitVideoWithFrames(ctx context.Context, ref, prompt, key, ratio string, durationMS int, startPath, endPath string) (string, error)
}
