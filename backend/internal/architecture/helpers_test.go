package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

const moduleRoot = "github.com/vanquan3008/tracepilot"

func internalRoot(t *testing.T) string {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate architecture test")
	}
	return filepath.Dir(filepath.Dir(currentFile))
}

func backendRoot(t *testing.T) string {
	t.Helper()
	return filepath.Dir(internalRoot(t))
}

func walkGoFiles(t *testing.T, root string, includeTests bool, skipDir func(name string) bool, visit func(path string)) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if skipDir != nil && path != root && skipDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		if !includeTests && strings.HasSuffix(path, "_test.go") {
			return nil
		}
		visit(path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func parseFileImports(t *testing.T, path string) []string {
	t.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	imports := make([]string, 0, len(parsed.Imports))
	for _, spec := range parsed.Imports {
		importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
		if unquoteErr != nil {
			t.Fatal(unquoteErr)
		}
		imports = append(imports, importPath)
	}
	return imports
}

func parseFileAST(t *testing.T, fset *token.FileSet, path string) *ast.File {
	t.Helper()
	parsed, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func assertNoImport(t *testing.T, root, forbiddenSuffix string) {
	t.Helper()
	walkGoFiles(t, root, false, nil, func(path string) {
		for _, importPath := range parseFileImports(t, path) {
			if forbiddenImport(importPath, forbiddenSuffix) {
				t.Errorf("%s imports forbidden package %s", path, importPath)
			}
		}
	})
}

func forbiddenImport(importPath, suffix string) bool {
	if strings.HasPrefix(suffix, "/internal/") {
		root := moduleRoot + suffix
		return importPath == root || strings.HasPrefix(importPath, root+"/")
	}
	root := strings.TrimPrefix(suffix, "/")
	return importPath == root || strings.HasPrefix(importPath, root+"/")
}
