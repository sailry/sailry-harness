package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

const base = "github.com/sailry/sailry-harness/"

var aliases = map[string]string{
	"remote":            "github.com/libp2p/go-libp2p",
	"browser":           base + "internal/node/externalbrowser",
	"computer":          base + "internal/node/computer",
	"onnx":              base + "internal/localmodels/onnx",
	"device":            base + "internal/node/host/device",
	"ocr":               base + "internal/localmodels/ocr",
	"decision":          base + "internal/localmodels/decision",
	"speech":            base + "internal/speech/capture",
	"knowledge":         base + "internal/node/knowledge",
	"skills":            base + "modules/skills/desktop",
	"connectors":        base + "modules/connectors/desktop",
	"knowledge-service": base + "internal/node/knowledge/service",
	"hooks":             base + "internal/node/hooks",
	"models":            "charm.land/fantasy/providers/openai",
	"host-preset":       base + "internal/assembly/host",
	"projects":          base + "modules/projects/desktop",
	"bot":               base + "modules/bot/desktop",
}

type listed struct {
	ImportPath, Name  string
	Imports           []string
	DepOnly, Standard bool
}

type graph struct {
	root     string
	packages map[string]listed
}

// list uses the caller's workspace, target and build tags. Only production
// dependencies are considered, so a test fixture cannot contaminate a build.
func list(ctx context.Context, entry string, tags []string, stderr io.Writer) (graph, error) {
	cmd := goCommand(ctx, "list", tags, "-deps", "-json=ImportPath,Name,Imports,DepOnly,Standard", "--", entry)
	cmd.Stderr = stderr
	data, err := cmd.Output()
	if err != nil {
		return graph{}, fmt.Errorf("go list %s: %w", entry, err)
	}
	g := graph{packages: make(map[string]listed)}
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		var pkg listed
		err := dec.Decode(&pkg)
		if err == io.EOF {
			break
		}
		if err != nil {
			return graph{}, err
		}
		if !pkg.DepOnly {
			if g.root != "" {
				return graph{}, fmt.Errorf("%q matched more than one package", entry)
			}
			g.root = pkg.ImportPath
		}
		slices.Sort(pkg.Imports)
		g.packages[pkg.ImportPath] = pkg
	}
	if g.root == "" {
		return graph{}, fmt.Errorf("%q did not match a package", entry)
	}
	return g, nil
}

// Sorted imports break ties between equally short paths deterministically.
func (g graph) parents() map[string]string {
	prev := map[string]string{g.root: ""}
	queue := []string{g.root}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, dep := range g.packages[p].Imports {
			if _, seen := prev[dep]; !seen {
				prev[dep] = p
				queue = append(queue, dep)
			}
		}
	}
	return prev
}

func chain(prev map[string]string, target string) []string {
	path := []string{}
	if _, ok := prev[target]; ok {
		for target != "" {
			path = append(path, target)
			target = prev[target]
		}
		slices.Reverse(path)
	}
	return path
}

func within(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// Use a closed list: a newly added service or provider must not pass simply
// because it has no alias yet. The loop also has to stay independent of GUI.
func allowed(path string, headless bool) bool {
	switch path {
	case base + "sdk/kernel", base + "internal/kernel", base + "sdk/runtime", base + "sdk/runtime/loop":
		return true
	}
	if headless {
		return false
	}
	switch path {
	case base + "examples/minimal", base + "sdk/desktop/shell", base + "internal/desktop/theme", base + "internal/desktop/style",
		base + "internal/protocol", base + "internal/portraits",
		"golang.org/x/net/publicsuffix": // MyGo content rules on Windows.
		return true
	}
	for _, prefix := range []string{
		"github.com/egoist/mygo", "github.com/ebitengine/purego", "github.com/go-text/typesetting",
		"golang.org/x/image", "golang.org/x/text", "golang.org/x/sys",
		"github.com/Masterminds/semver/v3", "github.com/google/uuid", "github.com/klauspost/cpuid/v2", "lukechampine.com/blake3",
	} {
		if within(path, prefix) {
			return true
		}
	}
	return false
}

func (g graph) violations() map[string][]string {
	paths := map[string][]string{}
	prev := g.parents()
	headless := within(g.root, base+"sdk/runtime") || g.root == base+"sdk/kernel" || g.root == base+"internal/kernel"
	for path, pkg := range g.packages {
		if pkg.Standard || allowed(path, headless) {
			continue
		}
		// A product can choose its own main package outside the Harness tree.
		if path == g.root && pkg.Name == "main" && !strings.HasPrefix(path, base) {
			continue
		}
		paths[path] = chain(prev, path)
	}
	return paths
}
