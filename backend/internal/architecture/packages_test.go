package architecture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const httpapiModule = moduleRoot + "/internal/transport/httpapi"

// TestHTTPFeaturesStayIndependent keeps each HTTP feature to the shared contract: a feature may use
// api, render, and openapi, but not the router, the admission guard, or another feature.
func TestHTTPFeaturesStayIndependent(t *testing.T) {
	featuresRoot := filepath.Join(internalRoot(t), "transport", "httpapi", "features")
	features, readError := os.ReadDir(featuresRoot)
	if readError != nil || len(features) == 0 {
		t.Fatalf("read %s: %v", featuresRoot, readError)
	}
	for _, feature := range features {
		if !feature.IsDir() {
			continue
		}
		own := httpapiModule + "/features/" + feature.Name()
		walkGoFiles(t, filepath.Join(featuresRoot, feature.Name()), false, nil, func(file string) {
			for _, importPath := range parseFileImports(t, file) {
				if forbiddenFeatureImport(importPath, own) {
					t.Errorf("%s imports %s", file, importPath)
				}
			}
		})
	}
}

func forbiddenFeatureImport(importPath, own string) bool {
	switch {
	case importPath == httpapiModule:
		return true
	case strings.HasPrefix(importPath, httpapiModule+"/access"):
		return true
	case strings.HasPrefix(importPath, httpapiModule+"/features/"):
		return importPath != own && !strings.HasPrefix(importPath, own+"/")
	}
	return false
}

func TestForbiddenFeatureImport(t *testing.T) {
	own := httpapiModule + "/features/traces"
	for _, path := range []string{httpapiModule, httpapiModule + "/access", httpapiModule + "/features/logs"} {
		if !forbiddenFeatureImport(path, own) {
			t.Errorf("guard missed %s", path)
		}
	}
	for _, path := range []string{httpapiModule + "/api", httpapiModule + "/render", own} {
		if forbiddenFeatureImport(path, own) {
			t.Errorf("guard refused %s", path)
		}
	}
}

var clickHouseSharedDirs = map[string]bool{
	"client":      true,
	"integration": true,
	"schema":      true,
}

// TestClickHouseStoresStayIndependent keeps each ClickHouse store to the shared client: a store may
// not import the schema checks or another store.
func TestClickHouseStoresStayIndependent(t *testing.T) {
	root := filepath.Join(internalRoot(t), "storage", "clickhouse")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var stores []string
	for _, entry := range entries {
		if entry.IsDir() && !clickHouseSharedDirs[entry.Name()] {
			stores = append(stores, entry.Name())
		}
	}
	if len(stores) < 7 {
		t.Fatalf("discovered %d ClickHouse stores; expected at least 7", len(stores))
	}
	for _, store := range stores {
		assertNoImport(t, filepath.Join(root, store), "/internal/storage/clickhouse/schema")
		for _, other := range stores {
			if other != store {
				assertNoImport(t, filepath.Join(root, store), "/internal/storage/clickhouse/"+other)
			}
		}
	}
}
