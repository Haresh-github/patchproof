package benchmark

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteJSONReportRoundTrips(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "results.json")
	report := sampleReport()

	if err := writeJSONReport(path, report); err != nil {
		t.Fatalf("writeJSONReport returned an unexpected error: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read results file: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode results file: %v", err)
	}

	// The Metrics struct is embedded, so its fields must appear flat at the
	// top level of the JSON document, alongside schema_version and
	// generated_at.
	for _, field := range []string{"schema_version", "generated_at", "total_scenarios", "true_positives", "false_positive_rate", "scenario_results"} {
		if _, ok := decoded[field]; !ok {
			t.Fatalf("results JSON is missing expected top-level field %q", field)
		}
	}

	leftovers, err := filepath.Glob(filepath.Join(dir, "benchmark-results-*.json"))
	if err != nil {
		t.Fatalf("glob temp dir: %v", err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("leftover temporary results files: %v", leftovers)
	}
}
