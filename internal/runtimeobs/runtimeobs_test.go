package runtimeobs

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestDockerArgsForObservationConstruction(t *testing.T) {
	args := dockerArgsForObservation(Config{Repo: "/tmp/repo", Image: "golang:1.26", Command: "go test ./...", Timeout: 2 * time.Minute}, "/tmp/trace-host-dir")

	for _, want := range []string{
		"--network", "none",
		"--read-only",
		"no-new-privileges",
	} {
		if !containsArg(args, want) {
			t.Fatalf("docker args = %q, want to contain %q", args, want)
		}
	}
	if !containsArgPair(args, "--cap-add", "SYS_PTRACE") {
		t.Fatalf("docker args = %q, want --cap-add SYS_PTRACE", args)
	}
	if !containsArgPair(args, "--cap-drop", "ALL") {
		t.Fatalf("docker args = %q, want --cap-drop ALL", args)
	}
	if !containsArgPair(args, "-v", "/tmp/trace-host-dir:/patchproof-trace:rw") {
		t.Fatalf("docker args = %q, want read-write trace mount", args)
	}
	if !containsArgPair(args, "-v", "/tmp/repo:/workspace:ro") {
		t.Fatalf("docker args = %q, want read-only repository mount", args)
	}
	for _, forbidden := range []string{"--privileged", "seccomp=unconfined", "/var/run/docker.sock", "/root", "--cap-add=ALL"} {
		if containsArg(args, forbidden) {
			t.Fatalf("docker args = %q, must not contain %q", args, forbidden)
		}
	}

	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "strace") {
		t.Fatalf("docker args = %q, want strace invocation", joined)
	}
	if !strings.Contains(joined, "-ff") {
		t.Fatalf("docker args = %q, want -ff (follow forks, one file per process)", joined)
	}
	if !strings.Contains(joined, "trace=%process,%file,%network") {
		t.Fatalf("docker args = %q, want process/file/network trace categories only", joined)
	}
	if !strings.Contains(joined, "-o /patchproof-trace/trace") {
		t.Fatalf("docker args = %q, want raw trace written only under /patchproof-trace", joined)
	}
}

func TestStraceScriptExecutesViaShellNotHostShell(t *testing.T) {
	script := straceScript("go test ./...")
	if !strings.Contains(script, "/bin/sh -c") {
		t.Fatalf("script = %q, want nested /bin/sh -c invocation inside the container", script)
	}
	if !strings.Contains(script, "go test ./...") {
		t.Fatalf("script = %q, want the requested command embedded", script)
	}
}

func TestDisabledObservationByDefault(t *testing.T) {
	obs := Disabled()
	if obs.Enabled {
		t.Fatal("Disabled() observation must have Enabled = false")
	}
	if obs.Status != StatusDisabled {
		t.Fatalf("status = %q, want %q", obs.Status, StatusDisabled)
	}
	if obs.Backend != Backend {
		t.Fatalf("backend = %q, want %q", obs.Backend, Backend)
	}
	if len(obs.ProcessSummary.UniqueExecutablePaths) != 0 || len(obs.FileSummary.WorkspaceFiles) != 0 || len(obs.NetworkSummary.ConnectionAttempts) != 0 {
		t.Fatalf("disabled observation must carry no captured data: %#v", obs)
	}
}

func TestObserveValidatesConfig(t *testing.T) {
	cases := []Config{
		{Image: "golang:1.26", Command: "go test ./..."},
		{Repo: "/tmp/repo", Command: "go test ./..."},
		{Repo: "/tmp/repo", Image: "golang:1.26"},
	}
	for _, cfg := range cases {
		if _, _, err := Observe(context.Background(), cfg); err == nil {
			t.Fatalf("cfg = %#v, want validation error", cfg)
		}
	}
}

func TestObserveReportsErrorWhenDockerUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	obs, result, err := Observe(context.Background(), Config{Repo: t.TempDir(), Image: "golang:1.26", Command: "true", Timeout: time.Second})
	if err == nil {
		t.Fatal("expected an error when docker is unavailable")
	}
	if obs.Status != StatusObservationFailed {
		t.Fatalf("status = %q, want %q", obs.Status, StatusObservationFailed)
	}
	if result.Status != "runner_error" {
		t.Fatalf("result status = %q, want runner_error", result.Status)
	}
}

func TestCompareMatchesOnlyRequiredAspects(t *testing.T) {
	original := Observation{
		Status:         StatusCaptured,
		ProcessSummary: ProcessSummary{UniqueExecutablePaths: []ExecutablePathCount{{Path: "/usr/local/go/bin/go", Count: 5}}},
		FileSummary:    FileSummary{WorkspaceFiles: []WorkspaceFileCount{{Path: "go.mod", Count: 9}}},
		NetworkSummary: NetworkSummary{ConnectionAttempts: []NetworkAttempt{{Family: "AF_INET", Port: 443, Result: "ENETUNREACH", Count: 1}}},
	}
	replay := Observation{
		Status:         StatusCaptured,
		ProcessSummary: ProcessSummary{UniqueExecutablePaths: []ExecutablePathCount{{Path: "/usr/local/go/bin/go", Count: 11}}},
		FileSummary:    FileSummary{WorkspaceFiles: []WorkspaceFileCount{{Path: "go.mod", Count: 2}}},
		NetworkSummary: NetworkSummary{ConnectionAttempts: []NetworkAttempt{{Family: "AF_INET6", Port: 443, Result: "ENETUNREACH", Count: 40}}},
	}

	comparison := Compare(original, replay)
	if !comparison.Matched() {
		t.Fatalf("comparison = %#v, want matched despite differing counts/families", comparison)
	}

	replay.Status = StatusPartial
	if Compare(original, replay).Matched() {
		t.Fatal("expected mismatch on differing status")
	}

	replay.Status = StatusCaptured
	replay.NetworkSummary.ConnectionAttempts = nil
	if Compare(original, replay).Matched() {
		t.Fatal("expected mismatch when network attempts occurred only in one observation")
	}

	replay.NetworkSummary = original.NetworkSummary
	replay.ProcessSummary.UniqueExecutablePaths = []ExecutablePathCount{{Path: "/usr/local/go/bin/other", Count: 5}}
	if Compare(original, replay).Matched() {
		t.Fatal("expected mismatch on differing executable path set")
	}

	replay.ProcessSummary = original.ProcessSummary
	replay.FileSummary.WorkspaceFiles = []WorkspaceFileCount{{Path: "other.go", Count: 9}}
	if Compare(original, replay).Matched() {
		t.Fatal("expected mismatch on differing workspace file set")
	}
}

func containsArg(args []string, value string) bool {
	for _, arg := range args {
		if arg == value {
			return true
		}
	}
	return false
}

func containsArgPair(args []string, key, value string) bool {
	for index := 0; index < len(args)-1; index++ {
		if args[index] == key && args[index+1] == value {
			return true
		}
	}
	return false
}
