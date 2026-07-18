package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"patchproof/internal/runner"
)

func TestDiffCommandReportsChangedFiles(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init")
	git(t, repo, "config", "user.name", "PatchProof Test")
	git(t, repo, "config", "user.email", "patchproof@example.com")

	writeFile(t, repo, "modified.txt", "before\n")
	writeFile(t, repo, "deleted.txt", "delete me\n")
	writeFile(t, repo, "old-name.txt", "rename me\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "base")
	base := git(t, repo, "rev-parse", "HEAD")

	writeFile(t, repo, "modified.txt", "after\n")
	writeFile(t, repo, "added.txt", "new\n")
	if err := os.Remove(filepath.Join(repo, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "mv", "old-name.txt", "new-name.txt")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"diff", "--repo", repo, "--base", base, "--head", head}, &stdout, &stderr); err != nil {
		t.Fatalf("run diff: %v (stderr: %s)", err, stderr.String())
	}

	var result diffResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	want := []changedFile{
		{Status: "added", Path: "added.txt"},
		{Status: "deleted", Path: "deleted.txt"},
		{Status: "modified", Path: "modified.txt"},
		{Status: "renamed", Path: "new-name.txt", OldPath: "old-name.txt"},
	}
	if len(result.Files) != len(want) {
		t.Fatalf("files = %#v, want %#v", result.Files, want)
	}
	for index := range want {
		if result.Files[index] != want[index] {
			t.Errorf("files[%d] = %#v, want %#v", index, result.Files[index], want[index])
		}
	}
}

func TestDiffCommandRequiresRevisions(t *testing.T) {
	err := run([]string{"diff", "--repo", t.TempDir()}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("expected missing revision error")
	}
}

func TestDiffCommandWithoutOutputWritesOnlyStdout(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"diff", "--repo", repo, "--base", base, "--head", base}, &stdout, &stderr); err != nil {
		t.Fatalf("run diff: %v", err)
	}
	if stdout.Len() == 0 {
		t.Fatal("expected stdout output")
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected empty stderr, got %q", stderr.String())
	}
}

func TestDiffCommandWithOutputWritesEvidenceFile(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(repo, "evidence.json")

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"diff", "--repo", repo, "--base", base, "--head", base, "--output", outputPath}, &stdout, &stderr); err != nil {
		t.Fatalf("run diff: %v", err)
	}

	if !strings.Contains(stdout.String(), "\"files\"") {
		t.Fatalf("stdout = %q, want diff JSON", stdout.String())
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read evidence file: %v", err)
	}
	if !strings.Contains(string(data), "\"schema_version\"") {
		t.Fatalf("evidence file contents = %q, want schema_version", string(data))
	}
}

func TestDiffCommandWithInvalidOutputPath(t *testing.T) {
	repo := newTestRepo(t)
	dir := filepath.Join(repo, "nested")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	base := git(t, repo, "rev-parse", "HEAD")

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"diff", "--repo", repo, "--base", base, "--head", base, "--output", dir}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected error for directory output path")
	}
	if !strings.Contains(err.Error(), "write evidence report") {
		t.Fatalf("error = %v, want write evidence report", err)
	}
}

func TestRunCommandUsesRunnerAndPrintsJSON(t *testing.T) {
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
	if !strings.Contains(stdout.String(), "\"status\": \"passed\"") {
		t.Fatalf("stdout = %q, want passed status", stdout.String())
	}
}

func TestVerifyCommandWritesEvidenceForPassingRun(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(t.TempDir(), "evidence.json")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("verify run: %v", err)
	}
	if !strings.Contains(stdout.String(), "\"schema_version\": \"1.5\"") {
		t.Fatalf("stdout = %q, want verification schema version", stdout.String())
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read evidence file: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("decode evidence: %v", err)
	}
	if payload["status"] != "passed" {
		t.Fatalf("status = %v, want passed", payload["status"])
	}
	if payload["schema_version"] != "1.5" {
		t.Fatalf("schema_version = %v, want 1.5", payload["schema_version"])
	}
	if payload["verification"] == nil {
		t.Fatal("verification object missing")
	}
}

func TestVerifyCommandWritesEvidenceForFailedRun(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(t.TempDir(), "evidence.json")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "failed", ExitCode: 1, Stdout: "", Stderr: "test failed", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected verification failure")
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read evidence file: %v", err)
	}
	if !strings.Contains(string(data), "\"status\": \"failed\"") {
		t.Fatalf("evidence = %q, want failed status", string(data))
	}
}

func TestVerifyCommandWritesEvidenceWithPolicy(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "main.go", "package main\n")
	writeFile(t, repo, "util.go", "package main\n")
	git(t, repo, "add", "main.go", "util.go")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(t.TempDir(), "evidence.json")
	policyPath := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(policyPath, []byte(`{"schema_version":"1.0","max_changed_files":1}`), 0o644); err != nil {
		t.Fatal(err)
	}

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--policy", policyPath, "--output", outputPath}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected policy failure")
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read evidence file: %v", err)
	}
	if !strings.Contains(string(data), "\"schema_version\": \"1.5\"") {
		t.Fatalf("evidence = %q, want schema version 1.5", string(data))
	}
	if !strings.Contains(string(data), "\"status\": \"policy_failed\"") {
		t.Fatalf("evidence = %q, want policy_failed status", string(data))
	}
}

func TestVerifyCommandWritesEvidenceForRunnerError(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(t.TempDir(), "evidence.json")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "runner_error"}, errors.New("docker unavailable")
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected runner error")
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read evidence file: %v", err)
	}
	if !strings.Contains(string(data), "\"status\": \"runner_error\"") {
		t.Fatalf("evidence = %q, want runner_error status", string(data))
	}
	if !strings.Contains(string(data), "\"image\": \"golang:1.26\"") {
		t.Fatalf("evidence = %q, want image field", string(data))
	}
}

func TestVerifyCommandCleansTemporaryWorktree(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "hello.txt", "hello\n")
	git(t, repo, "add", "hello.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", filepath.Join(t.TempDir(), "evidence.json")}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("verify run: %v", err)
	}
	output, err := exec.Command("git", "-C", repo, "worktree", "list", "--porcelain").CombinedOutput()
	if err != nil {
		t.Fatalf("list worktrees: %v\n%s", err, output)
	}
	if strings.Contains(string(output), "patchproof-worktree-") {
		t.Fatalf("temporary worktree still present in output: %s", string(output))
	}
}

func TestVerifyCommandRejectsInvalidRevisions(t *testing.T) {
	repo := newTestRepo(t)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", "does-not-exist", "--head", "HEAD", "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", filepath.Join(t.TempDir(), "evidence.json")}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected invalid revision error")
	}
	if !strings.Contains(err.Error(), "base revision") {
		t.Fatalf("error = %v, want base revision failure", err)
	}
}

func TestVerifyCommandRejectsAutoTestGoConflict(t *testing.T) {
	repo := newTestRepo(t)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", "HEAD", "--head", "HEAD", "--image", "golang:1.26", "--command", "go test ./...", "--auto-test-go", "--timeout", "1s", "--output", filepath.Join(t.TempDir(), "evidence.json")}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected mutually exclusive flag error")
	}
	if !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("error = %v, want mutually exclusive", err)
	}
}

func TestVerifyCommandUsesAutomaticTestSelection(t *testing.T) {
	repo, base, head := newGoImpactRepo(t)
	outputPath := filepath.Join(t.TempDir(), "evidence.json")

	prev := runDockerVerification
	var capturedCommand string
	var capturedRepo string
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		capturedCommand = cfg.Command
		capturedRepo = cfg.Repo
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--auto-test-go", "--timeout", "1s", "--output", outputPath}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("verify run: %v", err)
	}
	if capturedRepo == "" {
		t.Fatal("expected docker repo path")
	}
	if capturedCommand != "go test example.com/patchproof/a example.com/patchproof/b" {
		t.Fatalf("command = %q", capturedCommand)
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read evidence: %v", err)
	}
	if !strings.Contains(string(data), "\"schema_version\": \"1.5\"") {
		t.Fatalf("evidence = %q, want schema version 1.5", string(data))
	}
	if !strings.Contains(string(data), "\"impact_analysis\"") {
		t.Fatalf("evidence = %q, want impact analysis", string(data))
	}
}

func TestVerifyCommandSupportsPathsWithSpaces(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "patch proof repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init")
	git(t, repo, "config", "user.name", "PatchProof Test")
	git(t, repo, "config", "user.email", "patchproof@example.com")
	writeFile(t, repo, "README.md", "hello\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "initial")
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "second.txt", "hello\n")
	git(t, repo, "add", "second.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	outputPath := filepath.Join(t.TempDir(), "output path", "evidence.json")
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		t.Fatal(err)
	}

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", outputPath}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("verify run: %v", err)
	}
	if _, err := os.Stat(outputPath); err != nil {
		t.Fatalf("stat evidence output: %v", err)
	}
}

func TestResolveRevisionUsesFullCommitHash(t *testing.T) {
	repo := newTestRepo(t)
	commit, err := resolveRevision(repo, "HEAD")
	if err != nil {
		t.Fatalf("resolve revision: %v", err)
	}
	if _, err := hex.DecodeString(commit); err != nil {
		t.Fatalf("resolveRevision returned non-hex commit %q: %v", commit, err)
	}
	if len(commit) != 40 {
		t.Fatalf("resolveRevision returned commit length %d, want 40", len(commit))
	}
}

func TestReplayCommandMatchesOriginalRun(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")

	originalOutput := filepath.Join(t.TempDir(), "original-evidence.json")
	replayOutput := filepath.Join(t.TempDir(), "replay-evidence.json")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", originalOutput}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v", err)
	}

	var replayStdout bytes.Buffer
	var replayStderr bytes.Buffer
	if err := run([]string{"replay", "--repo", repo, "--evidence", originalOutput, "--output", replayOutput}, &replayStdout, &replayStderr); err != nil {
		t.Fatalf("replay run: %v", err)
	}
	if !strings.Contains(replayStdout.String(), "\"status\": \"matched\"") {
		t.Fatalf("replay stdout = %q, want matched status", replayStdout.String())
	}
}

func TestReplayCommandPreservesOriginalRepositoryAndRevisions(t *testing.T) {
	repo := newTestRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "app.txt", "hello\n")
	git(t, repo, "add", "app.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")

	originalOutput := filepath.Join(t.TempDir(), "original-evidence.json")
	replayOutput := filepath.Join(t.TempDir(), "replay-evidence.json")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", originalOutput}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v", err)
	}

	if err := run([]string{"replay", "--repo", repo, "--evidence", originalOutput, "--output", replayOutput}, &stdout, &stderr); err != nil {
		t.Fatalf("replay run: %v", err)
	}

	data, err := os.ReadFile(replayOutput)
	if err != nil {
		t.Fatalf("read replay evidence: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("decode replay evidence: %v", err)
	}
	if payload["repository"] != repo {
		t.Fatalf("repository = %v, want %q", payload["repository"], repo)
	}
	if payload["base_revision"] != base {
		t.Fatalf("base_revision = %v, want %q", payload["base_revision"], base)
	}
	if payload["head_revision"] != head {
		t.Fatalf("head_revision = %v, want %q", payload["head_revision"], head)
	}
}

func TestReplayCommandPreservesAutoTestGoMode(t *testing.T) {
	repo, base, head := newGoImpactRepo(t)
	originalOutput := filepath.Join(t.TempDir(), "original-evidence.json")
	replayOutput := filepath.Join(t.TempDir(), "replay-evidence.json")

	prev := runDockerVerification
	var commands []string
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		commands = append(commands, cfg.Command)
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--auto-test-go", "--timeout", "1s", "--output", originalOutput}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v", err)
	}
	commands = nil

	var replayStdout bytes.Buffer
	var replayStderr bytes.Buffer
	if err := run([]string{"replay", "--repo", repo, "--evidence", originalOutput, "--output", replayOutput}, &replayStdout, &replayStderr); err != nil {
		t.Fatalf("replay run: %v", err)
	}
	if !strings.Contains(replayStdout.String(), "\"status\": \"matched\"") {
		t.Fatalf("replay stdout = %q, want matched status", replayStdout.String())
	}
	if len(commands) == 0 {
		t.Fatal("expected replay command to run")
	}
	if commands[0] != "go test example.com/patchproof/a example.com/patchproof/b" {
		t.Fatalf("replay command = %q", commands[0])
	}
}

func TestReplayCommandRejectsUnsupportedSchemaVersion(t *testing.T) {
	repo := newTestRepo(t)
	evidencePath := filepath.Join(t.TempDir(), "evidence.json")
	if err := os.WriteFile(evidencePath, []byte(`{"schema_version":"1.2"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"replay", "--repo", repo, "--evidence", evidencePath, "--output", filepath.Join(t.TempDir(), "replay.json")}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected unsupported schema version error")
	}
	if !strings.Contains(err.Error(), "unsupported schema version") {
		t.Fatalf("error = %v, want unsupported schema version", err)
	}
}

func TestReplayCommandRejectsMissingReplayInputs(t *testing.T) {
	repo := newTestRepo(t)
	evidencePath := filepath.Join(t.TempDir(), "evidence.json")
	baseCommit := git(t, repo, "rev-parse", "HEAD")
	payload := `{"schema_version":"1.4","run_id":"abc","created_at":"2026-07-17T00:00:00Z","completed_at":"2026-07-17T00:00:01Z","duration":"1s","status":"passed","repository":"` + repo + `","base_revision":"HEAD","head_revision":"HEAD","changed_files":[],"verification":{"image":"golang:1.26","command":"go test ./...","started_at":"2026-07-17T00:00:00Z","completed_at":"2026-07-17T00:00:01Z","duration":"1s","exit_code":0,"stdout":"","stderr":"","timed_out":false,"status":"passed"},"provenance":{"requested_base_revision":"HEAD","requested_head_revision":"HEAD","resolved_base_commit":"` + baseCommit + `","resolved_head_commit":"` + baseCommit + `","requested_image":"golang:1.26","resolved_image_reference":"golang:1.26","image_id":"sha256:abc","docker_version":"24.0"},"policy":{"status":"passed","evaluated_at":"2026-07-17T00:00:01Z","warning_count":0,"error_count":0,"findings":[]},"replay_inputs":{"command":"go test ./...","resolved_base_commit":"` + baseCommit + `","resolved_head_commit":"` + baseCommit + `"}}`
	if err := os.WriteFile(evidencePath, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"replay", "--repo", repo, "--evidence", evidencePath, "--output", filepath.Join(t.TempDir(), "replay.json")}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected missing replay inputs error")
	}
	if !strings.Contains(err.Error(), "missing replay inputs") {
		t.Fatalf("error = %v, want missing replay inputs", err)
	}
}

func TestReplayCommandRejectsMalformedJSON(t *testing.T) {
	repo := newTestRepo(t)
	evidencePath := filepath.Join(t.TempDir(), "evidence.json")
	if err := os.WriteFile(evidencePath, []byte(`{"schema_version":`), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"replay", "--repo", repo, "--evidence", evidencePath, "--output", filepath.Join(t.TempDir(), "replay.json")}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected malformed JSON error")
	}
	if !strings.Contains(err.Error(), "malformed JSON") {
		t.Fatalf("error = %v, want malformed JSON", err)
	}
}

func TestReplayCommandReportsMismatchedReplay(t *testing.T) {
	repo := newTestRepo(t)
	evidencePath := filepath.Join(t.TempDir(), "evidence.json")
	baseCommit := git(t, repo, "rev-parse", "HEAD")
	payload := `{"schema_version":"1.4","run_id":"abc","created_at":"2026-07-17T00:00:00Z","completed_at":"2026-07-17T00:00:01Z","duration":"1s","status":"passed","repository":"` + repo + `","base_revision":"HEAD","head_revision":"HEAD","changed_files":[],"verification":{"image":"golang:1.26","command":"go test ./...","started_at":"2026-07-17T00:00:00Z","completed_at":"2026-07-17T00:00:01Z","duration":"1s","exit_code":0,"stdout":"","stderr":"","timed_out":false,"status":"passed"},"provenance":{"requested_base_revision":"HEAD","requested_head_revision":"HEAD","resolved_base_commit":"` + baseCommit + `","resolved_head_commit":"` + baseCommit + `","requested_image":"golang:1.26","resolved_image_reference":"golang:1.26","image_id":"sha256:abc","docker_version":"24.0"},"policy":{"status":"passed","evaluated_at":"2026-07-17T00:00:01Z","warning_count":0,"error_count":0,"findings":[]},"replay_inputs":{"command":"go test ./...","timeout":"1s","resolved_base_commit":"` + baseCommit + `","resolved_head_commit":"` + baseCommit + `","resolved_container_image":"golang:1.26"}}`
	if err := os.WriteFile(evidencePath, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "failed", ExitCode: 1, Stdout: "", Stderr: "boom", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"replay", "--repo", repo, "--evidence", evidencePath, "--output", filepath.Join(t.TempDir(), "replay.json")}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "replay mismatch") {
		t.Fatalf("error = %v, want replay mismatch", err)
	}
}

func TestReplayCommandSupportsRepoAndOutputPathsWithSpaces(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "patch proof repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init")
	git(t, repo, "config", "user.name", "PatchProof Test")
	git(t, repo, "config", "user.email", "patchproof@example.com")
	writeFile(t, repo, "README.md", "hello\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "initial")
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "second.txt", "hello\n")
	git(t, repo, "add", "second.txt")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")

	outputDir := filepath.Join(t.TempDir(), "output dir")
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		t.Fatal(err)
	}
	originalOutput := filepath.Join(outputDir, "original evidence.json")
	replayOutput := filepath.Join(outputDir, "replay evidence.json")

	prev := runDockerVerification
	runDockerVerification = func(ctx context.Context, cfg runner.Config) (runner.Result, error) {
		return runner.Result{Status: "passed", ExitCode: 0, Stdout: "ok", Stderr: "", StartedAt: time.Now().UTC(), CompletedAt: time.Now().UTC(), Duration: "1s"}, nil
	}
	defer func() { runDockerVerification = prev }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"verify", "--repo", repo, "--base", base, "--head", head, "--image", "golang:1.26", "--command", "go test ./...", "--timeout", "1s", "--output", originalOutput}, &stdout, &stderr); err != nil {
		t.Fatalf("verify run: %v", err)
	}
	if err := run([]string{"replay", "--repo", repo, "--evidence", originalOutput, "--output", replayOutput}, &stdout, &stderr); err != nil {
		t.Fatalf("replay run: %v", err)
	}
	if _, err := os.Stat(replayOutput); err != nil {
		t.Fatalf("stat replay output: %v", err)
	}
}

func TestSignCommandPrintsIndentedJSON(t *testing.T) {
	root := t.TempDir()
	binDir, argsFile := installMainFakeCosign(t, signMainSuccessBody())
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COSIGN_ARGS_FILE", argsFile)
	evidencePath := filepath.Join(root, "evidence.json")
	bundlePath := filepath.Join(root, "bundle.sigstore.json")
	if err := os.WriteFile(evidencePath, []byte("{\"hello\":\"world\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"sign", "--evidence", evidencePath, "--bundle", bundlePath, "--keyless"}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("sign run: %v", err)
	}
	if !strings.Contains(stdout.String(), "\n  \"status\": \"signed\"") {
		t.Fatalf("stdout = %q, want indented JSON", stdout.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("decode sign JSON: %v", err)
	}
	if payload["status"] != "signed" {
		t.Fatalf("status = %v, want signed", payload["status"])
	}
}

func TestVerifySignatureCommandPrintsIndentedJSON(t *testing.T) {
	root := t.TempDir()
	binDir, argsFile := installMainFakeCosign(t, verifyMainSuccessBody())
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COSIGN_ARGS_FILE", argsFile)
	evidencePath := filepath.Join(root, "evidence.json")
	bundlePath := filepath.Join(root, "bundle.sigstore.json")
	if err := os.WriteFile(evidencePath, []byte("{\"hello\":\"world\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"verify-signature", "--evidence", evidencePath, "--bundle", bundlePath, "--key", filepath.Join(root, "cosign.pub")}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("verify-signature run: %v", err)
	}
	if !strings.Contains(stdout.String(), "\n  \"status\": \"valid\"") {
		t.Fatalf("stdout = %q, want indented JSON", stdout.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("decode verify JSON: %v", err)
	}
	if payload["status"] != "valid" {
		t.Fatalf("status = %v, want valid", payload["status"])
	}
}

func installMainFakeCosign(t *testing.T, body string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := "#!/bin/sh\nset -eu\n: \"${COSIGN_ARGS_FILE:?COSIGN_ARGS_FILE must be set}\"\nprintf '%s\n' \"$@\" > \"$COSIGN_ARGS_FILE\"\n" + body
	path := filepath.Join(dir, "cosign")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake cosign: %v", err)
	}
	return dir, argsFile
}

func signMainSuccessBody() string {
	return `
case "$1" in
sign-blob)
	shift
	bundle=""
	while [ $# -gt 0 ]; do
		case "$1" in
			--bundle)
				bundle="$2"
				shift 2
				;;
			--key)
				shift 2
				;;
			--yes)
				shift
				;;
			*)
				shift
				;;
		esac
	done
	: > "$bundle"
	exit 0
	;;
*)
	exit 99
	;;
esac
`
}

func verifyMainSuccessBody() string {
	return `
case "$1" in
verify-blob)
	exit 0
	;;
*)
	exit 99
	;;
esac
`
}

func newTestRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	git(t, repo, "init")
	git(t, repo, "config", "user.name", "PatchProof Test")
	git(t, repo, "config", "user.email", "patchproof@example.com")
	writeFile(t, repo, "README.md", "hello\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "initial")
	return repo
}

func git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	commandArgs := append([]string{"-C", repo}, args...)
	output, err := exec.Command("git", commandArgs...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return string(bytes.TrimSpace(output))
}

func writeFile(t *testing.T, repo, name, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, name), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newGoImpactRepo(t *testing.T) (string, string, string) {
	t.Helper()
	repo := t.TempDir()
	git(t, repo, "init")
	git(t, repo, "config", "user.name", "PatchProof Test")
	git(t, repo, "config", "user.email", "patchproof@example.com")
	writeFile(t, repo, "go.mod", "module example.com/patchproof\n\ngo 1.26\n")
	writeFile(t, repo, "a/a.go", "package a\n\nfunc Value() string { return \"base\" }\n")
	writeFile(t, repo, "b/b.go", "package b\n\nimport \"example.com/patchproof/a\"\n\nfunc Value() string { return a.Value() }\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "base")
	base := git(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "a/a.go", "package a\n\nfunc Value() string { return \"head\" }\n")
	git(t, repo, "add", "a/a.go")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")
	return repo, base, head
}
