package dashboard

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseEvidenceRejectsMissingRunID(t *testing.T) {
	_, err := parseEvidence([]byte(`{"schema_version":"1.6","created_at":"2024-01-01T00:00:00Z"}`))
	if err == nil {
		t.Fatal("parseEvidence() = nil, want error for missing run_id")
	}
}

func TestParseEvidenceRejectsMissingSchemaVersion(t *testing.T) {
	_, err := parseEvidence([]byte(`{"run_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","created_at":"2024-01-01T00:00:00Z"}`))
	if err == nil {
		t.Fatal("parseEvidence() = nil, want error for missing schema_version")
	}
}

func TestParseEvidenceRejectsInvalidCreatedAt(t *testing.T) {
	_, err := parseEvidence([]byte(`{"run_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","schema_version":"1.6","created_at":"not-a-timestamp"}`))
	if err == nil {
		t.Fatal("parseEvidence() = nil, want error for invalid created_at")
	}
}

func TestParseEvidenceRejectsMalformedJSON(t *testing.T) {
	_, err := parseEvidence([]byte(`{not json`))
	if err == nil {
		t.Fatal("parseEvidence() = nil, want error for malformed JSON")
	}
}

const fullVerificationEvidence = `{
  "schema_version": "1.6",
  "run_id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "created_at": "2024-01-01T00:00:00Z",
  "completed_at": "2024-01-01T00:01:00Z",
  "duration": "1m0s",
  "status": "passed",
  "repository": "/home/alice/projects/patchproof",
  "base_revision": "HEAD~1",
  "head_revision": "HEAD",
  "changed_files": [{"status": "modified", "path": "main.go"}],
  "verification": {
    "image": "golang:1.26",
    "command": "go test ./...",
    "exit_code": 0,
    "status": "passed",
    "duration": "30s",
    "stdout": "should never be rendered",
    "stderr": "should never be rendered"
  },
  "policy": {
    "status": "passed",
    "warning_count": 0,
    "error_count": 0,
    "findings": [{"rule_id": "R1", "severity": "warning", "message": "safe message", "affected_files": ["main.go"]}]
  },
  "provenance": {
    "requested_base_revision": "HEAD~1",
    "requested_head_revision": "HEAD",
    "resolved_base_commit": "deadbeef",
    "resolved_head_commit": "cafebabe",
    "requested_image": "golang:1.26",
    "resolved_image_reference": "golang@sha256:abc",
    "image_id": "sha256:abc",
    "image_digest": "sha256:abc",
    "docker_version": "24.0.0"
  },
  "impact_analysis": {
    "mode": "auto_test_go",
    "directly_changed_packages": ["./cmd/patchproof"],
    "affected_packages": ["./cmd/patchproof"],
    "selected_test_packages": ["./cmd/patchproof"],
    "fallback_to_all_packages": false,
    "generated_test_command": "go test ./cmd/patchproof/..."
  },
  "telemetry": {
    "enabled": true,
    "service_name": "patchproof",
    "trace_id": "trace-1",
    "root_span_id": "span-1",
    "export_status": "exported",
    "endpoint": "collector.example.com:4317"
  },
  "runtime_observation": {
    "enabled": true,
    "backend": "strace",
    "status": "captured",
    "process_summary": {"total_traced_processes": 2, "unique_executable_paths": [{"path": "/bin/sh", "count": 2}], "total_process_events": 2},
    "file_summary": {"workspace_files": [{"path": "go.mod", "count": 1}], "system_path_categories": [{"category": "/etc", "count": 3}], "total_file_events": 4},
    "network_summary": {"connection_attempts": [{"family": "AF_INET", "port": 80, "result": "ENETUNREACH", "destination_hash": "hash1", "count": 1}], "total_network_events": 1},
    "parse_warning_count": 0
  }
}`

func TestDetailFromEnvelopeIncludesAllSectionsForFullSchema(t *testing.T) {
	env, err := parseEvidence([]byte(fullVerificationEvidence))
	if err != nil {
		t.Fatalf("parseEvidence() = %v", err)
	}
	detail := detailFromEnvelope(env)

	if detail.GitProvenance == nil {
		t.Error("GitProvenance = nil, want present")
	}
	if detail.DockerVerification == nil {
		t.Error("DockerVerification = nil, want present")
	}
	if detail.Policy == nil {
		t.Error("Policy = nil, want present")
	} else if len(detail.Policy.Findings) != 1 {
		t.Errorf("Policy.Findings = %v, want 1 finding", detail.Policy.Findings)
	}
	if detail.ImpactAnalysis == nil {
		t.Error("ImpactAnalysis = nil, want present")
	}
	if detail.RuntimeObservation == nil {
		t.Error("RuntimeObservation = nil, want present")
	} else if detail.RuntimeObservation.ProcessCount != 2 {
		t.Errorf("RuntimeObservation.ProcessCount = %d, want 2", detail.RuntimeObservation.ProcessCount)
	}
	if detail.Telemetry == nil {
		t.Error("Telemetry = nil, want present")
	}
	if detail.Replay != nil {
		t.Error("Replay = non-nil, want nil for a verification report")
	}
}

func TestDetailFromEnvelopeExcludesStdoutStderr(t *testing.T) {
	env, err := parseEvidence([]byte(fullVerificationEvidence))
	if err != nil {
		t.Fatalf("parseEvidence() = %v", err)
	}
	detail := detailFromEnvelope(env)
	data, err := json.Marshal(detail)
	if err != nil {
		t.Fatalf("json.Marshal() = %v", err)
	}
	if strings.Contains(string(data), "should never be rendered") {
		t.Fatal("detail JSON leaked verification stdout/stderr")
	}
}

func TestDetailFromEnvelopeExcludesTelemetryEndpoint(t *testing.T) {
	env, err := parseEvidence([]byte(fullVerificationEvidence))
	if err != nil {
		t.Fatalf("parseEvidence() = %v", err)
	}
	detail := detailFromEnvelope(env)
	data, err := json.Marshal(detail)
	if err != nil {
		t.Fatalf("json.Marshal() = %v", err)
	}
	if strings.Contains(string(data), "collector.example.com") {
		t.Fatal("detail JSON leaked telemetry endpoint")
	}
}

func TestDetailFromEnvelopeSanitizesRepositoryPath(t *testing.T) {
	env, err := parseEvidence([]byte(fullVerificationEvidence))
	if err != nil {
		t.Fatalf("parseEvidence() = %v", err)
	}
	detail := detailFromEnvelope(env)
	if detail.Overview.Repository != "patchproof" {
		t.Errorf("Repository = %q, want %q", detail.Overview.Repository, "patchproof")
	}
	data, err := json.Marshal(detail)
	if err != nil {
		t.Fatalf("json.Marshal() = %v", err)
	}
	if strings.Contains(string(data), "alice") || strings.Contains(string(data), "/home/") {
		t.Fatalf("detail JSON leaked host path: %s", data)
	}
}

const minimalOldSchemaEvidence = `{
  "schema_version": "1.0",
  "run_id": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
  "created_at": "2023-06-01T00:00:00Z",
  "status": "analysis_completed",
  "repository": ".",
  "base_revision": "HEAD~1",
  "head_revision": "HEAD",
  "changed_files": []
}`

func TestDetailFromEnvelopeMissingSectionsAreNilForOldSchema(t *testing.T) {
	env, err := parseEvidence([]byte(minimalOldSchemaEvidence))
	if err != nil {
		t.Fatalf("parseEvidence() = %v", err)
	}
	detail := detailFromEnvelope(env)

	if detail.GitProvenance != nil {
		t.Error("GitProvenance = non-nil, want nil for schema 1.0")
	}
	if detail.DockerVerification != nil {
		t.Error("DockerVerification = non-nil, want nil for schema 1.0")
	}
	if detail.Policy != nil {
		t.Error("Policy = non-nil, want nil for schema 1.0")
	}
	if detail.ImpactAnalysis != nil {
		t.Error("ImpactAnalysis = non-nil, want nil for schema 1.0")
	}
	if detail.RuntimeObservation != nil {
		t.Error("RuntimeObservation = non-nil, want nil for schema 1.0")
	}
	if detail.Replay != nil {
		t.Error("Replay = non-nil, want nil for schema 1.0")
	}
	if detail.Telemetry != nil {
		t.Error("Telemetry = non-nil, want nil for schema 1.0")
	}
	if detail.ChangedFiles == nil {
		t.Error("ChangedFiles = nil, want non-nil empty slice")
	}
}

const replayEvidence = `{
  "schema_version": "1.6",
  "run_id": "cccccccccccccccccccccccccccccccc",
  "replay_of_run_id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "created_at": "2024-01-02T00:00:00Z",
  "status": "matched",
  "original_resolved_base_commit": "deadbeef",
  "original_resolved_head_commit": "cafebabe",
  "original_image_identity": "golang@sha256:abc",
  "replay_image_identity": "golang@sha256:abc",
  "verification": {"status": "passed", "exit_code": 0},
  "policy": {"status": "passed"},
  "comparison": {
    "verification_status": true,
    "verification_exit_code": true,
    "policy_status": true,
    "overall_status": true,
    "runtime_observation": true
  },
  "runtime_observation": {"enabled": false, "backend": "strace", "status": "disabled"},
  "telemetry": {"enabled": false, "export_status": "disabled"}
}`

func TestDetailFromEnvelopeReplaySectionPresent(t *testing.T) {
	env, err := parseEvidence([]byte(replayEvidence))
	if err != nil {
		t.Fatalf("parseEvidence() = %v", err)
	}
	if !env.isReplay() {
		t.Fatal("isReplay() = false, want true")
	}
	detail := detailFromEnvelope(env)
	if detail.Replay == nil {
		t.Fatal("Replay = nil, want present")
	}
	if detail.Replay.Status != "matched" {
		t.Errorf("Replay.Status = %q, want %q", detail.Replay.Status, "matched")
	}
	if detail.GitProvenance != nil {
		t.Error("GitProvenance = non-nil, want nil for a replay report")
	}
}

func TestSummaryFromEnvelopeReplayFields(t *testing.T) {
	env, err := parseEvidence([]byte(replayEvidence))
	if err != nil {
		t.Fatalf("parseEvidence() = %v", err)
	}
	summary := summaryFromEnvelope(env)
	if !summary.IsReplay {
		t.Error("IsReplay = false, want true")
	}
	if summary.ReplayStatus != "matched" {
		t.Errorf("ReplayStatus = %q, want %q", summary.ReplayStatus, "matched")
	}
	if summary.ReplayOfRunID != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Errorf("ReplayOfRunID = %q, want the original run ID", summary.ReplayOfRunID)
	}
}

func TestDetailFromEnvelopeRendersInjectionAttemptsAsData(t *testing.T) {
	injected := `{
	  "schema_version": "1.6",
	  "run_id": "dddddddddddddddddddddddddddddddd",
	  "created_at": "2024-01-01T00:00:00Z",
	  "status": "passed",
	  "policy": {"status": "failed", "error_count": 1, "findings": [{"rule_id": "R1", "severity": "error", "message": "<script>alert(1)</script>", "affected_files": ["<img src=x onerror=alert(1)>"]}]}
	}`
	env, err := parseEvidence([]byte(injected))
	if err != nil {
		t.Fatalf("parseEvidence() = %v", err)
	}
	detail := detailFromEnvelope(env)
	data, err := json.Marshal(detail)
	if err != nil {
		t.Fatalf("json.Marshal() = %v", err)
	}
	// json.Marshal HTML-escapes '<' and '>' by default, so a literal
	// "<script>" tag must never appear verbatim in the encoded output.
	if strings.Contains(string(data), "<script>") {
		t.Fatalf("detail JSON contains an unescaped script tag: %s", data)
	}
	if detail.Policy.Findings[0].Message != "<script>alert(1)</script>" {
		t.Error("finding message was altered instead of being passed through as data")
	}
}
