package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/sdk/kernel"
)

type eventReport struct {
	File string `json:"file"`
	kernel.Registry
}

func event(ctx context.Context, args []string, out, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "history" {
		return history(args[1:], out, stderr)
	}
	if len(args) > 0 && args[0] == "source" {
		return eventSource(ctx, args[1:], out, stderr)
	}
	f := flag.NewFlagSet("event", flag.ContinueOnError)
	f.SetOutput(stderr)
	name := f.String("name", "", "exact event or route name")
	owner := f.String("module", "", "exact owner module ID")
	kind := f.String("kind", "", "event, request, service, topic, command, wake, provider, capability or driver")
	scope := f.String("scope", "", "registry scope")
	js := f.Bool("json", false, "write JSON")
	if err := f.Parse(args); err != nil || f.NArg() > 1 {
		return 2
	}
	path := f.Arg(0)
	if path == "" {
		path = os.Getenv("SAILRY_EVENT_DIR")
	}
	if path == "" {
		fmt.Fprintln(stderr, "set SAILRY_EVENT_DIR when starting the app, or supply a registry file or directory")
		return 2
	}
	files, err := registryFiles(path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	var reports []eventReport
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		var r kernel.Registry
		if json.Unmarshal(data, &r) != nil || r.Scope == "" {
			fmt.Fprintf(stderr, "invalid event registry %q\n", file)
			return 2
		}
		if *scope != "" && *scope != r.Scope {
			continue
		}
		r.Routes = slices.DeleteFunc(r.Routes, func(route kernel.Route) bool {
			return *name != "" && route.Name != *name || *owner != "" && route.Owner != *owner || *kind != "" && route.Kind != *kind
		})
		if *name != "" || *kind != "" || *owner != "" {
			keep := map[string]bool{}
			if *owner != "" && *name == "" && *kind == "" {
				keep[*owner] = true
			}
			for _, route := range r.Routes {
				keep[route.Owner] = true
			}
			// Modules are in boot order, so a reverse pass finds all prerequisites.
			for _, m := range slices.Backward(r.Modules) {
				if keep[m.ID] {
					for _, dep := range m.Requires {
						keep[dep] = true
					}
				}
			}
			r.Modules = slices.DeleteFunc(r.Modules, func(m kernel.ModuleInfo) bool { return !keep[m.ID] })
			if len(r.Routes) == 0 && len(r.Modules) == 0 {
				continue
			}
		}
		reports = append(reports, eventReport{File: filepath.Base(file), Registry: r})
	}
	if len(reports) == 0 {
		fmt.Fprintln(stderr, "no matching registration")
		return 1
	}
	if *js {
		if err := json.NewEncoder(out).Encode(reports); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		return 0
	}
	for _, r := range reports {
		fmt.Fprintf(out, "%s [%s]\n", r.File, r.Scope)
		for _, m := range r.Modules {
			fmt.Fprintf(out, "  module %s", m.ID)
			if len(m.Requires) > 0 {
				fmt.Fprintf(out, " requires %s", strings.Join(m.Requires, ", "))
			}
			fmt.Fprintln(out)
		}
		for _, v := range r.Routes {
			fmt.Fprintf(out, "  %s %s", v.Kind, v.Name)
			if v.Order > 0 {
				fmt.Fprintf(out, " #%d priority=%d isolated=%t", v.Order, v.Priority, v.Isolated)
			}
			if v.Owner != "" {
				fmt.Fprintf(out, " -> %s", v.Owner)
			}
			if v.Listener != "" && v.Listener != "module:"+v.Owner {
				fmt.Fprintf(out, " listener=%s", v.Listener)
			}
			if v.Contract != "" {
				fmt.Fprintf(out, " [%s]", v.Contract)
			}
			fmt.Fprintln(out)
		}
	}
	return 0
}

func registryFiles(path string) ([]string, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !stat.IsDir() {
		return []string{path}, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if ok, _ := filepath.Match("events-*.json", entry.Name()); ok && entry.Type().IsRegular() {
			files = append(files, filepath.Join(path, entry.Name()))
		}
	}
	return files, nil
}
