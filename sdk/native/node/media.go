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
