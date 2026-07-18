package evidence

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReportJSONSerialization(t *testing.T) {
	report := Report{
		SchemaVersion: "1.0",
		RunID:         "0123456789abcdef0123456789abcdef",
		CreatedAt:     "2026-07-17T12:34:56.789012345Z",
		Status:        "analysis_completed",
		Repository:    "/tmp/repo",
		BaseRevision:  "base",
		HeadRevision:  "head",
		ChangedFiles:  []ChangedFile{{Status: "modified", Path: "foo.txt"}},
	}

	data, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}

	text := string(data)
	for _, want := range []string{`"schema_version":"1.0"`, `"run_id":"0123456789abcdef0123456789abcdef"`, `"changed_files"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("marshal output %q does not contain %q", text, want)
		}
	}
}

func TestNewReportIncludesRequiredFields(t *testing.T) {
	report := NewReport("/tmp/repo", "base", "head", []ChangedFile{{Status: "added", Path: "new.txt"}})

	if report.SchemaVersion != "1.0" {
		t.Fatalf("schema version = %q, want %q", report.SchemaVersion, "1.0")
	}
	if report.RunID == "" {
		t.Fatal("run ID should not be empty")
	}
	if report.CreatedAt == "" {
		t.Fatal("created_at should not be empty")
	}
	if report.Status != "analysis_completed" {
		t.Fatalf("status = %q, want %q", report.Status, "analysis_completed")
	}
	if report.Repository != "/tmp/repo" {
		t.Fatalf("repository = %q, want %q", report.Repository, "/tmp/repo")
	}
	if report.BaseRevision != "base" {
		t.Fatalf("base revision = %q, want %q", report.BaseRevision, "base")
	}
	if report.HeadRevision != "head" {
		t.Fatalf("head revision = %q, want %q", report.HeadRevision, "head")
	}
	if len(report.ChangedFiles) != 1 {
		t.Fatalf("changed files = %d, want 1", len(report.ChangedFiles))
	}
}

func TestReportUsesUTCAndRFC3339Nano(t *testing.T) {
	report := NewReport("/tmp/repo", "base", "head", nil)

	parsed, err := time.Parse(time.RFC3339Nano, report.CreatedAt)
	if err != nil {
		t.Fatalf("parse created_at: %v", err)
	}
	if parsed.Location() != time.UTC {
		t.Fatalf("created_at location = %v, want UTC", parsed.Location())
	}
	if !strings.HasSuffix(report.CreatedAt, "Z") {
		t.Fatalf("created_at = %q, want UTC timestamp ending in Z", report.CreatedAt)
	}
}

func TestNewRunIDUsesHexEncoding(t *testing.T) {
	report := NewReport("/tmp/repo", "base", "head", nil)

	if len(report.RunID) != 32 {
		t.Fatalf("run ID length = %d, want 32", len(report.RunID))
	}
	if _, err := hex.DecodeString(report.RunID); err != nil {
		t.Fatalf("decode run ID: %v", err)
	}
}

func TestNewReportUsesEmptyChangedFilesSlice(t *testing.T) {
	report := NewReport("/tmp/repo", "base", "head", nil)

	if report.ChangedFiles == nil {
		t.Fatal("changed_files should not be nil")
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	if !strings.Contains(string(data), `"changed_files":[]`) {
		t.Fatalf("marshal output %q should contain an empty changed_files array", string(data))
	}
}

func TestWriteReportToFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "evidence.json")
	report := NewReport("/tmp/repo", "base", "head", []ChangedFile{{Status: "modified", Path: "foo.txt"}})

	if err := WriteReport(path, report); err != nil {
		t.Fatalf("write report: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read evidence file: %v", err)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Fatalf("evidence file should end with newline, got %q", string(data))
	}
	if !strings.Contains(string(data), "\n  \"schema_version\"") {
		t.Fatalf("evidence file should be indented JSON, got %q", string(data))
	}
}

func TestWriteReportRejectsDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := WriteReport(dir, NewReport("/tmp/repo", "base", "head", nil)); err == nil {
		t.Fatal("expected error when output path is a directory")
	}
}

func TestWriteVerificationReportWritesAtomically(t *testing.T) {
	path := filepath.Join(t.TempDir(), "verification.json")
	report := NewVerificationReport("/tmp/repo", "base", "head", nil, Verification{}, Policy{}, Provenance{}, ReplayInputs{})
	if err := WriteVerificationReport(path, report); err != nil {
		t.Fatalf("write verification report: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read verification report: %v", err)
	}
	if !strings.Contains(string(data), "\"schema_version\": \"1.5\"") {
		t.Fatalf("verification report = %q, want schema 1.5", string(data))
	}
}

func TestNewVerificationReportUsesSchemaVersion15(t *testing.T) {
	report := NewVerificationReport("/tmp/repo", "base", "head", nil, Verification{}, Policy{}, Provenance{}, ReplayInputs{})
	if report.SchemaVersion != "1.5" {
		t.Fatalf("schema version = %q, want 1.5", report.SchemaVersion)
	}
	if report.ImpactAnalysis.SelectionReasons == nil {
		t.Fatal("impact analysis selection reasons should not be nil")
	}
}
