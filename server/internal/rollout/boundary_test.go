package rollout_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const rolloutImport = "github.com/flexdinesh/stage/server/internal/rollout"

// Production code never enables Teams v1 before its cutover
// (docs/adr/0033-teams-v1.md): only test files may call EnableTeams.
func TestOnlyTestsEnableTeams(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	checked := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", "testdata", ".git":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if filepath.ToSlash(filepath.Dir(rel)) == "internal/rollout" {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		checked++
		names := map[string]bool{}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path != rolloutImport {
				continue
			}
			switch {
			case imp.Name == nil:
				names["rollout"] = true
			case imp.Name.Name == ".":
				t.Errorf("%s dot-imports rollout", rel)
			default:
				names[imp.Name.Name] = true
			}
		}
		if len(names) == 0 {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "EnableTeams" {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && names[x.Name] {
				t.Errorf("%s: %s references rollout.EnableTeams; only tests may enable Teams v1", rel, fset.Position(sel.Pos()))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 100 {
		t.Fatalf("checked %d files under %s; the walk missed the server module", checked, root)
	}
}

// The one-time Teams reconciliation runs only at Teams v1 startup in
// serve.run until cutover (docs/storage.md "Teams"): no other production
// file calls Store.ReconcileTeams, and none calls the repeatable
// Store.ReconcileTeamScopes before the cutover (#911) runs it. The storetest
// contract suite (non-test files that only tests run) may.
func TestOnlyTeamsStartupReconciles(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	callers, scopeCallers := []string{}, []string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", "testdata", ".git":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if filepath.ToSlash(filepath.Dir(rel)) == "internal/db/storetest" {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "ReconcileTeams" {
					callers = append(callers, filepath.ToSlash(rel))
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "ReconcileTeamScopes" {
					scopeCallers = append(scopeCallers, filepath.ToSlash(rel))
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(callers) != 1 || callers[0] != "internal/serve/serve.go" {
		t.Fatalf("ReconcileTeams callers = %v, want only internal/serve/serve.go behind rollout.Teams", callers)
	}
	if len(scopeCallers) != 0 {
		t.Fatalf("ReconcileTeamScopes callers = %v, want none before the cutover (#911)", scopeCallers)
	}
}
