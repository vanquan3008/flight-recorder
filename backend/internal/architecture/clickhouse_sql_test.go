package architecture

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Operational schema/retention SQL and the HTTP client have different concerns
// from application queries. Short predicates and column lists can stay in Go.
func TestClickHouseMultilineSQLLivesInEmbeddedFiles(t *testing.T) {
	root := filepath.Join(internalRoot(t), "storage", "clickhouse")
	statement := regexp.MustCompile(`(?i)^\s*(SELECT|WITH|INSERT|UPDATE|DELETE|FROM|JOIN|CREATE|ALTER|WHERE|HAVING|GROUP\s+BY|ORDER\s+BY)\b`)
	skip := func(name string) bool {
		switch name {
		case "client", "integration", "schema", "retention":
			return true
		}
		return false
	}
	fset := token.NewFileSet()
	walkGoFiles(t, root, false, skip, func(path string) {
		file := parseFileAST(t, fset, path)
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(strings.TrimSpace(value), "\n") && statement.MatchString(value) {
				t.Errorf("%s: move multiline ClickHouse SQL to sql/*.sql and embed it in queries.go", fset.Position(literal.Pos()))
			}
			return true
		})
	})
}
