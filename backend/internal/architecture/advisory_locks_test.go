package architecture

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestAdvisoryLockKeysAreDistinct catches two unrelated jobs sharing a PostgreSQL advisory lock,
// which makes each wait for the other.
func TestAdvisoryLockKeysAreDistinct(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate architecture test")
	}
	root := filepath.Join(filepath.Dir(currentFile), "..", "storage")
	key := regexp.MustCompile(`\b7_203_411_\d{3}\b`)
	owners := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return walkErr
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(source), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			for _, found := range key.FindAllString(line, -1) {
				if previous, taken := owners[found]; taken {
					t.Errorf("advisory lock %s is used by %s and %s", found, previous, path)
				}
				owners[found] = path
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(owners) < 6 {
		t.Fatalf("found %d lock keys; the pattern no longer matches how keys are written", len(owners))
	}
}
