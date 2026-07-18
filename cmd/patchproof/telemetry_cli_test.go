package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"patchproof/internal/runner"
)

func TestVerifyCommandTelemetryDisabledByDefault(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(t.TempDir(), "evidence.json")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout, stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v (stderr: %s)", err, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty when telemetry is disabled", stderr.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("decode stdout: %v", err)
	}
	telemetryPayload, ok := payload["telemetry"].(map[string]any)
	if !ok {
		t.Fatalf("telemetry object missing from evidence: %#v", payload)
	}
	if telemetryPayload["enabled"] != false {
		t.Fatalf("telemetry.enabled = %v, want false", telemetryPayload["enabled"])
	}
	if telemetryPayload["export_status"] != "disabled" {
		t.Fatalf("telemetry.export_status = %v, want disabled", telemetryPayload["export_status"])
	}
	if _, present := telemetryPayload["trace_id"]; present {
		t.Fatalf("telemetry.trace_id should be omitted when disabled, got %v", telemetryPayload["trace_id"])
	}
	if _, present := telemetryPayload["endpoint"]; present {
		t.Fatalf("telemetry.endpoint should be omitted when disabled, got %v", telemetryPayload["endpoint"])
	}
}

func TestVerifyCommandRejectsInvalidSampleRate(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(t.TempDir(), "evidence.json")

	called := false
	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		called = true
		return runner.Result{Status: "passed", ExitCode: 0}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout, stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath, "--otel-endpoint", "localhost:4317", "--otel-sample-rate", "2"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected an error for an invalid --otel-sample-rate")
	}
	if called {
		t.Fatal("verification should not run when telemetry configuration is invalid")
	}
}

func TestVerifyCommandTelemetryFailureDoesNotAffectOutcome(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(t.TempDir(), "evidence.json")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout, stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath, "--otel-endpoint", "127.0.0.1:1", "--otel-insecure"}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("verify run: %v (stderr: %s)", err, stderr.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("decode stdout: %v", err)
	}
	if payload["status"] != "passed" {
		t.Fatalf("status = %v, want passed even though telemetry export failed", payload["status"])
	}
	telemetryPayload, ok := payload["telemetry"].(map[string]any)
	if !ok {
		t.Fatalf("telemetry object missing from evidence: %#v", payload)
	}
	if telemetryPayload["enabled"] != true {
		t.Fatalf("telemetry.enabled = %v, want true", telemetryPayload["enabled"])
	}
	if telemetryPayload["endpoint"] != "127.0.0.1:1" {
		t.Fatalf("telemetry.endpoint = %v, want sanitized host:port", telemetryPayload["endpoint"])
	}
	traceID, _ := telemetryPayload["trace_id"].(string)
	if len(traceID) != 32 {
		t.Fatalf("telemetry.trace_id = %q, want a 32 character hex trace ID", traceID)
	}
	if status := telemetryPayload["export_status"]; status != "export_failed" && status != "exported" {
		t.Fatalf("telemetry.export_status = %v, want export_failed or exported", status)
	}
	if stderr.Len() > 0 {
		if strings.Contains(stderr.String(), repo) {
			t.Fatalf("stderr leaked repository path: %q", stderr.String())
		}
	}
}
