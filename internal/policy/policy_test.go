package policy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPolicyValidPolicyParsing(t *testing.T) {
	path := writeTempPolicy(t, `{
		"schema_version": "1.0",
		"max_changed_files": 50,
		"deny_path_regexes": ["^\\.github/workflows/"],
		"require_test_change": {
			"enabled": true,
			"source_path_regexes": ["\\.go$"],
			"test_path_regexes": ["_test\\.go$"],
			"severity": "warning"
		},
		"require_verification_passed": true
	}`)

	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}
	if cfg.SchemaVersion != "1.0" {
		t.Fatalf("SchemaVersion = %q, want 1.0", cfg.SchemaVersion)
	}
	if cfg.MaxChangedFiles != 50 {
		t.Fatalf("MaxChangedFiles = %d, want 50", cfg.MaxChangedFiles)
	}
	if cfg.RequireTestChange == nil || !cfg.RequireTestChange.Enabled {
		t.Fatal("RequireTestChange should be enabled")
	}
}

func TestLoadPolicyMalformedJSON(t *testing.T) {
	path := writeTempPolicy(t, `{"schema_version":`)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected malformed JSON error")
	}
	if got := err.Error(); got == "" || !contains(got, "JSON") {
		t.Fatalf("error = %q, want JSON parse error", got)
	}
}

func TestLoadPolicyInvalidRegex(t *testing.T) {
	path := writeTempPolicy(t, `{"schema_version":"1.0","deny_path_regexes":["(["]}`)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected invalid regex error")
	}
	if got := err.Error(); got == "" || !contains(got, "regex") {
		t.Fatalf("error = %q, want regex error", got)
	}
}

func TestLoadPolicyInvalidSeverity(t *testing.T) {
	path := writeTempPolicy(t, `{"schema_version":"1.0","require_test_change":{"enabled":true,"severity":"fatal"}}`)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected invalid severity error")
	}
	if got := err.Error(); got == "" || !contains(got, "severity") {
		t.Fatalf("error = %q, want severity error", got)
	}
}

func TestEvaluatePolicyMaximumChangedFilesViolation(t *testing.T) {
	cfg := Config{SchemaVersion: "1.0", MaxChangedFiles: 2}
	result, err := cfg.Evaluate([]string{"a.go", "b.go", "c.go"}, "passed")
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.ErrorCount != 1 {
		t.Fatalf("ErrorCount = %d, want 1", result.ErrorCount)
	}
	if result.Status != "failed" {
		t.Fatalf("Status = %q, want failed", result.Status)
	}
}

func TestEvaluatePolicyDeniedPathViolation(t *testing.T) {
	cfg := Config{SchemaVersion: "1.0", DenyPathRegexes: []string{"^\\.github/workflows/"}}
	result, err := cfg.Evaluate([]string{".github/workflows/build.yml"}, "passed")
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.ErrorCount != 1 {
		t.Fatalf("ErrorCount = %d, want 1", result.ErrorCount)
	}
}

func TestEvaluatePolicyRequiresTestChangeWhenSourceChanges(t *testing.T) {
	cfg := Config{SchemaVersion: "1.0", RequireTestChange: &RequireTestChange{Enabled: true, SourcePathRegexes: []string{"\\.go$"}, TestPathRegexes: []string{"_test\\.go$"}, Severity: "error"}}
	result, err := cfg.Evaluate([]string{"main.go"}, "passed")
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.ErrorCount != 1 {
		t.Fatalf("ErrorCount = %d, want 1", result.ErrorCount)
	}
}

func TestEvaluatePolicyAllowsSourceChangeWithTestChange(t *testing.T) {
	cfg := Config{SchemaVersion: "1.0", RequireTestChange: &RequireTestChange{Enabled: true, SourcePathRegexes: []string{"\\.go$"}, TestPathRegexes: []string{"_test\\.go$"}, Severity: "error"}}
	result, err := cfg.Evaluate([]string{"main.go", "main_test.go"}, "passed")
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.ErrorCount != 0 {
		t.Fatalf("ErrorCount = %d, want 0", result.ErrorCount)
	}
}

func TestEvaluatePolicyWarningBehavior(t *testing.T) {
	cfg := Config{SchemaVersion: "1.0", RequireTestChange: &RequireTestChange{Enabled: true, SourcePathRegexes: []string{"\\.go$"}, TestPathRegexes: []string{"_test\\.go$"}, Severity: "warning"}}
	result, err := cfg.Evaluate([]string{"main.go"}, "passed")
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.WarningCount != 1 {
		t.Fatalf("WarningCount = %d, want 1", result.WarningCount)
	}
	if result.ErrorCount != 0 {
		t.Fatalf("ErrorCount = %d, want 0", result.ErrorCount)
	}
	if result.Status != "passed_with_warnings" {
		t.Fatalf("Status = %q, want passed_with_warnings", result.Status)
	}
}

func TestEvaluatePolicyVerificationPassRequirement(t *testing.T) {
	cfg := Config{SchemaVersion: "1.0", RequireVerificationPassed: true}
	result, err := cfg.Evaluate([]string{}, "failed")
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.ErrorCount != 1 {
		t.Fatalf("ErrorCount = %d, want 1", result.ErrorCount)
	}
}

func TestEvaluatePolicyNoPolicy(t *testing.T) {
	var cfg Config
	result, err := cfg.Evaluate([]string{"main.go"}, "passed")
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.Status != "not_configured" {
		t.Fatalf("Status = %q, want not_configured", result.Status)
	}
}

func TestNormalizeAndHashPolicyConfiguration(t *testing.T) {
	cfg := Config{
		SchemaVersion:             "1.0",
		MaxChangedFiles:           2,
		DenyPathRegexes:           []string{"^\\.github/"},
		RequireTestChange:         &RequireTestChange{Enabled: true, SourcePathRegexes: []string{"\\.go$"}, TestPathRegexes: []string{"_test\\.go$"}, Severity: "warning"},
		RequireVerificationPassed: true,
	}

	normalized, err := cfg.Normalize()
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if normalized["schema_version"] != "1.0" {
		t.Fatalf("normalized schema_version = %#v, want 1.0", normalized["schema_version"])
	}
	if got := HashNormalizedConfiguration(normalized); got == "" || len(got) != 64 {
		t.Fatalf("HashNormalizedConfiguration() = %q, want 64-char hex digest", got)
	}
}

func writeTempPolicy(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	return path
}

func contains(s, substr string) bool {
	return len(substr) == 0 || (len(s) >= len(substr) && (s == substr || len(s) > len(substr) && (contains(s[1:], substr) || s[:len(substr)] == substr)))
}
