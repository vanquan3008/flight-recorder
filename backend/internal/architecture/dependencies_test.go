package architecture

import (
	"path/filepath"
	"testing"
)

func TestAdapterDependencies(t *testing.T) {
	root := internalRoot(t)
	for _, adapter := range []string{"config", "storage", "transport", "ingest"} {
		assertNoImport(t, filepath.Join(root, "domain"), "/internal/"+adapter)
		assertNoImport(t, filepath.Join(root, "application"), "/internal/"+adapter)
	}
	for _, service := range []string{"application", "auth", "observability", "query"} {
		assertNoImport(t, filepath.Join(root, "domain"), "/internal/"+service)
	}
	for _, foundation := range []string{"auth", "admission", "cache", "config", "observability"} {
		for _, upper := range []string{"storage", "transport", "ingest", "application"} {
			assertNoImport(t, filepath.Join(root, foundation), "/internal/"+upper)
		}
	}
	for _, core := range []string{"auth", "admission", "config"} {
		assertNoImport(t, filepath.Join(root, core), "/internal/cache")
	}
	for _, nonConfig := range []string{"auth", "admission", "observability"} {
		assertNoImport(t, filepath.Join(root, "config"), "/internal/"+nonConfig)
	}

	assertNoImport(t, filepath.Join(root, "transport"), "/internal/storage")
	assertNoImport(t, filepath.Join(root, "ingest"), "/internal/storage")
	assertNoImport(t, filepath.Join(root, "storage"), "/internal/application")
	assertNoImport(t, filepath.Join(root, "storage", "postgres"), "/internal/storage/clickhouse")
	assertNoImport(t, filepath.Join(root, "storage", "clickhouse"), "/internal/storage/postgres")
}

func TestForbiddenImportIncludesSubpackages(t *testing.T) {
	for _, path := range []string{moduleRoot + "/internal/storage", moduleRoot + "/internal/storage/postgres"} {
		if !forbiddenImport(path, "/internal/storage") {
			t.Errorf("guard missed %s", path)
		}
	}
	if forbiddenImport(moduleRoot+"/internal/storageextra", "/internal/storage") {
		t.Fatal("guard matched a sibling package")
	}
}
