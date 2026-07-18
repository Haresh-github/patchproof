package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"patchproof/internal/runner"
	"patchproof/internal/runtimeobs"
)

func TestRunCommandObserveRuntimeDisabledByDefault(t *testing.T) {
	tmp := t.TempDir()
	dockerPath := filepath.Join(tmp, "docker")
	script := "#!/bin/sh\nprintf 'docker ok\\n'\nexit 0\n"
	if err := os.WriteFile(dockerPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}
	t.Setenv("PATH", tmp+string(os.PathListSeparator)+os.Getenv("PATH"))

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"run", "--repo", tmp, "--image", "golang:1.26", "--command", "echo hi", "--timeout", "1s"}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run command: %v", err)
	}
	if strings.Contains(stdout.String(), "runtime_observation") {
		t.Fatalf("stdout = %q, want no runtime_observation field when --observe-runtime is not set", stdout.String())
	}
}

func TestRunCommandObserveRuntimeIncludesObservation(t *testing.T) {
	prev := runObservedVerification
	runObservedVerification = func(ctx context.Context, cfg runtimeobs.Config) (runtimeobs.Observation, runner.Result, error) {
		return runtimeobs.Observation{
				Enabled: true,
				Backend: runtimeobs.Backend,
				Status:  runtimeobs.StatusCaptured,
				ProcessSummary: runtimeobs.ProcessSummary{
					TotalTracedProcesses:  1,
					UniqueExecutablePaths: []runtimeobs.ExecutablePathCount{{Path: "/bin/sh", Count: 1}},
				},
			}, runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"},
			nil
	}
	defer func() { runObservedVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"run", "--repo", t.TempDir(), "--image", "golang:1.26", "--command", "echo hi", "--timeout", "1s", "--observe-runtime"}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run command: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	observation, ok := payload["runtime_observation"].(map[string]any)
	if !ok {
		t.Fatalf("output = %q, want a runtime_observation object", stdout.String())
	}
	if observation["status"] != runtimeobs.StatusCaptured {
		t.Fatalf("runtime_observation.status = %v, want %q", observation["status"], runtimeobs.StatusCaptured)
	}
}

func TestRunCommandObserveRuntimeNonzeroExitOnObservationFailure(t *testing.T) {
	prev := runObservedVerification
	runObservedVerification = func(ctx context.Context, cfg runtimeobs.Config) (runtimeobs.Observation, runner.Result, error) {
		return runtimeobs.Observation{Enabled: true, Backend: runtimeobs.Backend, Status: runtimeobs.StatusObservationFailed},
			runner.Result{Status: "runner_error"},
			errors.New("runtime observation failed: no trace data captured")
	}
	defer func() { runObservedVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"run", "--repo", t.TempDir(), "--image", "golang:1.26", "--command", "echo hi", "--timeout", "1s", "--observe-runtime"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected a non-nil error when runtime observation fails")
	}
}

func TestVerifyCommandObserveRuntimeDisabledByDefaultProducesDisabledObservation(t *testing.T) {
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

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v", err)
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read evidence file: %v", err)
	}
	var report struct {
		RuntimeObservation struct {
			Enabled bool   `json:"enabled"`
			Status  string `json:"status"`
		} `json:"runtime_observation"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode evidence: %v", err)
	}
	if report.RuntimeObservation.Enabled {
		t.Fatal("runtime_observation.enabled = true, want false when --observe-runtime is not set")
	}
	if report.RuntimeObservation.Status != runtimeobs.StatusDisabled {
		t.Fatalf("runtime_observation.status = %q, want %q", report.RuntimeObservation.Status, runtimeobs.StatusDisabled)
	}
}

func TestVerifyCommandObserveRuntimeWritesObservationToEvidence(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(t.TempDir(), "evidence.json")

	prev := runObservedVerification
	runObservedVerification = func(ctx context.Context, cfg runtimeobs.Config) (runtimeobs.Observation, runner.Result, error) {
		return runtimeobs.Observation{
				Enabled: true,
				Backend: runtimeobs.Backend,
				Status:  runtimeobs.StatusCaptured,
				FileSummary: runtimeobs.FileSummary{
					WorkspaceFiles: []runtimeobs.WorkspaceFileCount{{Path: "app.txt", Count: 1}},
				},
			}, runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"},
			nil
	}
	defer func() { runObservedVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath, "--observe-runtime"}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v", err)
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read evidence file: %v", err)
	}
	if !strings.Contains(string(data), "\"schema_version\": \"1.6\"") {
		t.Fatalf("evidence = %q, want schema version 1.6", string(data))
	}
	var report struct {
		RuntimeObservation struct {
			Enabled     bool `json:"enabled"`
			FileSummary struct {
				WorkspaceFiles []struct {
					Path string `json:"path"`
				} `json:"workspace_files"`
			} `json:"file_summary"`
		} `json:"runtime_observation"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode evidence: %v", err)
	}
	if !report.RuntimeObservation.Enabled {
		t.Fatal("runtime_observation.enabled = false, want true when --observe-runtime is set")
	}
	if len(report.RuntimeObservation.FileSummary.WorkspaceFiles) != 1 || report.RuntimeObservation.FileSummary.WorkspaceFiles[0].Path != "app.txt" {
		t.Fatalf("workspace files = %#v, want app.txt", report.RuntimeObservation.FileSummary.WorkspaceFiles)
	}
}

func TestReplayCommandPreservesRuntimeObservationEnabledFlag(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	originalOutput := filepath.Join(t.TempDir(), "evidence.json")

	prevObserve := runObservedVerification
	observation := runtimeobs.Observation{
		Enabled: true,
		Backend: runtimeobs.Backend,
		Status:  runtimeobs.StatusCaptured,
		ProcessSummary: runtimeobs.ProcessSummary{
			TotalTracedProcesses:  1,
			UniqueExecutablePaths: []runtimeobs.ExecutablePathCount{{Path: "/bin/sh", Count: 1}},
		},
	}
	runObservedVerification = func(ctx context.Context, cfg runtimeobs.Config) (runtimeobs.Observation, runner.Result, error) {
		return observation, runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runObservedVerification = prevObserve }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", originalOutput, "--observe-runtime"}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v", err)
	}

	replayOutput := filepath.Join(t.TempDir(), "replay-evidence.json")
	var replayStdout bytes.Buffer
	var replayStderr bytes.Buffer
	if err := run([]string{"replay", "--repo", repo, "--evidence", originalOutput, "--output", replayOutput}, &replayStdout, &replayStderr); err != nil {
		t.Fatalf("replay run: %v (stderr: %s)", err, replayStderr.String())
	}

	data, err := os.ReadFile(replayOutput)
	if err != nil {
		t.Fatalf("read replay evidence: %v", err)
	}
	if !strings.Contains(string(data), "\"schema_version\": \"1.6\"") {
		t.Fatalf("replay evidence = %q, want schema version 1.6", string(data))
	}
	var replayReport struct {
		RuntimeObservation struct {
			Enabled bool   `json:"enabled"`
			Status  string `json:"status"`
		} `json:"runtime_observation"`
		Comparison struct {
			RuntimeObservation bool `json:"runtime_observation"`
		} `json:"comparison"`
	}
	if err := json.Unmarshal(data, &replayReport); err != nil {
		t.Fatalf("decode replay evidence: %v", err)
	}
	if !replayReport.RuntimeObservation.Enabled {
		t.Fatal("replay runtime_observation.enabled = false, want true (preserved from original evidence)")
	}
	if !replayReport.Comparison.RuntimeObservation {
		t.Fatal("replay comparison.runtime_observation = false, want true")
	}
}
