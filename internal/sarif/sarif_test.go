package sarif

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildLogVersionAndSchema(t *testing.T) {
	log, err := BuildLog(nil, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	if log.Version != "2.1.0" {
		t.Fatalf("version = %q, want 2.1.0", log.Version)
	}
	if log.Schema != SchemaURI {
		t.Fatalf("schema = %q, want %q", log.Schema, SchemaURI)
	}
	if len(log.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(log.Runs))
	}
	if log.Runs[0].Tool.Driver.Name != "PatchProof" {
		t.Fatalf("driver name = %q, want PatchProof", log.Runs[0].Tool.Driver.Name)
	}
	if log.Runs[0].Tool.Driver.InformationURI != ToolInformationURI {
		t.Fatalf("informationUri = %q, want %q", log.Runs[0].Tool.Driver.InformationURI, ToolInformationURI)
	}
}

func TestBuildLogEmptyFindingsProducesEmptyResultsArray(t *testing.T) {
	log, err := BuildLog(nil, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	if log.Runs[0].Results == nil {
		t.Fatal("results should not be nil")
	}
	if len(log.Runs[0].Results) != 0 {
		t.Fatalf("results = %d, want 0", len(log.Runs[0].Results))
	}

	data, err := json.Marshal(log)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"results":[]`) {
		t.Fatalf("marshaled log %s does not contain empty results array", data)
	}
}

func TestBuildLogWarningMapping(t *testing.T) {
	log, err := BuildLog([]Finding{{RuleID: "require_test_change", Severity: "warning", Message: "msg"}}, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	if got := log.Runs[0].Results[0].Level; got != LevelWarning {
		t.Fatalf("level = %q, want %q", got, LevelWarning)
	}
}

func TestBuildLogErrorMapping(t *testing.T) {
	log, err := BuildLog([]Finding{{RuleID: "max_changed_files", Severity: "error", Message: "msg"}}, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	if got := log.Runs[0].Results[0].Level; got != LevelError {
		t.Fatalf("level = %q, want %q", got, LevelError)
	}
}

func TestBuildLogUnsupportedSeverityFails(t *testing.T) {
	if _, err := BuildLog([]Finding{{RuleID: "x", Severity: "fatal", Message: "msg"}}, RunMetadata{}); err == nil {
		t.Fatal("expected error for unsupported severity")
	}
}

func TestBuildLogUniqueRuleDescriptors(t *testing.T) {
	findings := []Finding{
		{RuleID: "max_changed_files", Severity: "error", Message: "one", AffectedFiles: []string{"a.go"}},
		{RuleID: "max_changed_files", Severity: "error", Message: "two", AffectedFiles: []string{"b.go"}},
		{RuleID: "require_test_change", Severity: "warning", Message: "three"},
	}
	log, err := BuildLog(findings, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	rules := log.Runs[0].Tool.Driver.Rules
	if len(rules) != 2 {
		t.Fatalf("rules = %d, want 2", len(rules))
	}
	seen := map[string]bool{}
	for _, rule := range rules {
		if seen[rule.ID] {
			t.Fatalf("duplicate rule descriptor for %q", rule.ID)
		}
		seen[rule.ID] = true
		if rule.Name == "" || rule.ShortDescription.Text == "" || rule.FullDescription.Text == "" {
			t.Fatalf("rule %q missing required descriptor fields: %#v", rule.ID, rule)
		}
		if rule.DefaultConfiguration.Level == "" {
			t.Fatalf("rule %q missing defaultConfiguration.level", rule.ID)
		}
	}
}

func TestBuildLogUnknownRuleIDGetsFallbackDescriptor(t *testing.T) {
	log, err := BuildLog([]Finding{{RuleID: "future_rule", Severity: "warning", Message: "msg"}}, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	rules := log.Runs[0].Tool.Driver.Rules
	if len(rules) != 1 || rules[0].ID != "future_rule" {
		t.Fatalf("rules = %#v, want a single future_rule descriptor", rules)
	}
	if rules[0].ShortDescription.Text == "" || rules[0].FullDescription.Text == "" {
		t.Fatalf("fallback descriptor missing text: %#v", rules[0])
	}
}

func TestBuildLogMultipleAffectedFilesProducesOneResultPerFile(t *testing.T) {
	log, err := BuildLog([]Finding{{
		RuleID:        "max_changed_files",
		Severity:      "error",
		Message:       "too many files",
		AffectedFiles: []string{"a.go", "b.go", "c.go"},
	}}, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	results := log.Runs[0].Results
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3", len(results))
	}
	gotURIs := map[string]bool{}
	for _, result := range results {
		if len(result.Locations) != 1 {
			t.Fatalf("result missing single location: %#v", result)
		}
		gotURIs[result.Locations[0].PhysicalLocation.ArtifactLocation.URI] = true
	}
	for _, want := range []string{"a.go", "b.go", "c.go"} {
		if !gotURIs[want] {
			t.Fatalf("missing result for %q, got %#v", want, gotURIs)
		}
	}
}

func TestBuildLogFindingWithNoFilesOmitsLocations(t *testing.T) {
	log, err := BuildLog([]Finding{{
		RuleID:   "require_verification_passed",
		Severity: "error",
		Message:  "verification did not pass",
	}}, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	results := log.Runs[0].Results
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1", len(results))
	}
	if results[0].Locations != nil {
		t.Fatalf("locations = %#v, want nil", results[0].Locations)
	}

	data, err := json.Marshal(log)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), `"locations"`) {
		t.Fatalf("marshaled result should omit locations entirely: %s", data)
	}
}

func TestBuildLogDeterministicOrdering(t *testing.T) {
	findings := []Finding{
		{RuleID: "require_verification_passed", Severity: "error", Message: "z finding"},
		{RuleID: "max_changed_files", Severity: "error", Message: "too many files", AffectedFiles: []string{"c.go", "a.go", "b.go"}},
		{RuleID: "deny_path_regex", Severity: "error", Message: "denied", AffectedFiles: []string{"secret.txt"}},
	}
	first, err := BuildLog(findings, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	// Shuffle the input order; the output must be identical.
	shuffled := []Finding{findings[2], findings[0], findings[1]}
	second, err := BuildLog(shuffled, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}

	firstJSON, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("marshal first: %v", err)
	}
	secondJSON, err := json.Marshal(second)
	if err != nil {
		t.Fatalf("marshal second: %v", err)
	}
	if string(firstJSON) != string(secondJSON) {
		t.Fatalf("results are not deterministically ordered:\nfirst:  %s\nsecond: %s", firstJSON, secondJSON)
	}

	results := first.Runs[0].Results
	for i := 1; i < len(results); i++ {
		if results[i-1].RuleID > results[i].RuleID {
			t.Fatalf("results not sorted by rule ID: %#v", results)
		}
	}
}

func TestSanitizeAffectedFileNormalizesPathSeparators(t *testing.T) {
	log, err := BuildLog([]Finding{{
		RuleID:        "max_changed_files",
		Severity:      "error",
		Message:       "msg",
		AffectedFiles: []string{`sub\dir\file.go`},
	}}, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	got := log.Runs[0].Results[0].Locations[0].PhysicalLocation.ArtifactLocation.URI
	if got != "sub/dir/file.go" {
		t.Fatalf("uri = %q, want sub/dir/file.go", got)
	}
}

func TestSanitizeAffectedFileHandlesSpaces(t *testing.T) {
	log, err := BuildLog([]Finding{{
		RuleID:        "max_changed_files",
		Severity:      "error",
		Message:       "msg",
		AffectedFiles: []string{"dir with spaces/my file.go"},
	}}, RunMetadata{})
	if err != nil {
		t.Fatalf("BuildLog: %v", err)
	}
	got := log.Runs[0].Results[0].Locations[0].PhysicalLocation.ArtifactLocation.URI
	if got != "dir%20with%20spaces/my%20file.go" {
		t.Fatalf("uri = %q, want percent-encoded spaces", got)
	}
}

func TestBuildLogRejectsAbsolutePaths(t *testing.T) {
	cases := []string{"/etc/passwd", "/Users/example/repo/file.go", `C:\Users\example\file.go`}
	for _, affected := range cases {
		_, err := BuildLog([]Finding{{
			RuleID:        "max_changed_files",
			Severity:      "error",
			Message:       "msg",
			AffectedFiles: []string{affected},
		}}, RunMetadata{})
		if err == nil {
			t.Fatalf("expected error for absolute path %q", affected)
		}
	}
}

func TestBuildLogRejectsTraversalPaths(t *testing.T) {
	cases := []string{"../secret.txt", "a/../../secret.txt", ".."}
	for _, affected := range cases {
		_, err := BuildLog([]Finding{{
			RuleID:        "max_changed_files",
			Severity:      "error",
			Message:       "msg",
			AffectedFiles: []string{affected},
		}}, RunMetadata{})
		if err == nil {
			t.Fatalf("expected error for traversal path %q", affected)
		}
	}
}

func TestBuildLogRejectsHomeDirectoryShorthand(t *testing.T) {
	_, err := BuildLog([]Finding{{
		RuleID:        "max_changed_files",
		Severity:      "error",
		Message:       "msg",
		AffectedFiles: []string{"~/secret.txt"},
	}}, RunMetadata{})
	if err == nil {
		t.Fatal("expected error for home-directory path")
	}
}

func TestGenerateMissingEvidenceFile(t *testing.T) {
	dir := t.TempDir()
	summary, err := Generate(GenerateConfig{
		EvidencePath: filepath.Join(dir, "does-not-exist.json"),
		OutputPath:   filepath.Join(dir, "out.sarif"),
	})
	if err == nil {
		t.Fatal("expected error for missing evidence file")
	}
	if summary.Status != StatusGenerationFailed {
		t.Fatalf("status = %q, want %q", summary.Status, StatusGenerationFailed)
	}
}

func TestGenerateMalformedEvidenceJSON(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	if err := os.WriteFile(evidencePath, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}
	summary, err := Generate(GenerateConfig{EvidencePath: evidencePath, OutputPath: filepath.Join(dir, "out.sarif")})
	if err == nil {
		t.Fatal("expected error for malformed evidence JSON")
	}
	if summary.Status != StatusGenerationFailed {
		t.Fatalf("status = %q, want %q", summary.Status, StatusGenerationFailed)
	}
}

func TestGenerateUnsupportedSchemaVersion(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	if err := os.WriteFile(evidencePath, []byte(`{"schema_version":"1.0","policy":{"findings":[]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	summary, err := Generate(GenerateConfig{EvidencePath: evidencePath, OutputPath: filepath.Join(dir, "out.sarif")})
	if err == nil {
		t.Fatal("expected error for unsupported schema version")
	}
	if summary.Status != StatusGenerationFailed {
		t.Fatalf("status = %q, want %q", summary.Status, StatusGenerationFailed)
	}
}

func TestGenerateMissingOutputPath(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	if err := os.WriteFile(evidencePath, []byte(`{"schema_version":"1.5","policy":{"findings":[]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(GenerateConfig{EvidencePath: evidencePath, OutputPath: ""}); err == nil {
		t.Fatal("expected error for missing output path")
	}
}

func TestGenerateOutputPathIsDirectory(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	if err := os.WriteFile(evidencePath, []byte(`{"schema_version":"1.5","policy":{"findings":[]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	outputDir := filepath.Join(dir, "out-is-dir")
	if err := os.Mkdir(outputDir, 0o755); err != nil {
		t.Fatal(err)
	}
	summary, err := Generate(GenerateConfig{EvidencePath: evidencePath, OutputPath: outputDir})
	if err == nil {
		t.Fatal("expected error when output path is a directory")
	}
	if summary.Status != StatusGenerationFailed {
		t.Fatalf("status = %q, want %q", summary.Status, StatusGenerationFailed)
	}
}

func TestGenerateUnsafeAffectedFilePath(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	evidence := `{"schema_version":"1.5","policy":{"findings":[{"rule_id":"max_changed_files","severity":"error","message":"msg","affected_files":["/etc/passwd"]}]}}`
	if err := os.WriteFile(evidencePath, []byte(evidence), 0o644); err != nil {
		t.Fatal(err)
	}
	summary, err := Generate(GenerateConfig{EvidencePath: evidencePath, OutputPath: filepath.Join(dir, "out.sarif")})
	if err == nil {
		t.Fatal("expected error for unsafe affected file path")
	}
	if summary.Status != StatusGenerationFailed {
		t.Fatalf("status = %q, want %q", summary.Status, StatusGenerationFailed)
	}
}

func TestGenerateWritesAtomicallyAndSucceeds(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	evidence := `{
		"schema_version": "1.5",
		"run_id": "runid123",
		"status": "policy_failed",
		"base_revision": "main",
		"head_revision": "feature",
		"provenance": {"resolved_base_commit": "abc123", "resolved_head_commit": "def456"},
		"policy": {
			"status": "failed",
			"findings": [
				{"rule_id": "max_changed_files", "severity": "error", "message": "too many files", "affected_files": ["a.go", "b.go"]},
				{"rule_id": "require_verification_passed", "severity": "error", "message": "verification did not pass", "affected_files": []}
			]
		}
	}`
	if err := os.WriteFile(evidencePath, []byte(evidence), 0o644); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(dir, "patchproof.sarif")

	summary, err := Generate(GenerateConfig{EvidencePath: evidencePath, OutputPath: outputPath})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if summary.Status != StatusGenerated {
		t.Fatalf("status = %q, want %q", summary.Status, StatusGenerated)
	}
	if summary.ResultCount != 3 {
		t.Fatalf("result_count = %d, want 3", summary.ResultCount)
	}
	if summary.ErrorCount != 3 {
		t.Fatalf("error_count = %d, want 3", summary.ErrorCount)
	}
	if summary.WarningCount != 0 {
		t.Fatalf("warning_count = %d, want 0", summary.WarningCount)
	}

	// Confirm the file was actually written and no leftover temp files remain.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "patchproof-sarif-") {
			t.Fatalf("leftover temporary file: %s", entry.Name())
		}
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	var decoded Log
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if decoded.Version != "2.1.0" {
		t.Fatalf("version = %q, want 2.1.0", decoded.Version)
	}
}

func TestGenerateExcludesStdoutStderrAndHostPaths(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	evidence := `{
		"schema_version": "1.5",
		"run_id": "runid123",
		"status": "passed",
		"repository": "/Users/example/secret-repo",
		"provenance": {
			"resolved_base_commit": "abc123",
			"resolved_head_commit": "def456",
			"requested_image": "golang:1.26"
		},
		"verification": {
			"stdout": "TOP SECRET STDOUT CONTENT",
			"stderr": "TOP SECRET STDERR CONTENT",
			"image": "golang:1.26",
			"command": "go test ./..."
		},
		"telemetry": {"endpoint": "https://otel.example.internal:4318"},
		"policy": {
			"status": "passed",
			"findings": []
		}
	}`
	if err := os.WriteFile(evidencePath, []byte(evidence), 0o644); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(dir, "patchproof.sarif")

	if _, err := Generate(GenerateConfig{EvidencePath: evidencePath, OutputPath: outputPath}); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, forbidden := range []string{
		"TOP SECRET STDOUT CONTENT",
		"TOP SECRET STDERR CONTENT",
		"/Users/example/secret-repo",
		"otel.example.internal",
	} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("SARIF output leaked sensitive value %q:\n%s", forbidden, text)
		}
	}
}
