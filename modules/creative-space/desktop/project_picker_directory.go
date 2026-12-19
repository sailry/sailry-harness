package desktop

import (
	"path"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/picker"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

// '/' is a virtual root. Only canonical worktree-relative names go to the
// project's Node, including for breadcrumb menus, refresh and paging.
func (q *projectPicker) list(s view.Services, dir string) (picker.Listing, string) {
	if dir == "" {
		dir = "/"
	}
	rel, ok := strings.CutPrefix(dir, "/")
	if !ok || rel != "" && !model.ValidPath(rel) {
		return picker.Listing{}, "directory_denied"
	}
	listing := picker.Listing{Separator: "/", Path: dir}
	if rel != "" {
		listing.Parent = path.Dir(dir)
	}
	seen := make(map[string]bool)
	var after *protocol.DirectoryCursor
	// Bound both memory and requests, including for a malformed continuation.
	for range 100 {
		if q.ctx.Err() != nil || importTree(q.ctx, s, q.key) != q.tree {
			return picker.Listing{}, "directory_host_unavailable"
		}
		req, err := s.PrepareOn(q.key.node, protocol.Command{Kind: "list_directory", Data: protocol.CommandListDirectoryPayload{Worktree: q.tree, Path: rel, After: after}})
		if err != nil || q.ctx.Err() != nil {
			break
		}
		out, err := s.ExecuteOn(q.ctx, q.key.node, req)
		if err != nil || q.ctx.Err() != nil || out.Kind != "directory" {
			break
		}
		page, ok := out.Data.(protocol.Directory)
		if ptr, yes := out.Data.(*protocol.Directory); yes && ptr != nil {
			page, ok = *ptr, true
		}
		if !ok || page.Path != rel || len(page.Entries) > protocol.MAX_DIRECTORY_ENTRIES || after != nil && after.Revision != page.Revision {
			break
		}
		for _, e := range page.Entries {
			if strings.Contains(e.Name, "/") || !model.ValidPath(e.Name) || !model.ValidPath(path.Join(rel, e.Name)) {
				continue
			}
			if seen[e.Name] {
				return picker.Listing{}, "directory_failed"
			}
			seen[e.Name] = true
			if e.Kind != protocol.EntryKindDirectory && e.Kind != protocol.EntryKindFile {
				continue
			}
			item := picker.Entry{Name: e.Name, Kind: string(e.Kind), Size: e.Size}
			if e.ModifiedMs != nil {
				item.Modified = time.UnixMilli(int64(*e.ModifiedMs))
			}
			listing.Entries = append(listing.Entries, item)
		}
		next := page.Next
		if next == nil && !page.Truncated {
			return listing, ""
		}
		if next == nil || next.Revision != page.Revision || len(page.Entries) == 0 || !model.ValidPath(next.Name) || strings.Contains(next.Name, "/") {
			break
		}
		last := page.Entries[len(page.Entries)-1]
		if next.Name != last.Name || next.Directory != (last.Kind == protocol.EntryKindDirectory) {
			break
		}
		after = next
	}
	return picker.Listing{}, "directory_failed"
}
