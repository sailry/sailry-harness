package creativenode

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/png"
	"path"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// Use only the host's bounded image branch of files.read (5 MiB source,
// 1 MiB prepared). No direct paths, file handles, URLs or renderer fallback.
func previewThumbnail(ctx context.Context, host moduleapi.Host, inv *contract.AgentInvocation, file string) image.Image {
	if !model.ValidPath(file) || !canvasTurn(inv) || ctx.Err() != nil {
		return nil
	}
	switch strings.ToLower(path.Ext(file)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
	default:
		return nil
	}
	args, err := json.Marshal(map[string]string{"path": file})
	if err != nil {
		return nil
	}
	output, err := host.RunWorkspaceOperation(ctx, inv, protocol.ToolOperationReadFile, args)
	if err != nil {
		return nil
	}
	value, ok := protocol.DataAs[protocol.FileImage](output.Data)
	if !ok || value.Path != file || len(value.InlineData) != 1 {
		return nil
	}
	encoded := value.InlineData[0].Data
	if len(encoded) > base64.StdEncoding.EncodedLen(1<<20) {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) > 1<<20 {
		return nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 4<<20 {
		return nil
	}
	if format != "png" && format != "jpeg" && format != "gif" {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return nil
	}
	return img
}
