package metrics

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The shipped Prometheus rules and dashboard only help while they name metrics this package exports.
func TestShippedAlertRulesAndDashboardUseExportedMetrics(t *testing.T) {
	exported := map[string]bool{}
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	name := regexp.MustCompile(`\bName:\s+"([a-z_]+)"`)
	for _, source := range sources {
		content, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range name.FindAllStringSubmatch(string(content), -1) {
			exported[metricNamespace+"_"+match[1]] = true
		}
	}
	for _, file := range []string{"alerts.yaml", "grafana/tracepilot.json"} {
		content, err := os.ReadFile("../../../../deploy/monitoring/" + file)
		if err != nil {
			t.Fatal(err)
		}
		used := regexp.MustCompile(`\btracepilot_[a-z_]+`).FindAllString(string(content), -1)
		if len(used) == 0 {
			t.Fatalf("%s names no metric", file)
		}
		for _, metric := range used {
			if !exported[strings.TrimSuffix(metric, "_bucket")] {
				t.Errorf("%s uses %s, which is not exported", file, metric)
			}
		}
	}
}
