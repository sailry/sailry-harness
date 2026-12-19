// Package model defines the portable project canvas. File nodes point at
// project-relative paths, never at a desktop's filesystem or embedded media.
package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const ModuleID = "creative-space"

// Leave headroom for the enclosing request and revision on the native RPC.
const MaxCanvasBytes = 960 << 10

type Canvas struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision uint64 `json:"revision"`
	Nodes    []Node `json:"nodes"`
	Edges    []Edge `json:"edges"`
}

type Summary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision uint64 `json:"revision"`
	Count    int    `json:"count"`
}

// Positions are absolute world coordinates, even inside a frame. Parent
// describes membership, not a transform or an access-control boundary.
type Node struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"`
	Name   string  `json:"name"`
	Text   string  `json:"text,omitempty"`
	Path   string  `json:"path,omitempty"`
	Parent string  `json:"parent,omitempty"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
}

// Edges are descriptive, not executable. Cycles between references are fine.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

type Destination struct {
	CanvasID string `json:"canvas_id"`
	FrameID  string `json:"frame_id,omitempty"`
}

func NewID() string { return uuid.NewString() }

func (c Canvas) Summary() Summary {
	return Summary{ID: c.ID, Name: c.Name, Revision: c.Revision, Count: len(c.Nodes)}
}

func (c Canvas) Clone() Canvas {
	c.Nodes = slices.Clone(c.Nodes)
	c.Edges = slices.Clone(c.Edges)
	return c
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,95}$`)

func ValidID(s string) bool { return identifier.MatchString(s) }

func validLabel(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 512 && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// ValidPath accepts only canonical portable references. A reader must still
// resolve symlinks and check permissions through the project file service.
func ValidPath(p string) bool {
	return len(p) <= 4096 && p != "." && fs.ValidPath(p) && !strings.ContainsAny(p, `\:`) && !strings.ContainsFunc(p, unicode.IsControl)
}

func (c Canvas) Validate() error {
	if !ValidID(c.ID) || !validLabel(c.Name) {
		return errors.New("invalid canvas identity or name")
	}
	kinds := make(map[string]string, len(c.Nodes))
	for i, n := range c.Nodes {
		if !ValidID(n.ID) || kinds[n.ID] != "" || !validLabel(n.Name) {
			return fmt.Errorf("node %d: invalid or duplicate identity or name", i)
		}
		if !(math.Abs(n.X) <= 1e8 && math.Abs(n.Y) <= 1e8 && n.W > 0 && n.W <= 1e7 && n.H > 0 && n.H <= 1e7) {
			return fmt.Errorf("node %d: invalid bounds", i)
		}
		if !utf8.ValidString(n.Text) || strings.ContainsRune(n.Text, 0) {
			return fmt.Errorf("node %d: invalid text", i)
		}
		switch n.Kind {
		case "frame", "text":
			if n.Path != "" || (n.Kind == "frame" && n.Parent != "") {
				return fmt.Errorf("node %d: invalid path or nested frame", i)
			}
		case "image", "video", "audio", "model", "file":
			if !ValidPath(n.Path) {
				return fmt.Errorf("node %d: expected a project-relative file path", i)
			}
		default:
			return fmt.Errorf("node %d: unsupported kind", i)
		}
		kinds[n.ID] = n.Kind
	}
	for i, n := range c.Nodes {
		if n.Parent != "" && kinds[n.Parent] != "frame" {
			return fmt.Errorf("node %d: parent frame not found", i)
		}
	}
	seen := make(map[Edge]bool, len(c.Edges))
	for i, e := range c.Edges {
		if e.From == e.To || kinds[e.From] == "" || kinds[e.To] == "" || seen[e] {
			return fmt.Errorf("edge %d: invalid endpoints or duplicate relation", i)
		}
		switch e.Kind {
		case "reference", "derived", "sequence":
			seen[e] = true
		default:
			return fmt.Errorf("edge %d: unsupported relation", i)
		}
	}
	data, err := json.Marshal(c)
	if err != nil || len(data) > MaxCanvasBytes {
		return errors.New("canvas metadata exceeds transport limit")
	}
	return nil
}
