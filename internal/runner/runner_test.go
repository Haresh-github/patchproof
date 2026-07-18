package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDockerArgsUseExecEnabledTmpDirAndEnvironment(t *testing.T) {
	args := dockerArgs(Config{Repo: "/tmp/repo", Image: "golang:1.26", Command: "go test ./...", Timeout: 2 * time.Minute})

	var foundTmpMount bool
	for index := 0; index < len(args)-1; index++ {
		if args[index] == "--tmpfs" && args[index+1] == "/tmp:rw,nosuid,nodev,exec,size=512m" {
			foundTmpMount = true
		}
	}

	if !foundTmpMount {
		t.Fatalf("docker args = %q, want /tmp tmpfs mount", args)
	}
	for _, want := range []string{
		"TMPDIR=/tmp",
		"GOTMPDIR=/tmp/go-tmp",
		"GOCACHE=/tmp/go-cache",
		"GOPATH=/tmp/gopath",
		"GOMODCACHE=/tmp/gomodcache",
		"HOME=/tmp/home",
	} {
		if !containsArgPair(args, "--env", want) {
			t.Fatalf("docker args = %q, want environment %q", args, want)
		}
	}
}

func TestDockerArgsMountsHostGoModCacheWhenAvailable(t *testing.T) {
	goModCache := t.TempDir()
	t.Setenv("GOMODCACHE", goModCache)
	t.Setenv("GOPATH", "")

	args := dockerArgs(Config{Repo: "/tmp/repo", Image: "golang:1.26", Command: "go test ./...", Timeout: 2 * time.Minute})

	if !containsArgPair(args, "-v", goModCache+":/tmp/gomodcache:ro") {
		t.Fatalf("docker args = %q, want Go module cache mount", args)
	}
}

func TestRunUsesDockerAndReportsPassed(t *testing.T) {
	tmp := t.TempDir()
	dockerPath := filepath.Join(tmp, "docker")
	script := "#!/bin/sh\nprintf 'docker stdout\\n'\nprintf 'docker stderr\\n' 1>&2\nexit 0\n"
	if err := os.WriteFile(dockerPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}

	t.Setenv("PATH", tmp+string(os.PathListSeparator)+os.Getenv("PATH"))

	result, err := Run(context.Background(), Config{
		Repo:    tmp,
		Image:   "golang:1.26",
		Command: "go test ./...",
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if result.Status != "passed" {
		t.Fatalf("status = %q, want passed", result.Status)
	}
	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0", result.ExitCode)
	}
	if !strings.Contains(result.Stdout, "docker stdout") {
		t.Fatalf("stdout = %q, want docker stdout", result.Stdout)
	}
	if !strings.Contains(result.Stderr, "docker stderr") {
		t.Fatalf("stderr = %q, want docker stderr", result.Stderr)
	}
}

func TestRunRejectsMissingDockerBinary(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	t.Setenv("PATH", path)

	_, err := Run(context.Background(), Config{Repo: tmp, Image: "golang:1.26", Command: "true", Timeout: time.Second})
	if err == nil {
		t.Fatal("expected error when docker is unavailable")
	}
	if !strings.Contains(err.Error(), "docker is not available") {
		t.Fatalf("error = %v, want docker is not available", err)
	}
}

func TestRunIntegrationWithDocker(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available")
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	result, err := Run(context.Background(), Config{Repo: repoRoot, Image: "golang:1.26", Command: "go test ./...", Timeout: 5 * time.Minute})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if result.Status != "passed" {
		t.Fatalf("status = %q, want passed\nstdout: %s\nstderr: %s", result.Status, result.Stdout, result.Stderr)
	}
	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout: %s\nstderr: %s", result.ExitCode, result.Stdout, result.Stderr)
	}
	if result.Status != "passed" {
		t.Fatalf("status = %q, want passed\nstdout: %s\nstderr: %s", result.Status, result.Stdout, result.Stderr)
	}
	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout: %s\nstderr: %s", result.ExitCode, result.Stdout, result.Stderr)
	}
}

func containsArgPair(args []string, key, value string) bool {
	for index := 0; index < len(args)-1; index++ {
		if args[index] == key && args[index+1] == value {
			return true
		}
	}
	return false
}
