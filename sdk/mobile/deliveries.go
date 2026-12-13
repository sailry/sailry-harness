package mobile

import (
	"cmp"
	"math"
	"path"
	"strings"
)

// Delivery is an explicitly shared file or a versioned HTML artifact.
// A file is only resolvable in the worktree in which it was published.
type Delivery struct {
	Session, Turn, Worktree string
	Name, MediaType         string
	Size                    int64
	Path, FileRevision      string
	ArtifactID              string
	Revision                uint32
}

// Artifact reads a summary for one session. Missing or malformed revisions
// must not silently fall back to the latest content.
func Artifact(item Object, session string) (Delivery, bool) {
	revision, ok := Integer(item["revision"])
	if !ok || revision <= 0 || revision > math.MaxUint32 || session == "" || item["session"] != session || String(item, "id") == "" || String(item, "turn") == "" {
		return Delivery{}, false
	}
	size, _ := Integer(item["size"])
	return Delivery{Session: session, Turn: String(item, "turn"), ArtifactID: String(item, "id"), Revision: uint32(revision), Name: strings.TrimSpace(String(item, "title")), MediaType: "text/html", Size: max(0, size)}, true
}

// Only publication blocks are deliverables. In particular, paths mentioned
// by a read, a failed tool, or a diagnostic are not file cards.
func publishedItems(view, page Object, runs map[string]Object) map[string][]Delivery {
	session := String(page, "session")
	if session == "" {
		return nil
	}
	owners := ObjectAt(view, "owners")
	var byTurn map[string][]Delivery
	add := func(d Delivery) {
		turn := cmp.Or(String(owners, d.Turn), d.Turn)
		run := runs[d.Turn]
		if run == nil || run["session"] != nil && run["session"] != session {
			return
		}
		d.Worktree = String(run, "worktree")
		if byTurn == nil {
			byTurn = map[string][]Delivery{}
		}
		for _, prev := range byTurn[turn] {
			if d.ArtifactID != "" && prev.ArtifactID == d.ArtifactID && prev.Revision == d.Revision ||
				d.Path != "" && prev.Path == d.Path && prev.Worktree == d.Worktree && prev.FileRevision == d.FileRevision {
				return
			}
		}
		byTurn[turn] = append(byTurn[turn], d)
	}
	for _, entry := range Objects(page, "entries") {
		turn := String(entry, "turn")
		if turn == "" || entry["author"] == "user" {
			continue
		}
		for _, part := range Objects(entry, "parts") {
			if part["kind"] != "tool_result" {
				continue
			}
			summary := ObjectAt(ObjectAt(part, "data"), "summary")
			if summary["published"] != true || summary["failure"] != nil {
				continue
			}
			for _, pub := range Objects(summary, "publications") {
				block := ObjectAt(pub, "block")
				switch block["kind"] {
				case "artifact":
					if d, ok := Artifact(ObjectAt(block, "artifact"), session); ok && d.Turn == turn {
						add(d)
					}
				case "file":
					name := String(block, "path")
					if name == "" || strings.IndexByte(name, 0) >= 0 || String(runs[turn], "worktree") == "" {
						continue
					}
					size, _ := Integer(block["size"])
					add(Delivery{Session: session, Turn: turn, Path: name, Name: cmp.Or(String(block, "name"), path.Base(name)), MediaType: String(block, "mime"), Size: max(0, size), FileRevision: String(block, "revision")})
				}
			}
		}
	}
	for _, item := range Objects(ObjectAt(ObjectAt(view, "snapshot"), "artifacts"), "items") {
		if d, ok := Artifact(item, session); ok {
			add(d)
		}
	}
	return byTurn
}
