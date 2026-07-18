package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"patchproof/internal/runner"
)

func TestSarifCommandRequiresEvidenceFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run([]string{"sarif", "--output", filepath.Join(t.TempDir(), "out.sarif")}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected error for missing --evidence flag")
	}
	if !strings.Contains(err.Error(), "--evidence") {
		t.Fatalf("error = %v, want mention of --evidence", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty output for flag validation error", stdout.String())
	}
}

func TestSarifCommandRequiresOutputFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run([]string{"sarif", "--evidence", filepath.Join(t.TempDir(), "evidence.json")}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected error for missing --output flag")
	}
	if !strings.Contains(err.Error(), "--output") {
		t.Fatalf("error = %v, want mention of --output", err)
	}
}

func TestSarifCommandMissingEvidenceFileExitsNonZero(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr bytes.Buffer
	err := run([]string{"sarif", "--evidence", filepath.Join(dir, "missing.json"), "--output", filepath.Join(dir, "out.sarif")}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected error for missing evidence file")
	}

	var summary map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &summary); err != nil {
		t.Fatalf("decode summary: %v (stdout: %s)", err, stdout.String())
	}
	if summary["status"] != "generation_failed" {
		t.Fatalf("status = %v, want generation_failed", summary["status"])
	}
}

func TestSarifCommandGeneratesEmptyReportAndExitsZero(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	evidence := `{"schema_version":"1.5","run_id":"run1","status":"passed","policy":{"status":"passed","findings":[]}}`
	if err := os.WriteFile(evidencePath, []byte(evidence), 0o644); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(dir, "patchproof.sarif")

	var stdout, stderr bytes.Buffer
	if err := run([]string{"sarif", "--evidence", evidencePath, "--output", outputPath}, &stdout, &stderr); err != nil {
		t.Fatalf("sarif run: %v (stderr: %s)", err, stderr.String())
	}

	var summary map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &summary); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	for _, key := range []string{"status", "evidence_path", "output_path", "warning_count", "error_count", "result_count"} {
		if _, ok := summary[key]; !ok {
			t.Fatalf("summary %#v missing key %q", summary, key)
		}
	}
	if summary["status"] != "generated" {
		t.Fatalf("status = %v, want generated", summary["status"])
	}
	if summary["result_count"].(float64) != 0 {
		t.Fatalf("result_count = %v, want 0", summary["result_count"])
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if !strings.Contains(string(data), `"results": []`) {
		t.Fatalf("output = %s, want empty results array", data)
	}
}

func TestSarifCommandGeneratesReportWithFindingsAndExitsZero(t *testing.T) {
	dir := t.TempDir()
	evidencePath := filepath.Join(dir, "evidence.json")
	evidence := `{
		"schema_version": "1.5",
		"run_id": "run1",
		"status": "policy_failed",
		"provenance": {"resolved_base_commit": "base1", "resolved_head_commit": "head1"},
		"policy": {
			"status": "failed",
			"findings": [
				{"rule_id": "max_changed_files", "severity": "error", "message": "too many files", "affected_files": ["a.go", "b.go"]}
			]
		}
	}`
	if err := os.WriteFile(evidencePath, []byte(evidence), 0o644); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(dir, "patchproof.sarif")

	var stdout, stderr bytes.Buffer
	if err := run([]string{"sarif", "--evidence", evidencePath, "--output", outputPath}, &stdout, &stderr); err != nil {
		t.Fatalf("sarif run: %v (stderr: %s)", err, stderr.String())
	}

	var summary map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &summary); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if summary["result_count"].(float64) != 2 {
		t.Fatalf("result_count = %v, want 2", summary["result_count"])
	}
	if summary["error_count"].(float64) != 2 {
		t.Fatalf("error_count = %v, want 2", summary["error_count"])
	}
}

// TestSarifIntegrationFromVerifyEvidence generates real PatchProof
// verification evidence (with a fake Docker runner so no Docker daemon or
// network access is required), converts it to SARIF, and confirms the SARIF
// results match the policy findings recorded in the evidence file.
func TestSarifIntegrationFromVerifyEvidence(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "main.go", "package main\n")
	writeFile(t, repo, "util.go", "package main\n")
	git(t, repo, "add", "main.go", "util.go")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")

	evidencePath := filepath.Join(t.TempDir(), "patchproof-evidence.json")
	policyPath := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(policyPath, []byte(`{"schema_version":"1.0","max_changed_files":1}`), 0o644); err != nil {
		t.Fatal(err)
	}

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var verifyStdout, verifyStderr bytes.Buffer
	verifyErr := run([]string{
		"verify", "--repo", repo, "--base", base, "--head", head,
		"--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s",
		"--policy", policyPath, "--output", evidencePath,
	}, &verifyStdout, &verifyStderr)
	if verifyErr == nil {
		t.Fatal("expected policy failure from verify command")
	}

	var evidencePayload struct {
		Policy struct {
			Status   string `json:"status"`
			Findings []struct {
				RuleID        string   `json:"rule_id"`
				Severity      string   `json:"severity"`
				Message       string   `json:"message"`
				AffectedFiles []string `json:"affected_files"`
			} `json:"findings"`
		} `json:"policy"`
	}
	evidenceData, err := os.ReadFile(evidencePath)
	if err != nil {
		t.Fatalf("read evidence: %v", err)
	}
	if err := json.Unmarshal(evidenceData, &evidencePayload); err != nil {
		t.Fatalf("decode evidence: %v", err)
	}
	if len(evidencePayload.Policy.Findings) == 0 {
		t.Fatal("expected at least one policy finding in evidence")
	}

	sarifPath := filepath.Join(t.TempDir(), "patchproof.sarif")
	var sarifStdout, sarifStderr bytes.Buffer
	if err := run([]string{"sarif", "--evidence", evidencePath, "--output", sarifPath}, &sarifStdout, &sarifStderr); err != nil {
		t.Fatalf("sarif run: %v (stderr: %s)", err, sarifStderr.String())
	}

	var sarifLog struct {
		Version string `json:"version"`
		Runs    []struct {
			Results []struct {
				RuleID  string `json:"ruleId"`
				Level   string `json:"level"`
				Message struct {
					Text string `json:"text"`
				} `json:"message"`
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	sarifData, err := os.ReadFile(sarifPath)
	if err != nil {
		t.Fatalf("read sarif: %v", err)
	}
	if err := json.Unmarshal(sarifData, &sarifLog); err != nil {
		t.Fatalf("parse sarif JSON: %v", err)
	}
	if sarifLog.Version != "2.1.0" {
		t.Fatalf("version = %q, want 2.1.0", sarifLog.Version)
	}
	if len(sarifLog.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(sarifLog.Runs))
	}

	wantFiles := map[string]bool{}
	for _, finding := range evidencePayload.Policy.Findings {
		if len(finding.AffectedFiles) == 0 {
			continue
		}
		for _, file := range finding.AffectedFiles {
			wantFiles[file] = true
		}
	}
	gotFiles := map[string]bool{}
	for _, result := range sarifLog.Runs[0].Results {
		if result.RuleID != evidencePayload.Policy.Findings[0].RuleID {
			t.Fatalf("unexpected ruleId %q in SARIF results", result.RuleID)
		}
		for _, location := range result.Locations {
			gotFiles[location.PhysicalLocation.ArtifactLocation.URI] = true
		}
	}
	for file := range wantFiles {
		if !gotFiles[file] {
			t.Fatalf("SARIF results missing file %q from evidence findings; got %#v", file, gotFiles)
		}
	}
}
