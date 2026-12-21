// Package imagecheck checks raster data before it enters a model request.
package imagecheck

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"sync"

	_ "golang.org/x/image/webp"
	"lukechampine.com/blake3"
)

// Cache only content fingerprints and verdicts, never media or decoded pixels.
// This also covers inline images that have no trustworthy stored digest.
var checked = struct {
	sync.Mutex
	results map[[32]byte]string
}{results: make(map[[32]byte]string)}

// Invalid checks the same still-image formats as the conversation adapters.
// Unknown formats and non-image attachments are outside this check.
func Invalid(mime string, data []byte) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return false
	}
	key := blake3.Sum256(data)
	checked.Lock()
	format, ok := checked.results[key]
	checked.Unlock()
	if !ok {
		format = decode(data)
		checked.Lock()
		if len(checked.results) >= 2048 {
			clear(checked.results)
		}
		checked.results[key] = format
		checked.Unlock()
	}
	return "image/"+format != mime
}

func decode(data []byte) string {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > (256<<20)/4/cfg.Height {
		return ""
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return ""
	}
	return format
}
