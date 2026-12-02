package architecture

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"
)

// advisoryLockPrefix is the leading digits of every PostgreSQL advisory lock key, 7_203_411_NNN.
const advisoryLockPrefix = 7_203_411

// advisoryLockRegistry is the only file allowed to declare an advisory lock key.
var advisoryLockRegistry = filepath.Join("internal", "storage", "postgres", "pglock", "keys.go")

// TestAdvisoryLockKeysLiveInTheRegistry keeps every PostgreSQL advisory lock key in pglock, each
// declared once. Two jobs sharing a key would wait for each other, and a key declared anywhere
// else could not be checked against the rest at a glance. Keys are matched by value, so a key
// written without digit separators is caught as well.
func TestAdvisoryLockKeysLiveInTheRegistry(t *testing.T) {
	root := backendRoot(t)
	registry := filepath.Join(root, advisoryLockRegistry)
	owners := map[int64]string{}
	fset := token.NewFileSet()
	walkGoFiles(t, root, false, nil, func(path string) {
		file := parseFileAST(t, fset, path)
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.INT {
				return true
			}
			// Base 0 reads Go literal syntax, digit separators included.
			value, parseError := strconv.ParseInt(literal.Value, 0, 64)
			if parseError != nil || value/1000 != advisoryLockPrefix {
				return true
			}
			if path != registry {
				t.Errorf("%s declares advisory lock %s; declare it in %s", path, literal.Value, advisoryLockRegistry)
			}
			if previous, taken := owners[value]; taken {
				t.Errorf("advisory lock %s is declared in both %s and %s", literal.Value, previous, path)
			}
			owners[value] = path
			return true
		})
	})
	if len(owners) < 7 {
		t.Fatalf("found %d lock keys; the registry moved or no longer matches this scan", len(owners))
	}
}
