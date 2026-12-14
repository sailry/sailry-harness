package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/buildprofile"
	"github.com/sailry/sailry-harness/sdk/kernel"
)

// Products keep their own module catalog. Entries name exported symbols, never
// snippets of Go. Configuration and side effects belong in product factories.
type manifest struct {
	Version int          `json:"version"`
	Enabled []string     `json:"enabled"`
	Omit    []string     `json:"omit"`
	Modules []descriptor `json:"modules"`
}
type descriptor struct {
	ID       string   `json:"id"`
	Requires []string `json:"requires,omitempty"`
	Desktop  string   `json:"desktop,omitempty"`
	Host     string   `json:"host,omitempty"`
	Kernel   string   `json:"kernel,omitempty"`
}

func initialManifest() manifest {
	return manifest{Version: 1, Enabled: []string{}, Omit: []string{}, Modules: []descriptor{
		{ID: "bot", Desktop: base + "sdk/desktop/bot.Register()", Host: base + "sdk/native/bot.Module()"},
		{ID: "projects", Desktop: base + "sdk/desktop/projects.Register", Host: base + "sdk/native/projects.Module()"},
	}}
}

func readManifest(path string) (manifest, error) {
	var m manifest
	data, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err = d.Decode(&m); err != nil {
		return m, err
	}
	if d.Decode(new(any)) != io.EOF || m.Version != 1 {
		return m, errors.New("expected one version 1 module manifest")
	}
	return m, nil
}

func (m manifest) selected() ([]descriptor, error) {
	var graph []kernel.Module
	entries := map[string]descriptor{}
	for _, v := range m.Modules {
		if v.Desktop == "" && v.Host == "" && v.Kernel == "" {
			return nil, fmt.Errorf("no factories for %q", v.ID)
		}
		graph = append(graph, kernel.Module{ID: v.ID, Requires: v.Requires})
		entries[v.ID] = v
	}
	if _, err := kernel.Order(graph); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, id := range m.Enabled {
		if seen[id] {
			return nil, fmt.Errorf("duplicate root %q", id)
		}
		seen[id] = true
	}
	order, err := kernel.Select(graph, m.Enabled...)
	if err != nil {
		return nil, err
	}
	omitted, err := buildprofile.Resolve(strings.Join(m.Omit, ","), false)
	if err != nil {
		return nil, err
	}
	var selected []descriptor
	for _, v := range order {
		if slices.Contains(omitted.Omitted, v.ID) {
			return nil, fmt.Errorf("module %q is also omitted", v.ID)
		}
		selected = append(selected, entries[v.ID])
	}
	return selected, nil
}

func (m *manifest) edit(op string, ids []string) error {
	plan, err := buildprofile.Resolve(strings.Join(m.Omit, ","), false)
	if err != nil {
		return err
	}
	if slices.Contains(m.Omit, "all") {
		m.Omit = append([]string{}, plan.Omitted...)
	}
	all, _ := buildprofile.Resolve("all", false)
	for _, id := range ids {
		declared := slices.ContainsFunc(m.Modules, func(v descriptor) bool { return v.ID == id })
		optional := slices.Contains(all.Omitted, id)
		if !declared && !optional {
			return fmt.Errorf("unknown module %q", id)
		}
		if declared {
			m.Enabled = toggle(m.Enabled, id, op == "add")
		}
		if optional {
			m.Omit = toggle(m.Omit, id, op == "remove")
		}
	}
	selected, err := m.selected()
	if err != nil {
		return err
	}
	if op == "remove" {
		for _, v := range selected {
			if slices.Contains(ids, v.ID) {
				return fmt.Errorf("module %q is still required by another selection", v.ID)
			}
		}
	}
	return nil
}

func toggle(ids []string, id string, add bool) []string {
	if add {
		if !slices.Contains(ids, id) {
			return append(ids, id)
		}
		return ids
	}
	return slices.DeleteFunc(ids, func(name string) bool { return name == id })
}

func modulesCommand(ctx context.Context, args []string, out, stderr io.Writer) int {
	f := flag.NewFlagSet("modules", flag.ContinueOnError)
	f.SetOutput(stderr)
	file := f.String("file", "harness.modules.json", "product module manifest")
	dir := f.String("out", "", "assembly output directory")
	check := f.Bool("check", false, "verify generated files without writing")
	js := f.Bool("json", false, "print the resolved selection as JSON")
	tags := f.Bool("tags", false, "print the build tags only")
	if f.Parse(args[1:]) != nil {
		return 2
	}
	op := args[0]
	edits := op == "add" || op == "remove"
	if edits != (f.NArg() > 0) || *check && op != "generate" || *tags && *js || *dir != "" && op != "generate" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	m := initialManifest()
	var err error
	if op != "init" {
		m, err = readManifest(*file)
	}
	if err == nil && edits {
		err = m.edit(op, f.Args())
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	selected, err := m.selected()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	p, _ := buildprofile.Resolve(strings.Join(m.Omit, ","), false)
	switch op {
	case "init", "add", "remove":
		data, _ := json.MarshalIndent(m, "", "  ")
		err = writeFile(*file, append(data, '\n'), op == "init")
	case "list":
	case "generate":
		if *dir == "" {
			*dir = filepath.Join(filepath.Dir(*file), "assembly")
		}
		err = generate(ctx, *dir, m, selected, *check)
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *js {
		err = json.NewEncoder(out).Encode(struct {
			Selected []descriptor      `json:"selected"`
			Plan     buildprofile.Plan `json:"plan"`
		}{selected, p})
	} else {
		if !*tags {
			for _, v := range selected {
				fmt.Fprintf(out, "module %s requires %v\n", v.ID, v.Requires)
			}
		}
		err = writePlan(out, p, false, *tags)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	return 0
}

const generatedHeader = "// Code generated by harness modules generate. DO NOT EDIT.\n"

type target struct {
	name, api string
	factory   func(descriptor) string
}

var targets = []target{
	{"desktop", "sdk/desktop", func(d descriptor) string { return d.Desktop }},
	{"host", "sdk/native/node/api", func(d descriptor) string { return d.Host }},
	{"kernel", "sdk/kernel", func(d descriptor) string { return d.Kernel }},
}

func render(t target, selected []descriptor) ([]byte, error) {
	var imports, body strings.Builder
	aliases := map[string]string{base + t.api: "api"}
	fmt.Fprintf(&imports, "%spackage %s\n\nimport (\napi %q\n", generatedHeader, t.name, base+t.api)
	for _, d := range selected {
		spec := t.factory(d)
		if spec == "" {
			continue
		}
		i := strings.LastIndexByte(spec, '.')
		if i < 1 || strings.ContainsAny(spec[:i], "\n\t \\:\"") {
			return nil, fmt.Errorf("invalid import for %s", d.ID)
		}
		path, symbol := spec[:i], spec[i+1:]
		name := strings.TrimSuffix(symbol, "()")
		if !token.IsIdentifier(name) || !token.IsExported(name) {
			return nil, fmt.Errorf("invalid factory for %s", d.ID)
		}
		alias, ok := aliases[path]
		if !ok {
			alias = fmt.Sprintf("m%d", len(aliases))
			aliases[path] = alias
			fmt.Fprintf(&imports, "%s %q\n", alias, path)
		}
		fmt.Fprintf(&body, "%s.%s,\n", alias, symbol)
	}
	if body.Len() == 0 {
		return nil, nil
	}
	return format.Source([]byte(imports.String() + ")\n\nfunc Modules() []api.Module {return []api.Module{\n" + body.String() + "}}\n"))
}

type assemblyLock struct {
	Generator string            `json:"generator"`
	SDK       string            `json:"sdk"`
	Digest    string            `json:"manifestSHA256"`
	Modules   []string          `json:"modules"`
	Desktop   buildprofile.Plan `json:"desktop"`
	Host      buildprofile.Plan `json:"host"`
}

func generate(ctx context.Context, dir string, m manifest, selected []descriptor, check bool) error {
	data, _ := json.Marshal(m)
	version, err := goCommand(ctx, "list", nil, "-m", "-f", "{{if .Main}}workspace{{else if .Replace}}{{if .Replace.Version}}{{.Replace.Version}}{{else}}local{{end}}{{else}}{{.Version}}{{end}}", strings.TrimSuffix(base, "/")).Output()
	if err != nil {
		return fmt.Errorf("resolve Harness SDK from the product Go module: %w", err)
	}
	lock := assemblyLock{Generator: "harness modules generate", SDK: strings.TrimSpace(string(version)), Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
	for _, d := range selected {
		lock.Modules = append(lock.Modules, d.ID)
	}
	omit := strings.Join(m.Omit, ",")
	lock.Desktop, _ = buildprofile.Resolve(omit, false)
	lock.Host, _ = buildprofile.Resolve(omit, true)
	type change struct {
		path string
		data []byte
	}
	var changes []change
	for _, t := range targets {
		src, err := render(t, selected)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, t.name, "modules.gen.go")
		old, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && !bytes.HasPrefix(old, []byte(generatedHeader)) {
			return fmt.Errorf("refusing to replace %s", path)
		}
		if !bytes.Equal(old, src) {
			changes = append(changes, change{path, src})
		}
	}
	path := filepath.Join(dir, "harness.lock.json")
	buf, _ := json.MarshalIndent(lock, "", "  ")
	buf = append(buf, '\n')
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil {
		var prev assemblyLock
		if json.Unmarshal(old, &prev) != nil || prev.Generator != lock.Generator {
			return fmt.Errorf("refusing to replace %s", path)
		}
	}
	if !bytes.Equal(old, buf) {
		changes = append(changes, change{path, buf})
	}
	for _, item := range changes {
		if check {
			return fmt.Errorf("outdated generated file %s", item.path)
		}
		if item.data == nil {
			err = os.Remove(item.path)
		} else {
			err = writeFile(item.path, item.data, false)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func writeFile(path string, data []byte, create bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".harness-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if create {
		return os.Link(f.Name(), path)
	}
	return os.Rename(f.Name(), path)
}
