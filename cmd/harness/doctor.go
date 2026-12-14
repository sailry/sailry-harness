package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/buildprofile"
	"github.com/sailry/sailry-harness/internal/shipped"
	"github.com/sailry/sailry-harness/sdk/kernel"
)

type diagnostics struct {
	Registry string   `json:"registry,omitempty"`
	Scope    string   `json:"scope,omitempty"`
	Modules  int      `json:"modules,omitempty"`
	Routes   int      `json:"routes,omitempty"`
	Bundle   string   `json:"bundle,omitempty"`
	Verified []string `json:"verifiedFiles,omitempty"`
	Issues   []string `json:"issues,omitempty"`
}

func (d *diagnostics) issue(format string, args ...any) {
	d.Issues = append(d.Issues, fmt.Sprintf(format, args...))
}

func (d *diagnostics) registry(path string, p buildprofile.Plan, selected []descriptor, required []string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var r kernel.Registry
	if json.Unmarshal(data, &r) != nil || r.Scope == "" {
		return fmt.Errorf("invalid registry %q", path)
	}
	d.Registry = path
	d.Scope = r.Scope
	d.Modules = len(r.Modules)
	d.Routes = len(r.Routes)
	modules := map[string]bool{}
	for _, m := range r.Modules {
		if m.ID == "" || modules[m.ID] {
			d.issue("invalid or duplicate module %q", m.ID)
		}
		for _, dep := range m.Requires {
			if !modules[dep] {
				d.issue("%s requires earlier module %s", m.ID, dep)
			}
		}
		modules[m.ID] = true
	}
	for _, item := range selected {
		if (r.Scope == "node" && item.Host != "") || (r.Scope == "kernel" && item.Kernel != "") {
			if !modules[item.ID] {
				d.issue("missing selected module %s", item.ID)
			}
		}
	}
	if r.Scope == "node" {
		for _, omitted := range p.Omitted {
			if modules[omitted] {
				d.issue("omitted module %s still registered", omitted)
			}
			switch omitted {
			case "browser":
				if modules["external-browser"] {
					d.issue("external browser still registered")
				}
			case "media", "decision", "knowledge", "speech":
				if modules["ai-"+omitted] {
					d.issue("omitted module ai-%s still registered", omitted)
				}
			}
		}
	}
	endpoints := map[string]bool{}
	seen := map[[3]string]bool{}
	last := map[string]kernel.Route{}
	for _, route := range r.Routes {
		if route.Name == "" {
			d.issue("empty %s route", route.Kind)
		}
		endpoints[route.Kind+":"+route.Name] = true
		if route.Kind == "event" {
			prev := last[route.Name]
			if route.Order != prev.Order+1 || prev.Order > 0 && route.Priority > prev.Priority {
				d.issue("incorrect dispatch order for event %s", route.Name)
			}
			last[route.Name] = route
			if route.Listener == "" {
				continue
			}
		} else if !modules[route.Owner] {
			d.issue("unknown owner %s for %s %s", route.Owner, route.Kind, route.Name)
		}
		key := [3]string{route.Kind, route.Name}
		switch route.Kind {
		case "event":
			key[2] = route.Listener
		case "service", "request":
			key[2] = route.Contract
		case "provider":
			key[2] = route.Owner
		case "topic", "command", "wake":
		default:
			d.issue("unknown route kind %s", route.Kind)
		}
		if seen[key] {
			d.issue("duplicate %s route %s", route.Kind, route.Name)
		}
		seen[key] = true
	}
	for _, key := range required {
		if name, ok := strings.CutPrefix(key, "module:"); ok {
			if !modules[name] {
				d.issue("missing module %s", name)
			}
		} else if !endpoints[key] {
			d.issue("missing route %s", key)
		}
	}
	return nil
}

// A supplied bundle is the staged native resource directory. Check library
// bytes against the seal and reject leftover assets after a profile change.
func (d *diagnostics) bundle(path string, p buildprofile.Plan) {
	d.Bundle = path
	goos, arch := os.Getenv("GOOS"), os.Getenv("GOARCH")
	if goos == "" {
		goos = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	seal, err := shipped.Read(path, goos+"/"+arch)
	if err != nil {
		d.issue("native seal: %v", err)
		return
	}
	for _, file := range seal.Files {
		if err := seal.Check(path, file.Name); err != nil {
			d.issue("%s: %v", file.Name, err)
		} else {
			d.Verified = append(d.Verified, file.Name)
		}
	}
	prefix, suffix := "lib", ".so"
	switch goos {
	case "darwin":
		suffix = ".dylib"
	case "windows":
		prefix, suffix = "", ".dll"
	}
	names := map[string]string{"onnx": "onnxruntime", "speech": "sherpa-onnx-c-api", "turso": "turso_sync_sdk_kit", "capture": "sailry-capture", "helper": "helpers", "python": "python", "llama": "llama-runtime.json"}
	for group, file := range names {
		library := group != "helper" && group != "python" && group != "llama"
		if library {
			file = prefix + file + suffix
		}
		loc := filepath.Join(path, file)
		info, err := os.Lstat(loc)
		if !slices.Contains(p.Groups, group) {
			if err == nil {
				d.issue("excluded native asset %s is present", file)
			}
			continue
		}
		if err != nil {
			d.issue("missing native asset %s", file)
			continue
		}
		if library {
			if _, ok := seal.File(file); !ok {
				d.issue("unsealed library %s", file)
			}
		} else if group == "llama" {
			if !info.Mode().IsRegular() || info.Size() == 0 {
				d.issue("invalid %s", file)
			}
		} else if items, err := os.ReadDir(loc); !info.IsDir() || err != nil || len(items) == 0 {
			d.issue("empty or invalid %s directory", file)
		}
	}
	if !slices.Contains(p.Groups, "llama") {
		entries, _ := os.ReadDir(path)
		for _, entry := range entries {
			name := strings.ToLower(strings.TrimPrefix(entry.Name(), "lib"))
			if strings.HasPrefix(name, "ggml") || strings.HasPrefix(name, "llama.") {
				d.issue("excluded local model library %s is present", entry.Name())
			}
		}
	}
	slices.Sort(d.Issues)
}
