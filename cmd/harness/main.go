// Command harness inspects Go imports and build sizes without starting an app.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/buildprofile"
)

const usage = `Usage:
  harness why [--deny] <package> [alias or import path ...]
  harness graph <package>
  harness check [--profile minimal] <package>
  harness size <package>
  harness modules [--host] [--tags]
  harness modules init|list|add|remove|generate [--file PATH] [--out DIR] [--check] [IDs...]
  harness doctor [--host] [--manifest FILE] [--registry FILE] [--require kind:name] [--bundle DIR] <package>
Build commands accept --json and --omit name,name or --omit all.
  harness trace (--turn ID | --list) [--json] [file or directory]
  harness event history [--name NAME] [--module ID] [--json] [file or directory]
  harness event [--name NAME] [--module ID] [--kind KIND] [--scope SCOPE] [--json] [snapshot or directory]
  harness event source [--name NAME] [--module ID] [--kind KIND] [--omit list] [--json] <package>
Use modules --tags for a go build tag list. Doctor checks imports and builds the entry.`

type report struct {
	Diagnostics *diagnostics        `json:"diagnostics,omitempty"`
	Plan        *buildprofile.Plan  `json:"plan,omitempty"`
	Root        string              `json:"root"`
	Packages    int                 `json:"packages"`
	Modules     []string            `json:"modulePackages"`
	Paths       map[string][]string `json:"paths,omitempty"`
	Imports     map[string][]string `json:"imports,omitempty"`
	Kind        string              `json:"kind,omitempty"`
	Bytes       int64               `json:"bytes,omitempty"`
	Passed      *bool               `json:"passed,omitempty"`
}

func buildSize(ctx context.Context, entry string, tags []string, stderr io.Writer) (int64, error) {
	dir, err := os.MkdirTemp("", "harness-size-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "output")
	cmd := goCommand(ctx, "build", tags, "-ldflags=-s -w", "-o", file, "--", entry)
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("go build %s: %w", entry, err)
	}
	info, err := os.Stat(file)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (r report) write(w io.Writer, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	if r.Plan != nil {
		if err := writePlan(w, *r.Plan, false, false); err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "%s: %d packages including standard library, %d Harness module packages\n", r.Root, r.Packages, len(r.Modules))
	for _, path := range slices.Sorted(maps.Keys(r.Imports)) {
		fmt.Fprintf(w, "%s -> %s\n", path, strings.Join(r.Imports[path], ", "))
	}
	for _, label := range slices.Sorted(maps.Keys(r.Paths)) {
		route := strings.Join(r.Paths[label], " -> ")
		if route == "" {
			route = "absent"
		}
		fmt.Fprintf(w, "%s: %s\n", label, route)
	}
	if d := r.Diagnostics; d != nil {
		if d.Registry != "" {
			fmt.Fprintf(w, "%s: %d registered modules, %d routes\n", d.Scope, d.Modules, d.Routes)
		}
		if d.Bundle != "" {
			fmt.Fprintf(w, "bundle: %d verified files\n", len(d.Verified))
		}
		for _, issue := range d.Issues {
			fmt.Fprintln(w, issue)
		}
	}
	if r.Kind != "" {
		fmt.Fprintf(w, "%s: %d bytes (%.2f MiB)\n", r.Kind, r.Bytes, float64(r.Bytes)/(1<<20))
	}
	if r.Passed != nil {
		label := "minimal"
		if r.Plan != nil {
			label = "doctor"
		}
		fmt.Fprintf(w, "%s: passed=%t\n", label, *r.Passed)
	}
	return nil
}

func run(ctx context.Context, args []string, out, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	command := args[0]
	if command == "modules" && len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		return modulesCommand(ctx, args[1:], out, stderr)
	}
	switch command {
	case "event":
		return event(ctx, args[1:], out, stderr)
	case "trace":
		return trace(args[1:], out, stderr)
	case "--help", "-h", "help":
		fmt.Fprintln(out, usage)
		return 0
	case "why", "check", "graph", "size", "modules", "doctor":
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	var asJSON, deny, host, tagsOnly bool
	var omit, manifestPath, registry, bundle string
	var required []string
	var selected []descriptor
	var positional []string
	for i := 1; i < len(args); i++ {
		arg := args[i]
		switch {
		case command == "doctor" && (arg == "--manifest" || arg == "--registry" || arg == "--bundle" || arg == "--require"):
			i++
			if i >= len(args) || args[i] == "" || strings.HasPrefix(args[i], "-") {
				fmt.Fprintln(stderr, "missing value for", arg)
				return 2
			}
			switch arg {
			case "--manifest":
				manifestPath = args[i]
			case "--registry":
				registry = args[i]
			case "--bundle":
				bundle = args[i]
			case "--require":
				required = append(required, args[i])
			}
		case (command == "modules" || command == "doctor") && arg == "--host":
			host = true
		case command == "modules" && arg == "--tags":
			tagsOnly = true
		case arg == "--omit" || strings.HasPrefix(arg, "--omit="):
			if omit != "" {
				fmt.Fprintln(stderr, "use a single --omit list")
				return 2
			}
			if arg == "--omit" {
				i++
				if i < len(args) {
					omit = args[i]
				}
			} else {
				omit = strings.TrimPrefix(arg, "--omit=")
			}
			if omit == "" {
				fmt.Fprintln(stderr, "--omit needs a module list")
				return 2
			}
		case arg == "--json":
			asJSON = true
		case command == "why" && arg == "--deny":
			deny = true
		case command == "check" && arg == "--profile=minimal":
		case command == "check" && arg == "--profile" && i+1 < len(args) && args[i+1] == "minimal":
			i++
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(stderr, "invalid option:", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}
	if len(required) > 0 && registry == "" {
		fmt.Fprintln(stderr, "--require needs --registry")
		return 2
	}
	if manifestPath != "" {
		if omit != "" {
			fmt.Fprintln(stderr, "choose --manifest or --omit")
			return 2
		}
		m, err := readManifest(manifestPath)
		if err == nil {
			selected, err = m.selected()
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		omit = strings.Join(m.Omit, ",")
	}
	plan, err := buildprofile.Resolve(omit, host)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if command == "modules" {
		if len(positional) != 0 || tagsOnly && asJSON {
			fmt.Fprintln(stderr, usage)
			return 2
		}
		if err := writePlan(out, plan, asJSON, tagsOnly); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		return 0
	}
	if len(positional) == 0 || command != "why" && len(positional) != 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	entry := positional[0]
	g, err := list(ctx, entry, plan.Tags, stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	r := report{Root: g.root, Packages: len(g.packages), Modules: []string{}}
	for path := range g.packages {
		if strings.HasPrefix(path, base+"modules/") {
			r.Modules = append(r.Modules, path)
		}
	}
	slices.Sort(r.Modules)
	code := 0
	switch command {
	case "why":
		targets := positional[1:]
		if len(targets) == 0 {
			targets = slices.Sorted(maps.Keys(aliases))
		}
		r.Paths = map[string][]string{}
		prev := g.parents()
		for _, name := range targets {
			target := name
			if alias, ok := aliases[name]; ok {
				target = alias
			}
			path := chain(prev, target)
			r.Paths[name] = path
			if deny && len(path) > 0 {
				code = 1
			}
		}
	case "graph":
		r.Imports = map[string][]string{}
		for path, pkg := range g.packages {
			r.Imports[path] = append([]string{}, pkg.Imports...)
		}
	case "check":
		r.Paths = g.violations()
		passed := len(r.Paths) == 0
		r.Passed = &passed
		if !passed {
			code = 1
		}
	case "doctor":
		r.Plan = &plan
		r.Paths = g.leaks(plan)
		d := new(diagnostics)
		if registry != "" {
			if err := d.registry(registry, plan, selected, required); err != nil {
				fmt.Fprintln(stderr, err)
				return 2
			}
			r.Diagnostics = d
		}
		if bundle != "" {
			d.bundle(bundle, plan)
			r.Diagnostics = d
		}
		passed := len(r.Paths) == 0 && len(d.Issues) == 0
		r.Passed = &passed
		if !passed {
			code = 1
			break
		}
		fallthrough
	case "size":
		r.Kind = "archive"
		if g.packages[g.root].Name == "main" {
			r.Kind = "executable"
		}
		r.Bytes, err = buildSize(ctx, entry, plan.Tags, stderr)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if err := r.write(out, asJSON); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	return code
}

func main() { os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr)) }
