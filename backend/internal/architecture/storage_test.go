package architecture

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const storageModule = moduleRoot + "/internal/storage/postgres"

// storageFeatureImports lists which sibling packages each storage package may
// use. Every store runs generated sqlc queries; only work that must share
// another store's transaction crosses stores: ingest and alerts open incidents,
// and incidents queue webhook deliveries. Write paths may share pgbatch to send
// generated statements together without moving SQL out of query files.
var storageFeatureImports = map[string][]string{
	"pgvalue":     {},
	"pgbatch":     {},
	"pglock":      {},
	"audit":       {"pgvalue", "sqlc"},
	"client":      {},
	"detection":   {"pglock", "sqlc"},
	"schema":      {"migrations", "sqlc"},
	"integration": {".", "client", "migrations"},
	"outbox":      {"pgvalue", "pgbatch", "sqlc"},
	"incidents":   {"pgvalue", "pgbatch", "outbox", "sqlc"},
	"issues":      {"pgvalue", "sqlc"},
	"signals":     {"pgvalue", "pgbatch", "incidents", "sqlc"},
	"alerts":      {"audit", "incidents", "pgvalue", "sqlc"},
	"analytics":   {"pgvalue", "pgbatch", "incidents", "sqlc"},
	"identity":    {"audit", "pglock", "pgvalue", "sqlc"},
	"webhooks":    {"audit", "pgvalue", "sqlc"},
	"replays":     {"pgvalue", "sqlc"},
	"maintenance": {"pglock", "sqlc"},
	"migrations":  {"pglock"},
}

func TestStorageFeatureDependencies(t *testing.T) {
	storageRoot := filepath.Join(internalRoot(t), "storage", "postgres")
	entries, readError := os.ReadDir(storageRoot)
	if readError != nil {
		t.Fatal(readError)
	}
	seen := make(map[string]bool, len(storageFeatureImports))
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "sqlc" {
			continue
		}
		seen[entry.Name()] = true
		allowed, known := storageFeatureImports[entry.Name()]
		if !known {
			t.Errorf("storage package %s has no entry in storageFeatureImports", entry.Name())
			continue
		}
		for _, imported := range storageImports(t, filepath.Join(storageRoot, entry.Name())) {
			if !slices.Contains(allowed, imported) {
				t.Errorf("storage/postgres/%s must not import %s", entry.Name(), imported)
			}
		}
	}
	for name := range storageFeatureImports {
		if !seen[name] {
			t.Errorf("storageFeatureImports has stale entry %s that no longer exists", name)
		}
	}
}

func TestStorageIntegrationHelpersStayOutOfRuntime(t *testing.T) {
	root := internalRoot(t)
	engines := []string{"postgres", "clickhouse"}
	walkGoFiles(t, filepath.Dir(root), false, nil, func(path string) {
		for _, engine := range engines {
			fixtures := filepath.Join(root, "storage", engine, "integration") + string(filepath.Separator)
			if strings.HasPrefix(path, fixtures) {
				return
			}
		}
		for _, imported := range parseFileImports(t, path) {
			for _, engine := range engines {
				if forbiddenImport(imported, "/internal/storage/"+engine+"/integration") {
					t.Errorf("%s imports integration-only helper %s", path, imported)
				}
			}
		}
	})
}

// storageImports returns the storage/postgres packages a directory tree imports,
// relative to storage/postgres; the composition root itself is reported as ".".
func storageImports(t *testing.T, directory string) []string {
	t.Helper()
	var imported []string
	walkGoFiles(t, directory, false, nil, func(path string) {
		for _, importPath := range parseFileImports(t, path) {
			if importPath == storageModule {
				imported = append(imported, ".")
			} else if relative, inside := strings.CutPrefix(importPath, storageModule+"/"); inside {
				imported = append(imported, relative)
			}
		}
	})
	return imported
}
