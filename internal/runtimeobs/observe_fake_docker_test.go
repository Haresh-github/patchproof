package runtimeobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFakeDocker installs a fake "docker" executable on PATH for the
// duration of the test. script is a POSIX shell script body.
func writeFakeDocker(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	dockerPath := filepath.Join(dir, "docker")
	if err := os.WriteFile(dockerPath, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestObserveFallsBackAndFailsWhenStraceMissing(t *testing.T) {
	writeFakeDocker(t, `
case "$*" in
  *"command -v strace"*) exit 1 ;;
esac
printf 'fallback verification output\n'
exit 0
`)

	obs, result, err := Observe(context.Background(), Config{Repo: t.TempDir(), Image: "golang:1.26", Command: "go test ./...", Timeout: time.Second})
	if err == nil {
		t.Fatal("expected an error when strace is unavailable in the image")
	}
	if obs.Status != StatusObservationFailed {
		t.Fatalf("status = %q, want %q", obs.Status, StatusObservationFailed)
	}
	if !obs.Enabled {
		t.Fatal("observation should be marked enabled (it was requested), even though it failed")
	}
	if result.Status != "passed" {
		t.Fatalf("fallback verification result status = %q, want passed (verification info should still be preserved)", result.Status)
	}
	if !strings.Contains(result.Stdout, "fallback verification output") {
		t.Fatalf("fallback stdout = %q, want fallback output preserved", result.Stdout)
	}
}

func TestObserveCapturesAndAlwaysCleansUpTraceDirectory(t *testing.T) {
	var recordedTraceDir string
	writeFakeDocker(t, `
case "$*" in
  *"command -v strace"*) printf '/usr/bin/strace\n'; exit 0 ;;
esac

hostdir=""
prev=""
for arg in "$@"; do
  case "$prev" in
    -v)
      case "$arg" in
        *:/patchproof-trace:rw) hostdir="${arg%:/patchproof-trace:rw}" ;;
      esac
      ;;
  esac
  prev="$arg"
done

if [ -n "$hostdir" ]; then
  echo "$hostdir" > `+"`dirname \"$0\"`"+`/tracedir.txt
  cat > "$hostdir/trace.100" <<'EOF'
execve("/usr/local/go/bin/go", ["go", "test", "./..."], 0x7ffd00000000) = 0
openat(AT_FDCWD, "/workspace/go.mod", O_RDONLY) = 3
connect(4, {sa_family=AF_INET, sin_port=htons(443), sin_addr=inet_addr("93.184.216.34")}, 16) = -1 ENETUNREACH (Network is unreachable)
EOF
fi
exit 0
`)

	obs, result, err := Observe(context.Background(), Config{Repo: t.TempDir(), Image: "golang:1.26", Command: "go test ./...", Timeout: time.Second})
	if err != nil {
		t.Fatalf("Observe returned error: %v", err)
	}
	if obs.Status != StatusCaptured {
		t.Fatalf("status = %q, want %q", obs.Status, StatusCaptured)
	}
	if result.Status != "passed" {
		t.Fatalf("verification status = %q, want passed", result.Status)
	}
	if got := len(obs.ProcessSummary.UniqueExecutablePaths); got != 1 {
		t.Fatalf("unique executables = %d, want 1", got)
	}
	if got := obs.ProcessSummary.UniqueExecutablePaths[0].Path; got != "/usr/local/go/bin/go" {
		t.Fatalf("executable path = %q, want /usr/local/go/bin/go", got)
	}
	if got := len(obs.FileSummary.WorkspaceFiles); got != 1 || obs.FileSummary.WorkspaceFiles[0].Path != "go.mod" {
		t.Fatalf("workspace files = %#v, want [go.mod]", obs.FileSummary.WorkspaceFiles)
	}
	if !obs.NetworkOccurred() {
		t.Fatal("expected a recorded network connection attempt")
	}

	recordedTraceDir = readTraceDirRecord(t)
	if recordedTraceDir == "" {
		t.Fatal("fake docker never recorded a trace mount directory")
	}
	if _, err := os.Stat(recordedTraceDir); !os.IsNotExist(err) {
		t.Fatalf("temporary trace directory %q was not removed (err=%v)", recordedTraceDir, err)
	}
}

// readTraceDirRecord finds the tracedir.txt marker file written by the fake
// docker script (co-located with the fake docker binary on PATH) and
// returns the trace directory path it recorded.
func readTraceDirRecord(t *testing.T) string {
	t.Helper()
	for _, dir := range strings.Split(os.Getenv("PATH"), string(os.PathListSeparator)) {
		data, err := os.ReadFile(filepath.Join(dir, "tracedir.txt"))
		if err == nil {
			return strings.TrimSpace(string(data))
		}
	}
	return ""
}
