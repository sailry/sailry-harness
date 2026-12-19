package conversation

import (
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
)

// VideoResolver owns playback and returns a failure flag for the file fallback.
type VideoResolver func(stage ui.Element, session string, file File) (player *ui.VideoPlayer, failed bool)

func videoBlock(b Block) bool {
	if b.Kind != FilesBlock || len(b.Files) == 0 {
		return false
	}
	for _, f := range b.Files {
		if f.Document {
			return false
		}
		mime, _, _ := strings.Cut(f.Mime, ";")
		switch strings.ToLower(strings.TrimSpace(mime)) {
		case "video/mp4", "video/webm", "video/quicktime":
		case "", "application/octet-stream":
			switch strings.ToLower(path.Ext(f.Path)) {
			case ".mp4", ".m4v", ".webm", ".mov":
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}
