package runtimeobs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// observerTestImage is the local development image built from
// images/go-observer/Dockerfile. These tests skip entirely unless Docker is
// available and that image has already been built locally.
const observerTestImage = "patchproof/go-observer:local"

func requireDockerAndObserverImage(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not available")
	}
	if err := exec.Command("docker", "image", "inspect", observerTestImage).Run(); err != nil {
		t.Skipf("observer image %s has not been built; run: docker build -t %s -f images/go-observer/Dockerfile .", observerTestImage, observerTestImage)
	}
}

// tracePathsInTempDir lists any leftover PatchProof trace directories under
// the host temporary directory, matching the "patchproof-trace-*" pattern
// used by Observe.
func tracePathsInTempDir(t *testing.T) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(os.TempDir(), "patchproof-trace-*"))
	if err != nil {
		t.Fatalf("glob temp dir: %v", err)
	}
	return matches
}

func TestDockerIntegrationCapturesChildProcessFileAndNetworkActivity(t *testing.T) {
	requireDockerAndObserverImage(t)

	before := tracePathsInTempDir(t)

	repo := t.TempDir()
	markerPath := filepath.Join(repo, "marker.txt")
	if err := os.WriteFile(markerPath, []byte("hello patchproof\n"), 0o644); err != nil {
		t.Fatalf("write marker file: %v", err)
	}
	originalContents, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatalf("read marker file: %v", err)
	}

	command := strings.Join([]string{
		"cat /workspace/marker.txt > /dev/null",
		"sh -c true",
		"(bash -c 'exec 3<>/dev/tcp/198.51.100.7/80' 2>/dev/null || true)",
	}, " ; ")

	obs, result, err := Observe(context.Background(), Config{
		Repo:    repo,
		Image:   observerTestImage,
		Command: command,
		Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("Observe returned error: %v (stdout=%q stderr=%q)", err, result.Stdout, result.Stderr)
	}
	if obs.Status != StatusCaptured && obs.Status != StatusPartial {
		t.Fatalf("status = %q, want %q or %q (stderr=%q)", obs.Status, StatusCaptured, StatusPartial, result.Stderr)
	}

	if obs.ProcessSummary.TotalTracedProcesses < 2 {
		t.Fatalf("total traced processes = %d, want at least 2 (parent shell + spawned child)", obs.ProcessSummary.TotalTracedProcesses)
	}

	foundMarker := false
	for _, file := range obs.FileSummary.WorkspaceFiles {
		if file.Path == "marker.txt" {
			foundMarker = true
		}
	}
	if !foundMarker {
		t.Fatalf("workspace files = %#v, want marker.txt to have been observed", obs.FileSummary.WorkspaceFiles)
	}

	if !obs.NetworkOccurred() {
		t.Fatalf("expected at least one recorded network connection attempt, got none (network_summary=%#v)", obs.NetworkSummary)
	}
	for _, attempt := range obs.NetworkSummary.ConnectionAttempts {
		if attempt.DestinationHash == "198.51.100.7" {
			t.Fatal("raw destination address must never be stored")
		}
	}

	after := tracePathsInTempDir(t)
	if len(after) > len(before) {
		t.Fatalf("temporary trace directories leaked: before=%v after=%v", before, after)
	}

	newContents, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatalf("read marker file after observation: %v", err)
	}
	if string(originalContents) != string(newContents) {
		t.Fatal("the original repository file was modified by observation")
	}
}
