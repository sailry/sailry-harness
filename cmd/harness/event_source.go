package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/buildprofile"
)

var providerNames = []string{"OCRPageProvider", "TranscriptionProvider", "EmbeddingProvider", "DecisionProvider", "AIAdapter", "AICapabilityProvider", "AISpecProvider"}

type eventSite struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Symbol  string `json:"symbol"`
	Module  string `json:"module,omitempty"`
	Package string `json:"package"`
	File    string `json:"file"`
	Line    int    `json:"line"`
}

func eventSource(ctx context.Context, args []string, out, stderr io.Writer) int {
	f := flag.NewFlagSet("event source", flag.ContinueOnError)
	f.SetOutput(stderr)
	name := f.String("name", "", "exact event, request or provider interface name")
	kind := f.String("kind", "", "definition, subscribe, emit, handle, request or provider")
	module := f.String("module", "", "declaring module ID")
	omit := f.String("omit", "", "comma-separated omitted modules")
	asJSON := f.Bool("json", false, "write JSON")
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		args = append(slices.Clone(args[1:]), args[0])
	}
	if f.Parse(args) != nil || f.NArg() != 1 || f.Arg(0) == "" {
		fmt.Fprintln(stderr, "usage: harness event source <package> [--name NAME] [--kind KIND] [--module ID] [--omit list] [--json]")
		return 2
	}
	plan, err := buildprofile.Resolve(*omit, false)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	sites, err := eventSites(ctx, f.Arg(0), plan.Tags, *kind, *name, stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	sites = slices.DeleteFunc(sites, func(s eventSite) bool {
		return *name != "" && s.Name != *name || *module != "" && s.Module != *module || *kind != "" && s.Kind != *kind
	})
	if len(sites) == 0 {
		fmt.Fprintln(stderr, "no matching static candidates")
		return 1
	}
	if *asJSON {
		err = json.NewEncoder(out).Encode(struct {
			Static     bool        `json:"static"`
			Candidates []eventSite `json:"candidates"`
		}{true, sites})
	} else {
		_, err = fmt.Fprintln(out, "Static candidates (runtime registration and delivery are not verified)")
		for _, s := range sites {
			if err != nil {
				break
			}
			_, err = fmt.Fprintf(out, "%s  %s %s  module=%s  %s  %s:%d\n", s.Name, s.Kind, s.Symbol, cmp.Or(s.Module, "-"), s.Package, s.File, s.Line)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	return 0
}

func kernelPackage(path string) bool {
	return path == base+"internal/kernel" || path == base+"sdk/kernel"
}

// Use the caller's actual build selection and export data. Type identities
// survive aliases and distinguish the event bus from unrelated UI methods.
func eventSites(ctx context.Context, entry string, tags []string, kind, name string, stderr io.Writer) ([]eventSite, error) {
	providers := (kind == "" || kind == "provider") && (name == "" || slices.Contains(providerNames, name))
	cmd := goCommand(ctx, "list", tags, "-deps", "-export", "-json=ImportPath,Imports,DepOnly,Dir,GoFiles,CgoFiles,Export", "--", entry)
	cmd.Stderr = stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list %s: %w", entry, err)
	}
	fset := token.NewFileSet()
	archives := map[string]string{}
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) { return os.Open(archives[path]) })
	usesKernel := map[string]bool{}
	usesNative := map[string]bool{}
	var native *types.Package
	sites := map[eventSite]bool{}
	roots := 0
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var p struct {
			listed
			Dir, Export       string
			GoFiles, CgoFiles []string
		}
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		if !p.DepOnly {
			roots++
		}
		archives[p.ImportPath] = p.Export
		// go list -deps visits dependencies before their importers.
		if kernelPackage(p.ImportPath) {
			usesKernel[p.ImportPath] = true
			continue
		}
		if !slices.ContainsFunc(p.Imports, func(path string) bool { return usesKernel[path] }) {
			continue
		}
		usesKernel[p.ImportPath] = true
		if providers && p.ImportPath == base+"internal/node/moduleapi" {
			usesNative[p.ImportPath] = true
			native, err = imp.Import(p.ImportPath)
			if err != nil {
				return nil, err
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var api *types.Package
		if native != nil && slices.ContainsFunc(p.Imports, func(path string) bool { return usesNative[path] }) {
			usesNative[p.ImportPath] = true
			api = native
		}
		if kind == "provider" && api == nil {
			continue
		}
		var files []*ast.File
		for _, name := range append(p.GoFiles, p.CgoFiles...) {
			file, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			files = append(files, file)
		}
		if err := scanEventPackage(fset, imp, api, p.ImportPath, files, sites); err != nil {
			return nil, err
		}
	}
	if roots != 1 {
		return nil, fmt.Errorf("%q must match one Go package", entry)
	}
	return slices.SortedFunc(maps.Keys(sites), func(a, b eventSite) int {
		return cmp.Or(
			cmp.Compare(a.Name, b.Name), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Package, b.Package),
			cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Symbol, b.Symbol), cmp.Compare(a.Module, b.Module),
		)
	}), nil
}

func eventIdent(expr ast.Expr) *ast.Ident {
	switch v := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return v
	case *ast.SelectorExpr:
		return v.Sel
	case *ast.IndexExpr:
		return eventIdent(v.X)
	case *ast.IndexListExpr:
		return eventIdent(v.X)
	}
	return nil
}

func eventString(v constant.Value) string {
	if v != nil && v.Kind() == constant.String {
		return constant.StringVal(v)
	}
	return ""
}

// The event name follows the scope, context, or kit, depending on the API.
func eventOperation(fn *types.Func) (kind string, arg int) {
	if fn == nil || fn.Pkg() == nil || !kernelPackage(fn.Pkg().Path()) {
		return "", 0
	}
	if recv := fn.Signature().Recv(); recv != nil {
		ptr, ok := recv.Type().(*types.Pointer)
		if !ok {
			return "", 0
		}
		named, ok := ptr.Elem().(*types.Named)
		if !ok || named.Obj().Name() != "EventBus" {
			return "", 0
		}
		switch fn.Name() {
		case "On", "OnRaw":
			return "subscribe", 0
		case "Emit", "EmitRaw":
			return "emit", 1
		}
	} else {
		switch fn.Name() {
		case "On":
			return "subscribe", 1
		case "Handle":
			return "handle", 1
		case "Request":
			return "request", 2
		}
	}
	return "", 0
}

func scanEventPackage(fset *token.FileSet, imp types.Importer, native *types.Package, path string, files []*ast.File, sites map[eventSite]bool) error {
	// Type-check only packages with potential calls or modules. Desktop
	// applications can import the kernel through hundreds of unrelated files.
	calls := map[*ast.CallExpr][]ast.Node{}
	ids := map[token.Pos]ast.Expr{}
	for _, file := range files {
		ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
			// Only constant module IDs can be resolved without running the product.
			if fn, ok := n.(*ast.FuncDecl); native != nil && ok && fn.Recv != nil && fn.Name.Name == "ID" && fn.Body != nil && len(fn.Body.List) == 1 {
				if ret, ok := fn.Body.List[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
					ids[fn.Name.Pos()] = ret.Results[0]
				}
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id := eventIdent(call.Fun); id != nil && slices.Contains([]string{"On", "OnRaw", "Emit", "EmitRaw", "Handle", "Request"}, id.Name) {
				calls[call] = slices.Clone(stack)
			}
			return true
		})
	}
	if len(calls) == 0 && native == nil {
		return nil
	}
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	conf := types.Config{Importer: imp, FakeImportC: true}
	pkg, err := conf.Check(path, fset, files, info)
	if err != nil {
		return err
	}
	module := ""
	if id, ok := pkg.Scope().Lookup("ModuleID").(*types.Const); ok {
		module = eventString(id.Val())
	}
	if native != nil {
		providerSites(fset, native, pkg, info, ids, sites)
	}
	for call, stack := range calls {
		fn, _ := info.Uses[eventIdent(call.Fun)].(*types.Func)
		kind, index := eventOperation(fn)
		if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
			if selection := info.Selections[sel]; selection != nil && selection.Kind() == types.MethodExpr {
				index++
			}
		}
		if kind == "" || index >= len(call.Args) {
			continue
		}
		arg := call.Args[index]
		event := cmp.Or(eventString(info.Types[arg].Value), "<dynamic>")
		owner := module
		for _, ancestor := range stack {
			lit, ok := ancestor.(*ast.CompositeLit)
			if !ok {
				continue
			}
			typ, ok := types.Unalias(info.TypeOf(lit)).(*types.Named)
			if !ok || typ.Obj().Pkg() == nil || !kernelPackage(typ.Obj().Pkg().Path()) || typ.Obj().Name() != "Module" {
				continue
			}
			for _, elem := range lit.Elts {
				if kv, ok := elem.(*ast.KeyValueExpr); ok && types.ExprString(kv.Key) == "ID" {
					owner = eventString(info.Types[kv.Value].Value)
				}
			}
		}
		symbol := "kernel." + fn.Name()
		if fn.Signature().Recv() != nil {
			symbol = "EventBus." + fn.Name()
		}
		pos := fset.Position(call.Pos())
		sites[eventSite{event, kind, symbol, owner, path, pos.Filename, pos.Line}] = true
		if c, ok := info.Uses[eventIdent(arg)].(*types.Const); ok && c.Pkg() != nil {
			p := fset.Position(c.Pos())
			declaredBy := ""
			if c.Pkg().Path() == path {
				declaredBy = module
			}
			sites[eventSite{event, "definition", c.Name(), declaredBy, c.Pkg().Path(), p.Filename, p.Line}] = true
		}
	}
	return nil
}

// A candidate must implement both the Node Module contract and an inference
// interface from the inspected build. Matching names alone are insufficient.
func providerSites(fset *token.FileSet, native, pkg *types.Package, info *types.Info, ids map[token.Pos]ast.Expr, sites map[eventSite]bool) {
	contract := func(name string) *types.Interface {
		if obj := native.Scope().Lookup(name); obj != nil {
			iface, _ := obj.Type().Underlying().(*types.Interface)
			return iface
		}
		return nil
	}
	mod := contract("Module")
	if mod == nil {
		return
	}
	for _, name := range pkg.Scope().Names() {
		obj, ok := pkg.Scope().Lookup(name).(*types.TypeName)
		if !ok || obj.IsAlias() {
			continue
		}
		ptr := types.NewPointer(obj.Type())
		if !types.Implements(ptr, mod) {
			continue
		}
		id, _, _ := types.LookupFieldOrMethod(ptr, true, nil, "ID")
		if id == nil {
			continue
		}
		owner := eventString(info.Types[ids[id.Pos()]].Value)
		for _, name := range providerNames {
			if provider := contract(name); provider != nil && types.Implements(ptr, provider) {
				pos := fset.Position(obj.Pos())
				sites[eventSite{name, "provider", obj.Name(), owner, obj.Pkg().Path(), pos.Filename, pos.Line}] = true
			}
		}
	}
}
