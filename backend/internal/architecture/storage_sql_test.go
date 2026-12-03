package architecture

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

// handwrittenSQL lists the only storage files allowed to pass SQL text to the
// database, with the reason sqlc cannot hold it.
var handwrittenSQL = map[string]string{
	"migrations/status.go": "migration status must work before the application schema exists; locks belong to the migration connection",
}

var sqlMethods = map[string]bool{"Exec": true, "Query": true, "QueryRow": true, "Queue": true}

// TestStorageSQLLivesInQueryFiles keeps SQL in backend/db/queries, where sqlc
// checks it against the schema. A call to Exec, Query, QueryRow or Queue whose
// arguments contain a string literal is SQL written in Go.
func TestStorageSQLLivesInQueryFiles(t *testing.T) {
	storageRoot := filepath.Join(internalRoot(t), "storage", "postgres")
	for rel := range handwrittenSQL {
		if _, err := os.Stat(filepath.Join(storageRoot, filepath.FromSlash(rel))); err != nil {
			t.Errorf("handwrittenSQL exception %s is stale: %v", rel, err)
		}
	}
	fset := token.NewFileSet()
	skipGeneratedAndFixtures := func(name string) bool { return name == "sqlc" || name == "integration" }
	walkGoFiles(t, storageRoot, false, skipGeneratedAndFixtures, func(path string) {
		relative, relativeError := filepath.Rel(storageRoot, path)
		if relativeError != nil {
			t.Fatal(relativeError)
		}
		relative = filepath.ToSlash(relative)
		if _, allowed := handwrittenSQL[relative]; allowed {
			return
		}
		file := parseFileAST(t, fset, path)
		ast.Inspect(file, func(node ast.Node) bool {
			call, isCall := node.(*ast.CallExpr)
			if !isCall {
				return true
			}
			selector, isSelector := call.Fun.(*ast.SelectorExpr)
			if !isSelector || !sqlMethods[selector.Sel.Name] {
				return true
			}
			for _, argument := range call.Args {
				if containsStringLiteral(argument) {
					t.Errorf("%s passes SQL text to %s; move it to backend/db/queries", relative, selector.Sel.Name)
					return false
				}
			}
			return true
		})
	})
}

func containsStringLiteral(expression ast.Expr) bool {
	found := false
	ast.Inspect(expression, func(node ast.Node) bool {
		if literal, isLiteral := node.(*ast.BasicLit); isLiteral && literal.Kind == token.STRING {
			found = true
		}
		return !found
	})
	return found
}
