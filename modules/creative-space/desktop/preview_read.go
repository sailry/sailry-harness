package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"path"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

// Resolve the project's main worktree on its own Node. A session's checkout
// (or a filesystem path from the snapshot) is not a project image authority.
func previewTree(ctx context.Context, s view.Services, key scope, path string) protocol.WorktreeID {
	project, err := protocol.ParseProjectID(key.project)
	if err != nil || project == (protocol.ProjectID{}) || ctx.Err() != nil || !model.ValidPath(path) {
		return protocol.WorktreeID{}
	}
	snap, ok := s.Snapshot(key.node)
	if !ok || snap == nil || snap.Node != key.node {
		return protocol.WorktreeID{}
	}
	for _, w := range snap.Worktrees {
		if w.Main && w.Project != nil && *w.Project == project {
			return w.ID
		}
	}
	return protocol.WorktreeID{}
}

const previewInterval = 30 * time.Second

// Keep just one bounded directory page, shared by sibling image requests.
// Do not use Directory.Revision: in-place edits need not touch the directory.
type previewListing struct {
	dir    string
	tree   protocol.WorktreeID
	until  time.Time
	stamps map[string]previewStamp
}

type previewStamp struct {
	tree           protocol.WorktreeID
	modified, size uint64
}

func (l previewListing) stamp(name string) previewStamp {
	stamp := l.stamps[path.Base(name)]
	stamp.tree = l.tree
	return stamp
}

func previewMetadata(ctx context.Context, s view.Services, key scope, tree protocol.WorktreeID, dir string) previewListing {
	listing := previewListing{dir: dir, tree: tree, until: time.Now().Add(previewInterval)}
	req, err := s.PrepareOn(key.node, protocol.Command{Kind: "list_directory", Data: protocol.CommandListDirectoryPayload{Worktree: tree, Path: dir}})
	if err != nil || ctx.Err() != nil {
		return listing
	}
	out, err := s.ExecuteOn(ctx, key.node, req)
	if err != nil || ctx.Err() != nil || out.Kind != "directory" {
		return listing
	}
	page, ok := out.Data.(protocol.Directory)
	if ptr, yes := out.Data.(*protocol.Directory); yes && ptr != nil {
		page, ok = *ptr, true
	}
	if !ok || page.Path != dir || len(page.Entries) > protocol.MAX_DIRECTORY_ENTRIES {
		return listing
	}
	listing.stamps = make(map[string]previewStamp, len(page.Entries))
	for _, e := range page.Entries {
		if e.Kind == protocol.EntryKindFile && e.ModifiedMs != nil && len(e.Name) <= 4096 {
			listing.stamps[e.Name] = previewStamp{modified: *e.ModifiedMs, size: e.Size}
		}
	}
	return listing
}

func readPreview(ctx context.Context, s view.Services, key scope, name string, old previewEntry, listing previewListing) (previewEntry, previewListing) {
	tree := previewTree(ctx, s, key, name)
	if tree == (protocol.WorktreeID{}) || ctx.Err() != nil {
		return previewEntry{}, previewListing{}
	}
	dir := path.Dir(name)
	if listing.dir != dir || listing.tree != tree || !time.Now().Before(listing.until) {
		listing = previewMetadata(ctx, s, key, tree, dir)
	}
	stamp := listing.stamp(name)
	// Do not repeatedly download images when metadata is unavailable (e.g.
	// outside the first page). A manual refresh still forces a fresh read.
	if old.src != nil && (stamp == old.stamp || listing.stamps == nil && old.stamp.tree == tree) {
		old.retry = listing.until
		return old, listing
	}
	e := previewEntry{stamp: stamp, retry: listing.until}
	if ctx.Err() == nil {
		e.src = previewBitmap(ctx, s, key, tree, name)
	}
	return e, listing
}

func previewBitmap(ctx context.Context, s view.Services, key scope, tree protocol.WorktreeID, path string) ui.ImageSource {
	req, err := s.PrepareOn(key.node, protocol.Command{Kind: "read_image", Data: protocol.CommandReadImagePayload{Worktree: tree, Path: path}})
	if err != nil || ctx.Err() != nil {
		return nil
	}
	out, err := s.ExecuteOn(ctx, key.node, req)
	if err != nil || ctx.Err() != nil || out.Kind != "file_image" {
		return nil
	}
	file, ok := out.Data.(protocol.FileImage)
	if ptr, yes := out.Data.(*protocol.FileImage); yes && ptr != nil {
		file, ok = *ptr, true
	}
	if !ok || file.Path != path || len(file.InlineData) != 1 {
		return nil
	}
	return decodePreview(file.InlineData[0].Data)
}

// read_image reduces the file on the Node. Bound the actual reply and its
// image header independently of any source or sent metadata provided by it.
func decodePreview(encoded string) ui.ImageSource {
	const maxBytes = 1 << 20
	if len(encoded) == 0 || len(encoded) > base64.StdEncoding.EncodedLen(maxBytes) {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) > maxBytes {
		return nil
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > protocol.MAX_IMAGE_SIDE || config.Height > protocol.MAX_IMAGE_SIDE {
		return nil
	}
	switch format {
	case "png", "jpeg", "gif", "webp":
	default:
		return nil
	}
	bitmap, err := ui.DecodeBitmapScaled(data, previewSide)
	if err != nil || bitmap == nil {
		return nil
	}
	return bitmap
}
