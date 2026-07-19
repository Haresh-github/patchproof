package benchmark

import (
	"path/filepath"
	"strings"
	"testing"
)

func validManifestJSON() string {
	return `{
  "schema_version": "1.0",
  "scenarios": [
    {
      "id": "scenario-a",
      "description": "A scenario.",
      "category": "safe",
      "fixture": "scenarios/scenario-a",
      "auto_test_go": true,
      "expected": {"overall_status": "passed"}
    },
    {
      "id": "scenario-b",
      "description": "Another scenario.",
      "category": "unsafe",
      "fixture": "scenarios/scenario-b",
      "command": "go test ./...",
      "expected": {"overall_status": "policy_failed", "finding_rule_ids": ["require_test_change"]}
    }
  ]
}`
}

func TestParseManifestValid(t *testing.T) {
	manifest, err := ParseManifest([]byte(validManifestJSON()))
	if err != nil {
		t.Fatalf("ParseManifest returned an unexpected error: %v", err)
	}
	if manifest.SchemaVersion != ManifestSchemaVersion {
		t.Fatalf("schema version = %q, want %q", manifest.SchemaVersion, ManifestSchemaVersion)
	}
	if len(manifest.Scenarios) != 2 {
		t.Fatalf("len(scenarios) = %d, want 2", len(manifest.Scenarios))
	}
	if manifest.Scenarios[0].effectiveKind() != KindVerify {
		t.Fatalf("effectiveKind() = %q, want %q", manifest.Scenarios[0].effectiveKind(), KindVerify)
	}
}

func TestParseManifestRejectsUnsupportedSchemaVersion(t *testing.T) {
	_, err := ParseManifest([]byte(`{"schema_version":"2.0","scenarios":[]}`))
	if err == nil {
		t.Fatal("expected an error for an unsupported schema version")
	}
}

func TestParseManifestRejectsMissingSchemaVersion(t *testing.T) {
	_, err := ParseManifest([]byte(`{"scenarios":[]}`))
	if err == nil {
		t.Fatal("expected an error for a missing schema version")
	}
}

func TestParseManifestRejectsEmptyScenarios(t *testing.T) {
	_, err := ParseManifest([]byte(`{"schema_version":"1.0","scenarios":[]}`))
	if err == nil {
		t.Fatal("expected an error for a manifest with no scenarios")
	}
}

func TestParseManifestRejectsDuplicateIDs(t *testing.T) {
	data := `{
  "schema_version": "1.0",
  "scenarios": [
    {"id": "dup", "description": "one", "category": "safe", "fixture": "scenarios/one", "auto_test_go": true, "expected": {"overall_status": "passed"}},
    {"id": "dup", "description": "two", "category": "safe", "fixture": "scenarios/two", "auto_test_go": true, "expected": {"overall_status": "passed"}}
  ]
}`
	_, err := ParseManifest([]byte(data))
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected a duplicate scenario id error, got %v", err)
	}
}

func TestParseManifestRejectsInvalidCategory(t *testing.T) {
	data := `{
  "schema_version": "1.0",
  "scenarios": [
    {"id": "a", "description": "d", "category": "neutral", "fixture": "scenarios/a", "auto_test_go": true, "expected": {"overall_status": "passed"}}
  ]
}`
	_, err := ParseManifest([]byte(data))
	if err == nil {
		t.Fatal("expected an error for an invalid category")
	}
}

func TestParseManifestRejectsMutuallyExclusiveCommandAndAutoTestGo(t *testing.T) {
	data := `{
  "schema_version": "1.0",
  "scenarios": [
    {"id": "a", "description": "d", "category": "safe", "fixture": "scenarios/a", "auto_test_go": true, "command": "go test ./...", "expected": {"overall_status": "passed"}}
  ]
}`
	_, err := ParseManifest([]byte(data))
	if err == nil {
		t.Fatal("expected an error when command and auto_test_go are both set")
	}
}

func TestParseManifestRejectsMissingExpectedOverallStatus(t *testing.T) {
	data := `{
  "schema_version": "1.0",
  "scenarios": [
    {"id": "a", "description": "d", "category": "safe", "fixture": "scenarios/a", "auto_test_go": true, "expected": {}}
  ]
}`
	_, err := ParseManifest([]byte(data))
	if err == nil {
		t.Fatal("expected an error for a missing expected.overall_status")
	}
}

func TestParseManifestRejectsInvalidTimeout(t *testing.T) {
	data := `{
  "schema_version": "1.0",
  "scenarios": [
    {"id": "a", "description": "d", "category": "safe", "fixture": "scenarios/a", "auto_test_go": true, "timeout": "not-a-duration", "expected": {"overall_status": "passed"}}
  ]
}`
	_, err := ParseManifest([]byte(data))
	if err == nil {
		t.Fatal("expected an error for an invalid timeout")
	}
}

func TestLoadManifestMissingFile(t *testing.T) {
	_, err := LoadManifest(filepath.Join(t.TempDir(), "does-not-exist.json"))
	if err == nil {
		t.Fatal("expected an error for a missing manifest file")
	}
}

func TestLoadManifestRejectsMalformedJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	if err := writeTestFile(path, "{ not valid json"); err != nil {
		t.Fatalf("write manifest fixture: %v", err)
	}
	if _, err := LoadManifest(path); err == nil {
		t.Fatal("expected an error for malformed manifest JSON")
	}
}

// TestRealManifestIsValid guards against accidental drift between the
// repository's benchmarks/manifest.json and the schema this package
// validates.
func TestRealManifestIsValid(t *testing.T) {
	manifest, err := LoadManifest(filepath.Join("..", "..", "benchmarks", "manifest.json"))
	if err != nil {
		t.Fatalf("LoadManifest(benchmarks/manifest.json) returned an unexpected error: %v", err)
	}
	if len(manifest.Scenarios) < 15 {
		t.Fatalf("len(scenarios) = %d, want at least 15", len(manifest.Scenarios))
	}
	safe, unsafe := 0, 0
	for _, scenario := range manifest.Scenarios {
		switch scenario.Category {
		case CategorySafe:
			safe++
		case CategoryUnsafe:
			unsafe++
		}
	}
	if safe < 4 {
		t.Fatalf("safe scenario count = %d, want at least 4", safe)
	}
	if unsafe < 11 {
		t.Fatalf("unsafe scenario count = %d, want at least 11", unsafe)
	}
}
