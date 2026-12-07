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
		".git":         true,
		".runtime":     true,
		".sailry":      true,
		".claude":      true,
		"apps":         true,
		"dist":         true,
		"node_modules": true,
		"plugins":      true,
		"themes":       true,
		"testdata":     true,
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
		if strings.HasPrefix(rel, "internal/client/") {
			for _, imp := range imps {
				if imp == "github.com/sailry/sailry-harness/internal/node" ||
					strings.HasPrefix(imp, "github.com/sailry/sailry-harness/internal/node/") ||
					imp == "github.com/sailry/sailry-harness/internal/desktop" ||
					strings.HasPrefix(imp, "github.com/sailry/sailry-harness/internal/desktop/") {
					t.Errorf("%s violates internal/client DAG: imports %q", rel, imp)
				}
			}
		}
		if strings.HasPrefix(rel, "internal/desktop/docviewer/") {
			for _, imp := range imps {
				if strings.HasPrefix(imp, "github.com/sailry/sailry-harness/internal/") {
					t.Errorf("%s violates docviewer leaf isolation: imports %q", rel, imp)
				}
			}
		} else if !strings.HasPrefix(rel, "internal/desktop/live/") {
			for _, imp := range imps {
				if imp == "github.com/sailry/sailry-harness/internal/desktop/docviewer" ||
					strings.HasPrefix(imp, "github.com/sailry/sailry-harness/internal/desktop/docviewer/") {
					t.Errorf("%s violates docviewer containment (only internal/desktop/live may import docviewer): imports %q", rel, imp)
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
			if assign, ok := n.(*ast.AssignStmt); ok && len(assign.Lhs) == 1 && len(assign.Rhs) == 1 {
				if id, ok := assign.Lhs[0].(*ast.Ident); ok && id.Name == "_" {
					if call, ok := assign.Rhs[0].(*ast.CallExpr); ok {
						if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "WriteClipboard" {
							t.Errorf("%s: do not discard WriteClipboard error with '_ ='; handle or surface copy failures", fset.Position(assign.Pos()))
						}
					}
				}
			}
			if goStmt, ok := n.(*ast.GoStmt); ok {
				ast.Inspect(goStmt.Call, func(inner ast.Node) bool {
					call, ok := inner.(*ast.CallExpr)
					if !ok {
						return true
					}
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
						if id, ok := sel.X.(*ast.Ident); ok && id.Name == "i18n" && sel.Sel.Name == "T" {
							t.Errorf("%s: pre-resolve i18n.T(...) before spawning goroutine", fset.Position(call.Pos()))
						}
					}
					return true
				})
			}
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

func TestNoNewCodeDomainLeaksInHarness(t *testing.T) {
	root := repoRoot(t)

	// 1. Expelled packages/files and symbols must never return in Harness.
	for _, removedPath := range []string{
		"internal/node/terminal",
		"internal/node/database_service.go",
		"internal/node/codeindexapi",
		"internal/node/codeindex_service.go",
		"internal/protocol/code_index.go",
		"internal/protocol/code_index_graph.go",
		"internal/desktop/live/plugin_native_ssh_transfers.go",
		"internal/node/terminal_service.go",
		"internal/node/ssh_service.go",
		"internal/node/moduleapi/services.go",
		"internal/client/observer_terminal.go",
		"internal/client/terminal_projection.go",
		"internal/client/observer_terminal_test.go",
		"apps/mobile/packages/sailry_bridge/lib/api/terminal.dart",
		"apps/mobile/lib/features/terminal",
		"internal/desktop/live/terminal.go",
		"internal/desktop/live/terminal_tabs.go",
		"internal/desktop/live/terminal_conn.go",
		"internal/desktop/live/plugin_native_terminal.go",
		"internal/desktop/live/settings_terminal.go",
		"sdk/desktop/native/terminal_compat.go",
		"internal/node/store/plugin_terminals.go",
	} {
		if _, err := os.Stat(filepath.Join(root, removedPath)); !os.IsNotExist(err) {
			t.Errorf("%s: expelled Code-domain path must not reappear in Harness", removedPath)
		}
	}

	// Harness must never depend on MyGo's interactive terminal widget package.
	walkGoFiles(t, root, func(rel, abs string, _ bool) {
		for _, imp := range fileImports(t, abs) {
			if imp == "github.com/egoist/mygo/plugins/terminal" || strings.HasPrefix(imp, "github.com/egoist/mygo/plugins/terminal/") {
				t.Errorf("%s: interactive terminal widget import %q is forbidden in Harness", rel, imp)
			}
		}
	})

	mobileForbidden := []string{
		"watch_terminal",
		"watchTerminal",
		"TerminalUpdates",
		"terminal_updates",
		"inspect_git",
		"list_git_branches",
		"read_git_diff",
		"update_git_index",
	}
	for _, relDir := range []string{"internal/client", "internal/mobile", "apps/mobile/packages/sailry_bridge/lib", "apps/mobile/lib"} {
		dir := filepath.Join(root, relDir)
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || (!strings.HasSuffix(d.Name(), ".go") && !strings.HasSuffix(d.Name(), ".dart")) {
				return err
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := string(body)
			rel, _ := filepath.Rel(root, path)
			for _, sym := range mobileForbidden {
				if strings.Contains(text, sym) {
					t.Errorf("%s: expelled FFI/Mobile Code symbol %q must not reappear in Harness", filepath.ToSlash(rel), sym)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", relDir, err)
		}
	}

	forbidden := []string{
		"codeindexapi",
		"CodeIndexServiceProvider",
		"moduleapi.ServiceCodeIndex",
		"HasCodeIndex",
		"sshTransferStore",
		"sshTransferOperations",
		"DatabaseServiceProvider",
		"DatabaseExecutor",
		"internal/node/terminal",
		"TerminalServiceProvider",
		"SSHServiceProvider",
		"TerminalFactory",
		"SSHFactory",
		"SSHServiceOptions",
		"moduleapi.ServiceTerminal",
		"moduleapi.ServiceSSH",
		"WorkspaceServiceProvider",
		"WorkspaceServices",
		"ServiceGit",
		"ServiceWorktrees",
		"ServiceCapabilities",
		"LegacyWorkspaceModules",
	}
	for _, relDir := range []string{"internal/node", "internal/desktop/live", "sdk/native/node", "internal/protocol", "sdk/native/protocol"} {
		dir := filepath.Join(root, relDir)
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
				return err
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := string(body)
			rel, _ := filepath.Rel(root, path)
			for _, sym := range forbidden {
				if strings.Contains(text, sym) {
					t.Errorf("%s: expelled symbol %q must not reappear in Harness", filepath.ToSlash(rel), sym)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", relDir, err)
		}
	}

	// 2. Zero Code-domain *ServiceProvider interfaces in internal/node/moduleapi/.
	allowedProviders := map[string]bool{
		"ModuleServiceProvider": true,
	}
	fset := token.NewFileSet()
	moduleapiDir := filepath.Join(root, "internal/node/moduleapi")
	if err := filepath.WalkDir(moduleapiDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
			return err
		}
		parsed, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for _, decl := range parsed.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || !strings.HasSuffix(ts.Name.Name, "ServiceProvider") {
					continue
				}
				if !allowedProviders[ts.Name.Name] {
					t.Errorf("%s: Code-domain provider %q is forbidden; use generic module boundaries", filepath.ToSlash(rel), ts.Name.Name)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("walk moduleapi: %v", err)
	}

	// 3. Freeze Code-domain command/output/event string literals in internal/protocol/message.go.
	allowedProtocolKinds := map[string]bool{
		"apply_git_hunk": true, "browse_database": true, "browse_ssh_directory": true,
		"cancel_database": true, "cancel_ssh": true,
		"check_database": true, "check_project_task_follow_up": true, "check_ssh": true,
		"claim_terminal": true, "close_ssh_terminal": true, "close_terminal": true,
		"create_git_branch": true,
		"create_git_commit": true, "create_managed_worktree": true, "create_terminal": true,
		"create_worktree": true, "database": true, "database_cancelled": true,
		"database_changed": true, "database_outcome": true, "database_profile": true,
		"database_profiles": true, "database_removed": true, "databases": true,
		"delete_git_branch": true, "download_ssh_file": true, "finish_ssh_upload": true,
		"git_action_completed": true, "git_blame": true, "git_branch_created": true,
		"git_branch_deleted": true, "git_branch_renamed": true, "git_branch_switched": true,
		"git_branches": true, "git_change": true, "git_changes": true,
		"git_commit": true, "git_commit_created": true, "git_context": true,
		"git_diff": true, "git_file": true, "git_head": true,
		"git_index": true, "git_log": true, "git_merged": true,
		"git_output": true, "git_remote_tags": true, "git_revision": true,
		"git_status": true, "git_worktrees": true,
		"input_terminal": true, "inspect_git": true, "inspect_terminal": true,
		"list_databases": true, "list_git_branches": true, "list_git_changes": true,
		"list_git_remote_tags": true, "list_project_task_work": true, "list_ssh": true,
		"list_ssh_terminals": true, "list_terminal_tools": true, "list_terminals": true,
		"list_worktrees": true, "merge_git_branch": true, "modify_ssh_file": true,
		"open_ssh_terminal": true, "open_terminal": true, "open_tool_terminal": true,
		"project_task_follow_up": true, "project_task_work": true,
		"project_task_work_changed": true, "project_task_work_page": true, "query_database": true,
		"queue_project_task_follow_up": true, "read_git_blame": true,
		"read_git_change": true, "read_git_commit": true, "read_git_context": true,
		"read_git_diff": true, "read_git_head": true, "read_git_log": true,
		"read_git_output": true, "read_git_show": true, "read_git_stash": true,
		"read_project_task_follow_up": true, "read_terminal_settings": true, "read_worktree_catalog": true,
		"register_worktree": true, "remove_database": true, "remove_ssh": true,
		"remove_worktree": true, "rename_git_branch": true, "resize_terminal": true,
		"resolve_git_revision": true, "run_git_action": true, "run_ssh": true,
		"save_database": true, "save_ssh": true,
		"save_terminal_settings": true, "set_terminal_appearance": true,
		"ssh": true, "ssh_cancelled": true, "ssh_changed": true,
		"ssh_outcome": true, "ssh_profile": true, "ssh_profiles": true,
		"ssh_removed": true, "ssh_upload": true, "stage_ssh_upload": true,
		"start_project_task": true, "stop_project_task": true, "switch_git_branch": true,
		"terminal": true, "terminal_changed": true, "terminal_frame": true,
		"terminal_input": true, "terminal_settings": true, "terminal_settings_changed": true,
		"terminal_settings_revision": true, "terminal_snapshot": true, "terminal_tools": true,
		"terminals": true, "terminals_may_be_closed": true, "test_database": true,
		"transfer_ssh": true, "trust_ssh": true, "update_git_index": true,
		"update_ssh_host": true, "worktree": true, "worktree_path_not_found": true,
		"worktree_registered": true, "worktree_removed": true, "worktrees": true,
	}
	codeTokens := []string{"git", "worktree", "database", "ssh", "terminal", "code_index", "project_task", "search_code", "outline_code", "graph_code"}
	msgFile, err := parser.ParseFile(fset, filepath.Join(root, "internal/protocol/message.go"), nil, 0)
	if err != nil {
		t.Fatalf("parse internal/protocol/message.go: %v", err)
	}
	ast.Inspect(msgFile, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || strings.HasPrefix(lit.Value, "`") {
			return true
		}
		val, err := strconv.Unquote(lit.Value)
		if err != nil || val == "" || strings.ContainsAny(val, " -/:.") {
			return true
		}
		for _, tok := range codeTokens {
			if strings.Contains(val, tok) {
				if !allowedProtocolKinds[val] {
					t.Errorf("%s: new Code-domain protocol token %q is forbidden in Harness; route via CallNativeModule", fset.Position(lit.Pos()), val)
				}
				break
			}
		}
		return true
	})

	// 4. Keep live.Runtime top-level field count ratcheted below 150 (down from 187).
	rtFile, err := parser.ParseFile(fset, filepath.Join(root, "internal/desktop/live/runtime.go"), nil, 0)
	if err != nil {
		t.Fatalf("parse internal/desktop/live/runtime.go: %v", err)
	}
	for _, decl := range rtFile.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "Runtime" {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			if got := len(st.Fields.List); got > 150 {
				t.Errorf("internal/desktop/live/runtime.go: Runtime has %d top-level fields (budget <= 150); place new domain state on a dedicated controller struct", got)
			}
		}
	}
}
