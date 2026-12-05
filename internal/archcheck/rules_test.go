package archcheck_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("expected go.mod at %s: %v", root, err)
	}
	return root
}

func walkGoFiles(t *testing.T, root string, fn func(rel, abs string, isTest bool)) {
	t.Helper()
	skipDirs := map[string]bool{
		".git":     true,
		".runtime": true,
		".sailry":  true,
		".claude":  true,
		"apps":     true,
		"plugins":  true,
		"themes":   true,
		"testdata": true,
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		fn(rel, path, strings.HasSuffix(d.Name(), "_test.go"))
		return nil
	})
	if err != nil {
		t.Fatalf("walk Go files: %v", err)
	}
}

func fileImports(t *testing.T, path string) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse imports of %s: %v", path, err)
	}
	out := make([]string, 0, len(f.Imports))
	for _, spec := range f.Imports {
		v, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		out = append(out, v)
	}
	return out
}

func TestNoDownstreamProductImports(t *testing.T) {
	root := repoRoot(t)
	walkGoFiles(t, root, func(rel, abs string, _ bool) {
		for _, imp := range fileImports(t, abs) {
			if strings.HasPrefix(imp, "github.com/sailry/sailry-code") {
				t.Errorf("%s imports downstream product package %q", rel, imp)
			}
		}
	})
}

func TestInternalPackageDAG(t *testing.T) {
	root := repoRoot(t)
	modRe := regexp.MustCompile(`^modules/([^/]+)/(node|desktop)/`)
	walkGoFiles(t, root, func(rel, abs string, isTest bool) {
		imps := fileImports(t, abs)
		if strings.HasPrefix(rel, "internal/") && !strings.HasPrefix(rel, "internal/desktop/testassembly/") {
			for _, imp := range imps {
				if strings.HasPrefix(imp, "github.com/sailry/sailry-harness/sdk") {
					t.Errorf("%s violates internal/ isolation: imports %q", rel, imp)
				}
			}
		}
		if strings.HasPrefix(rel, "internal/protocol/") {
			for _, imp := range imps {
				for _, forbidden := range []string{
					"github.com/sailry/sailry-harness/internal/link",
					"github.com/sailry/sailry-harness/internal/client",
					"github.com/sailry/sailry-harness/internal/node",
					"github.com/sailry/sailry-harness/internal/desktop",
				} {
					if imp == forbidden || strings.HasPrefix(imp, forbidden+"/") {
						t.Errorf("%s violates internal/protocol DAG: imports %q", rel, imp)
					}
				}
			}
		}
		if strings.HasPrefix(rel, "internal/link/") {
			for _, imp := range imps {
				if imp == "github.com/sailry/sailry-harness/internal/node" ||
					strings.HasPrefix(imp, "github.com/sailry/sailry-harness/internal/node/") {
					t.Errorf("%s violates internal/link DAG: imports %q", rel, imp)
				}
			}
		}
		if m := modRe.FindStringSubmatch(rel); m != nil && !isTest {
			layer := m[2]
			for _, imp := range imps {
				if !strings.HasPrefix(imp, "github.com/sailry/sailry-harness/modules/") {
					continue
				}
				if layer == "node" && strings.Contains(imp, "/desktop") {
					t.Errorf("%s violates module DAG: node imports %q", rel, imp)
				}
				if layer == "desktop" && strings.Contains(imp, "/node") {
					t.Errorf("%s violates module DAG: desktop imports %q", rel, imp)
				}
			}
		}
	})
}

func TestModuleDesktopUIStyleRules(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	walkGoFiles(t, root, func(rel, abs string, isTest bool) {
		if !strings.HasPrefix(rel, "modules/") || !strings.Contains(rel, "/desktop/") {
			return
		}
		f, err := parser.ParseFile(fset, abs, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		if isTest {
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				usesTester := false
				var parallelPos token.Pos
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if sel, ok := n.(*ast.SelectorExpr); ok {
						if id, ok := sel.X.(*ast.Ident); ok && id.Name == "ui" && (sel.Sel.Name == "NewTester" || sel.Sel.Name == "Tester") {
							usesTester = true
						}
					}
					if call, ok := n.(*ast.CallExpr); ok {
						if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Parallel" && len(call.Args) == 0 {
							parallelPos = call.Pos()
						}
					}
					return true
				})
				if usesTester && parallelPos.IsValid() {
					t.Errorf("%s: do not call t.Parallel() inside headless MyGo ui.Tester test %s", fset.Position(parallelPos), fn.Name.Name)
				}
			}
			return
		}

		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "ui" {
				switch sel.Sel.Name {
				case "RGB", "RGBA", "Hex":
					t.Errorf("%s: hardcoded color ui.%s is forbidden; use theme.Palette tokens", fset.Position(call.Pos()), sel.Sel.Name)
				}
			}
			if sel.Sel.Name == "FontWeight" {
				t.Errorf("%s: FontWeight is forbidden on desktop UI chrome", fset.Position(call.Pos()))
			}
			return true
		})
	})
}
