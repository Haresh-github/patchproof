package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"patchproof/internal/history"
	"patchproof/internal/runner"
)

func TestVerifyCommandArchivesEvidenceWhenHistoryDirSet(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")

	outputPath := filepath.Join(t.TempDir(), "evidence.json")
	historyDir := filepath.Join(t.TempDir(), "history")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout, stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath, "--history-dir", historyDir}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v (stderr: %s)", err, stderr.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("decode stdout: %v", err)
	}
	runID, _ := payload["run_id"].(string)
	if runID == "" {
		t.Fatal("run_id missing from verify output")
	}

	archived, err := history.ReadRun(historyDir, runID)
	if err != nil {
		t.Fatalf("ReadRun: %v", err)
	}
	written, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read written evidence: %v", err)
	}
	if !bytes.Equal(archived, written) {
		t.Fatal("archived evidence bytes differ from the written evidence file")
	}
}

func TestVerifyCommandDoesNotArchiveWhenHistoryDirNotSet(t *testing.T) {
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
}

func TestReplayCommandArchivesEvidenceWhenHistoryDirSet(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")

	originalOutput := filepath.Join(t.TempDir(), "original-evidence.json")
	replayOutput := filepath.Join(t.TempDir(), "replay-evidence.json")
	historyDir := filepath.Join(t.TempDir(), "history")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout, stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", originalOutput}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v", err)
	}

	var replayStdout, replayStderr bytes.Buffer
	if err := run([]string{"replay", "--repo", repo, "--evidence", originalOutput, "--output", replayOutput, "--history-dir", historyDir}, &replayStdout, &replayStderr); err != nil {
		t.Fatalf("replay run: %v (stderr: %s)", err, replayStderr.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(replayStdout.Bytes(), &payload); err != nil {
		t.Fatalf("decode replay stdout: %v", err)
	}
	runID, _ := payload["run_id"].(string)
	if runID == "" {
		t.Fatal("run_id missing from replay output")
	}

	archived, err := history.ReadRun(historyDir, runID)
	if err != nil {
		t.Fatalf("ReadRun: %v", err)
	}
	written, err := os.ReadFile(replayOutput)
	if err != nil {
		t.Fatalf("read written replay evidence: %v", err)
	}
	if !bytes.Equal(archived, written) {
		t.Fatal("archived replay evidence bytes differ from the written evidence file")
	}
}
