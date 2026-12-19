package model

import (
	"cmp"
	"math"
	"path"
	"slices"
	"strings"
)

// FileKind classifies a reference only. It never opens the file or implies
// that its content is safe to decode.
func FileKind(file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".avif", ".heic", ".tiff":
		return "image"
	case ".mp4", ".mov", ".webm", ".mkv", ".avi", ".m4v":
		return "video"
	case ".mp3", ".wav", ".m4a", ".ogg", ".flac", ".aac", ".opus":
		return "audio"
	case ".glb", ".gltf", ".obj", ".fbx", ".stl", ".usdz", ".blend", ".dae":
		return "model"
	}
	return "file"
}

const cardGap = 16.0
const frameHeader = 44.0

// Place finds a free slot before append, growing the target frame without
// reflowing the user's cards. A requested root position is the row origin.
func Place(c *Canvas, n *Node) {
	if n.W <= 0 {
		n.W = 208
	}
	if n.H <= 0 {
		n.H = 144
	}
	var frame *Node
	if n.Parent != "" {
		for i := range c.Nodes {
			if f := &c.Nodes[i]; f.ID == n.Parent && f.Kind == "frame" {
				frame = f
				break
			}
		}
	}
	left, top, width := n.X, n.Y, max(960.0, n.W)
	if frame != nil {
		left, top = frame.X+cardGap, frame.Y+frameHeader
		width = max(n.W, frame.W-2*cardGap)
	}
	n.X, n.Y = freeSlot(c.Nodes, n.ID, n.Parent, left, top, width, n.W, n.H)
	if frame != nil {
		enclose(frame, *n)
	}
}

func freeSlot(nodes []Node, id, parent string, left, top, width, w, h float64) (float64, float64) {
	// Keep only intervals that can intersect this strip. Sweep the active
	// rows from left to right; each blocked row advances to a bottom edge.
	type box struct{ left, right, top, bottom float64 }
	var blockers []box
	for _, b := range nodes {
		if b.ID != id && b.ID != parent && b.X+b.W+cardGap > left && b.X < left+width+cardGap && b.Y+b.H+cardGap > top {
			blockers = append(blockers, box{b.X - cardGap, b.X + b.W + cardGap, b.Y - cardGap, b.Y + b.H + cardGap})
		}
	}
	slices.SortFunc(blockers, func(a, b box) int { return cmp.Compare(a.left, b.left) })
	for y := top; ; {
		x, next := left, math.Inf(1)
		for _, b := range blockers {
			if b.bottom <= y || y+h <= b.top || b.right <= x {
				continue
			}
			if x+w <= b.left {
				break
			}
			next = min(next, b.bottom)
			x = b.right
			if x+w > left+width {
				break
			}
		}
		if x+w <= left+width || math.IsInf(next, 1) {
			return x, y
		}
		y = next
	}
}

func enclose(frame *Node, n Node) {
	frame.W = max(frame.W, n.X+n.W+cardGap-frame.X)
	frame.H = max(frame.H, n.Y+n.H+cardGap-frame.Y)
}

// ExpandFrame encloses a member without changing any world coordinates.
// A zero-sized frame is initialized around the first selected card.
func ExpandFrame(frame *Node, n Node) {
	left, top := n.X-cardGap, n.Y-frameHeader
	if frame.W == 0 && frame.H == 0 {
		frame.X, frame.Y = left, top
	} else {
		x, y := min(frame.X, left), min(frame.Y, top)
		frame.W += frame.X - x
		frame.H += frame.Y - y
		frame.X, frame.Y = x, y
	}
	enclose(frame, n)
}

// Arrange is explicit and undoable. Organizing the root moves frames as
// units, preserving each child's absolute offset. Organizing a frame only
// moves its children. Neither operation changes node ordering or edges.
func Arrange(c *Canvas, parent string) {
	arrange(c, parent, nil)
}

// ArrangeSelection scopes the operation to the selection. A frame selected
// alone (including a marquee around its members) means arrange its contents;
// among other roots it moves as a unit. Keep unrelated siblings stationary.
func ArrangeSelection(c *Canvas, ids []string) {
	if len(ids) == 0 {
		Arrange(c, "")
		return
	}
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	var frame string
	var parents []string
	counts := make(map[string]int)
	count := 0
	for _, n := range c.Nodes {
		if !selected[n.ID] || selected[n.Parent] {
			continue
		}
		if n.Kind == "frame" {
			frame = n.ID
		}
		if counts[n.Parent] == 0 {
			parents = append(parents, n.Parent)
		}
		counts[n.Parent]++
		count++
	}
	if count == 1 && frame != "" {
		Arrange(c, frame)
		return
	}
	for _, parent := range parents {
		if counts[parent] > 1 {
			arrange(c, parent, selected)
		}
	}
}

func arrange(c *Canvas, parent string, selected map[string]bool) {
	var frame *Node
	var fixed []Node
	var items []*Node
	var maxW float64
	left, top := math.Inf(1), math.Inf(1)
	for i := range c.Nodes {
		n := &c.Nodes[i]
		if n.ID == parent && n.Kind == "frame" {
			frame = n
		}
		if n.Parent != parent || selected != nil && !selected[n.ID] {
			if n.ID != parent && (parent != "" || selected != nil && !selected[n.Parent]) {
				fixed = append(fixed, *n)
			}
			continue
		}
		items = append(items, n)
		maxW = max(maxW, n.W)
		left, top = min(left, n.X), min(top, n.Y)
	}
	if len(items) == 0 || (parent != "" && frame == nil) {
		return
	}
	cols := min(6, int(math.Ceil(math.Sqrt(float64(len(items))))))
	if frame != nil {
		if selected == nil {
			left, top = frame.X+cardGap, frame.Y+frameHeader
		} else {
			left, top = max(left, frame.X+cardGap), max(top, frame.Y+frameHeader)
		}
		cols = max(1, min(cols, int((frame.X+frame.W-left)/(maxW+cardGap))))
	}
	delta := make(map[string][2]float64)
	for row := range slices.Chunk(items, cols) {
		rowW, rowH := -cardGap, 0.0
		for _, n := range row {
			rowW += n.W + cardGap
			rowH = max(rowH, n.H)
		}
		// Treat each row as a strip and skip occupied space without
		// scaling mixed-aspect cards or moving unselected nodes.
		x, y := freeSlot(fixed, "", parent, left, top, rowW, rowW, rowH)
		for _, n := range row {
			if n.Kind == "frame" {
				delta[n.ID] = [2]float64{x - n.X, y - n.Y}
			}
			n.X, n.Y = x, y
			if frame != nil {
				enclose(frame, *n)
			}
			x += n.W + cardGap
		}
		top = y + rowH + cardGap
	}
	for i := range c.Nodes {
		n := &c.Nodes[i]
		if d, ok := delta[n.Parent]; ok {
			n.X += d[0]
			n.Y += d[1]
		}
	}
}
