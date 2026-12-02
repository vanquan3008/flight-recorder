package architecture

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// autoNamedField matches the names sqlc invents for a parameter it could not
// name: Column1, or a name built from an expression such as
// FromTimetimestamptz1HourpgCataloginterval.
var autoNamedField = regexp.MustCompile(`^Column\d+$|pgCatalog`)

// TestSqlcParametersAreNamed fails when a query parameter has a generated name.
// That happens when a parameter sits inside an expression, for example
// `@from_time::timestamptz - interval '1 hour'`. sqlc then adds an extra field the
// caller never sets, so the bound it was meant to apply silently becomes the
// zero value. Name the parameter (`@parent_window_start::timestamptz`) and compute
// the value in Go.
func TestSqlcParametersAreNamed(t *testing.T) {
	generated := filepath.Join(internalRoot(t), "storage", "postgres", "sqlc")
	fset := token.NewFileSet()
	paramStructs := 0
	walkGoFiles(t, generated, false, nil, func(path string) {
		file := parseFileAST(t, fset, path)
		ast.Inspect(file, func(node ast.Node) bool {
			spec, isType := node.(*ast.TypeSpec)
			if !isType || !strings.HasSuffix(spec.Name.Name, "Params") {
				return true
			}
			structType, isStruct := spec.Type.(*ast.StructType)
			if !isStruct {
				return true
			}
			paramStructs++
			for _, field := range structType.Fields.List {
				for _, name := range field.Names {
					if autoNamedField.MatchString(name.Name) {
						t.Errorf("%s.%s has a generated name; name the parameter in the query (see this test)", spec.Name.Name, name.Name)
					}
				}
			}
			return true
		})
	})
	if paramStructs == 0 {
		t.Fatal("found 0 sqlc Params structs; check the generated sqlc directory path")
	}
}
