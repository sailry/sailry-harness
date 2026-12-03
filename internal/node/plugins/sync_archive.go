package plugins

import (
	"archive/zip"
	"context"
	"io"
	"io/fs"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// WriteSyncArchive verifies the content-addressed tree before copying any
// bytes. Only immutable package content is eligible for transfer.
func (manager *Manager) WriteSyncArchive(ctx context.Context, ref protocol.PluginReference, out io.Writer) error {
	entries, err := manager.captured(ctx, ref)
	if err != nil {
		return err
	}
	w := zip.NewWriter(out)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		header := &zip.FileHeader{Name: entry.name, Method: zip.Store}
		mode := fs.FileMode(0644)
		if entry.directory {
			header.Name += "/"
			mode = fs.ModeDir | 0755
		} else if entry.executable {
			mode = 0755
		}
		header.SetMode(mode)
		file, err := w.CreateHeader(header)
		if err != nil {
			return err
		}
		if len(entry.data) != 0 {
			if _, err = file.Write(entry.data); err != nil {
				return err
			}
		}
	}
	return w.Close()
}
