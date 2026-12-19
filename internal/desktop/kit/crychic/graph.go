package crychic

import "github.com/egoist/mygo/ui"

const graphLanes = 8

// CommitGraph shows a repository's history. A commit without a message
// shows its hash and lanes fold onto the eight drawn. It builds nothing for
// an empty history, an unnamed or repeated commit, or a parent listed before
// its child. Parents outside the page are allowed.
func CommitGraph(c *ui.Context, label string, commits []GraphCommit) (ui.Element, bool) {
	if label == "" || len(commits) == 0 {
		return ui.Element{}, false
	}
	kept := make([]GraphCommit, len(commits))
	row := make(map[string]int, len(commits))
	for i, k := range commits {
		if _, seen := row[k.Hash]; k.Hash == "" || seen {
			return ui.Element{}, false
		}
		row[k.Hash] = i
		if k.Message == "" {
			k.Message = k.Hash
		}
		k.Lane = max(k.Lane, 0) % graphLanes
		kept[i] = k
	}
	for i, k := range kept {
		for _, p := range k.Parents {
			if j, listed := row[p]; listed && j <= i {
				return ui.Element{}, false
			}
		}
	}
	return drawCommitGraph(c, label, kept, row), true
}

// CommitGraphRows positions the caller's clickable rows over the read-only
// graph. The first starts top below the graph's edge and each is height tall.
func CommitGraphRows(c *ui.Context) (top, height float32) {
	t := c.Theme()
	return t.Space(1), t.Space(9)
}

// CommitGraphLanes is the width reserved for lanes before a row's text.
func CommitGraphLanes(c *ui.Context, lanes int) float32 {
	return float32(min(max(lanes, 0), graphLanes)) * c.Theme().Space(4)
}

// CommitGraphPad is the space at each end of a row.
func CommitGraphPad(c *ui.Context) float32 { return c.Theme().Space(3) }
