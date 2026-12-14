//go:build !sailry_no_media

package host

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

func appendMedia(modules []moduleapi.Module) []moduleapi.Module {
	return append(modules, moduleapi.AIProviderModule("ai-media", "vision", "image", "video"))
}
