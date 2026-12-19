package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/buildprofile"
)

func writePlan(w io.Writer, p buildprofile.Plan, asJSON, tags bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(p)
	}
	if tags {
		_, err := fmt.Fprintln(w, strings.Join(p.Tags, ","))
		return err
	}
	_, err := fmt.Fprintf(w, "enabled options: %s\nomitted: %s\ngo build -tags=%s\nnative/fetch -groups=%s\n", strings.Join(p.Enabled, ","), strings.Join(p.Omitted, ","), strings.Join(p.Tags, ","), strings.Join(p.Groups, ","))
	return err
}

// Explicit preset tags override GOFLAGS. Carry the UI engine selection into
// nested builds as well as the dependency graph they are checked against.
var uiBuildTags []string

// Both graph and binary inspection must use the exact same build selection.
func goCommand(ctx context.Context, action string, tags []string, args ...string) *exec.Cmd {
	options := []string{action, "-mod=readonly"}
	if len(tags) > 0 {
		options = append(options, "-tags="+strings.Join(slices.Concat(tags, uiBuildTags), ","))
	}
	return exec.CommandContext(ctx, "go", append(options, args...)...)
}

// A downstream assembly can reintroduce a driver directly, even when the
// bundled preset excludes it. Check the product's real transitive imports.
func (g graph) leaks(p buildprofile.Plan) map[string][]string {
	paths := make(map[string][]string)
	prev := g.parents()
	if !slices.Contains(p.Groups, "llama") {
		if _, found := g.packages[aliases["decision"]]; found {
			paths[aliases["decision"]] = chain(prev, aliases["decision"])
		}
	}
	for _, name := range p.Omitted {
		for path := range g.packages {
			if implementation(name, path) {
				paths[path] = chain(prev, path)
			}
		}
	}
	return paths
}

func implementation(name, path string) bool {
	if path == aliases[name] {
		return true
	}
	if name == "remote" {
		return strings.HasPrefix(path, "github.com/libp2p/") || strings.HasPrefix(path, base+"modules/connections/")
	}
	if name == "terminal" {
		return strings.Contains(path, "/modules/code/terminal/")
	}
	if name == "knowledge" && strings.HasPrefix(path, base+"internal/node/knowledge/") {
		return path != base+"internal/node/knowledge/contract"
	}
	if name == "browser" && path == base+"internal/desktop/chrome" {
		return true
	}
	if name == "onnx" && (path == aliases["ocr"] || path == base+"internal/localmodels/embedding" || path == base+"internal/speech") {
		return true
	}
	if name == "speech" && path == base+"internal/speech" {
		return true
	}
	return strings.HasPrefix(path, base+"modules/"+name+"/")
}
