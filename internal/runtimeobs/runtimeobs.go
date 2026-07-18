// Package runtimeobs provides optional, sanitized runtime behavior
// observation (processes, file accesses, and network connection attempts)
// for a PatchProof Docker verification run. Observation is disabled unless
// explicitly requested, uses only the Go standard library, and never
// records raw strace text, full argument arrays, environment variables,
// host paths, or raw destination addresses in its results.
package runtimeobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"patchproof/internal/runner"
)

// Backend identifies the runtime observation implementation. Strace is the
// only supported backend.
const Backend = "strace"

// Observation status values.
const (
	StatusDisabled          = "disabled"
	StatusCaptured          = "captured"
	StatusPartial           = "partial"
	StatusObservationFailed = "observation_failed"
)

// traceMountPath is the read-write mount point, inside the container, where
// raw strace output is written. Nothing outside this directory is ever
// written by the observer, and its host-side temporary directory is always
// removed once parsing completes (or fails).
const traceMountPath = "/patchproof-trace"

// straceCheckTimeout bounds the quick "does strace exist in this image"
// preflight check so a missing or hanging image cannot stall verification.
const straceCheckTimeout = 30 * time.Second

// Config describes a single observed verification run.
type Config struct {
	// Repo is the host path mounted read-only at /workspace, matching
	// runner.Config.Repo.
	Repo string
	// Image is the Docker image to run.
	Image string
	// Command is the shell command to execute (and observe) inside the
	// container, matching runner.Config.Command.
	Command string
	// Timeout bounds the observed container run.
	Timeout time.Duration
}

// ExecutablePathCount records a distinct executable path observed via
// process-start events, and how many times it was executed.
type ExecutablePathCount struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// WorkspaceFileCount records a distinct repository-relative file path
// observed via file-access events, and how many times it was accessed.
type WorkspaceFileCount struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// SystemPathCategoryCount records a non-workspace system path category
// observed via file-access events, and how many times it was accessed.
type SystemPathCategoryCount struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// NetworkAttempt records a sanitized network connection attempt. The
// destination address is never stored; only its SHA-256 hash is retained.
type NetworkAttempt struct {
	Family          string `json:"family"`
	Port            int    `json:"port,omitempty"`
	Result          string `json:"result"`
	DestinationHash string `json:"destination_hash,omitempty"`
	Count           int    `json:"count"`
}

// ProcessSummary summarizes observed process-start activity.
type ProcessSummary struct {
	TotalTracedProcesses  int                   `json:"total_traced_processes"`
	UniqueExecutablePaths []ExecutablePathCount `json:"unique_executable_paths"`
	TotalProcessEvents    int                   `json:"total_process_events"`
}

// FileSummary summarizes observed file-access activity.
type FileSummary struct {
	WorkspaceFiles       []WorkspaceFileCount      `json:"workspace_files"`
	SystemPathCategories []SystemPathCategoryCount `json:"system_path_categories"`
	TotalFileEvents      int                       `json:"total_file_events"`
}

// NetworkSummary summarizes observed network connection attempts.
type NetworkSummary struct {
	ConnectionAttempts []NetworkAttempt `json:"connection_attempts"`
	TotalNetworkEvents int              `json:"total_network_events"`
}

// Observation is the sanitized, deterministic result of a runtime
// observation attempt. It never contains raw strace text, full command
// argument arrays, environment variables, raw file system paths outside the
// workspace, or raw destination addresses.
type Observation struct {
	Enabled           bool           `json:"enabled"`
	Backend           string         `json:"backend"`
	Status            string         `json:"status"`
	ProcessSummary    ProcessSummary `json:"process_summary"`
	FileSummary       FileSummary    `json:"file_summary"`
	NetworkSummary    NetworkSummary `json:"network_summary"`
	ParseWarningCount int            `json:"parse_warning_count"`
}

// Disabled returns the Observation value used whenever runtime observation
// was not requested. Runtime observation is disabled by default.
func Disabled() Observation {
	return Observation{Enabled: false, Backend: Backend, Status: StatusDisabled}
}

// NetworkOccurred reports whether any network connection attempts were
// observed.
func (o Observation) NetworkOccurred() bool {
	return len(o.NetworkSummary.ConnectionAttempts) > 0
}

// ExecutablePathSet returns the sorted, deduplicated set of executable
// paths observed, without counts.
func (o Observation) ExecutablePathSet() []string {
	paths := make([]string, 0, len(o.ProcessSummary.UniqueExecutablePaths))
	for _, entry := range o.ProcessSummary.UniqueExecutablePaths {
		paths = append(paths, entry.Path)
	}
	return paths
}

// WorkspaceFileSet returns the sorted, deduplicated set of workspace-
// relative accessed files observed, without counts.
func (o Observation) WorkspaceFileSet() []string {
	paths := make([]string, 0, len(o.FileSummary.WorkspaceFiles))
	for _, entry := range o.FileSummary.WorkspaceFiles {
		paths = append(paths, entry.Path)
	}
	return paths
}

// Comparison is the result of comparing two observations, restricted to the
// fields that must match for a replay to be considered consistent. Exact
// syscall counts are intentionally excluded because runtime behavior may
// include harmless variation between runs.
type Comparison struct {
	StatusMatch          bool `json:"status_match"`
	NetworkOccurredMatch bool `json:"network_occurred_match"`
	ExecutablePathsMatch bool `json:"executable_paths_match"`
	WorkspaceFilesMatch  bool `json:"workspace_files_match"`
}

// Matched reports whether every compared aspect matched.
func (c Comparison) Matched() bool {
	return c.StatusMatch && c.NetworkOccurredMatch && c.ExecutablePathsMatch && c.WorkspaceFilesMatch
}

// Compare compares two observations across only: observation status,
// whether any network attempts occurred, the unique executable-path set,
// and the workspace-relative accessed-file set.
func Compare(original, replay Observation) Comparison {
	return Comparison{
		StatusMatch:          original.Status == replay.Status,
		NetworkOccurredMatch: original.NetworkOccurred() == replay.NetworkOccurred(),
		ExecutablePathsMatch: stringSliceEqual(original.ExecutablePathSet(), replay.ExecutablePathSet()),
		WorkspaceFilesMatch:  stringSliceEqual(original.WorkspaceFileSet(), replay.WorkspaceFileSet()),
	}
}

func stringSliceEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

// Observe runs cfg.Command inside the requested Docker image under strace,
// capturing a sanitized summary of process, file, and network activity. It
// always removes its temporary host-side trace directory before returning,
// regardless of whether verification passed, failed, timed out, or whether
// observation itself could not be completed.
//
// Observe returns a usable runner.Result whenever any verification
// information is available (including a best-effort plain, unobserved run
// when observation cannot start at all), so that verification evidence can
// still be produced even when observation fails. Observe returns a non-nil
// error only when observation could not be completed (Status ==
// StatusObservationFailed) or when cfg is invalid.
func Observe(ctx context.Context, cfg Config) (Observation, runner.Result, error) {
	if strings.TrimSpace(cfg.Repo) == "" {
		return Observation{}, runner.Result{Status: "runner_error"}, errors.New("--repo is required")
	}
	if strings.TrimSpace(cfg.Image) == "" {
		return Observation{}, runner.Result{Status: "runner_error"}, errors.New("--image is required")
	}
	if strings.TrimSpace(cfg.Command) == "" {
		return Observation{}, runner.Result{Status: "runner_error"}, errors.New("--command is required")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Minute
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return Observation{Enabled: true, Backend: Backend, Status: StatusObservationFailed},
			runner.Result{Status: "runner_error"},
			fmt.Errorf("runtime observation failed: docker is not available: %w", err)
	}

	if err := checkStraceAvailable(ctx, cfg.Image); err != nil {
		fallback, _ := runner.Run(ctx, runner.Config{Repo: cfg.Repo, Image: cfg.Image, Command: cfg.Command, Timeout: cfg.Timeout})
		return Observation{Enabled: true, Backend: Backend, Status: StatusObservationFailed},
			fallback,
			fmt.Errorf("runtime observation failed: %w", err)
	}

	traceDir, err := os.MkdirTemp("", "patchproof-trace-*")
	if err != nil {
		fallback, _ := runner.Run(ctx, runner.Config{Repo: cfg.Repo, Image: cfg.Image, Command: cfg.Command, Timeout: cfg.Timeout})
		return Observation{Enabled: true, Backend: Backend, Status: StatusObservationFailed},
			fallback,
			fmt.Errorf("runtime observation failed: create temporary trace directory: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(traceDir)
	}()

	args := dockerArgsForObservation(cfg, traceDir)
	started := time.Now().UTC()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	completed := time.Now().UTC()

	result := runner.Result{
		Image:       cfg.Image,
		Command:     cfg.Command,
		StartedAt:   started,
		CompletedAt: completed,
		Duration:    completed.Sub(started).String(),
		Stdout:      stdout.String(),
		Stderr:      stderr.String(),
	}
	switch {
	case runErr != nil && ctx.Err() != nil:
		result.TimedOut = true
		result.Status = "timed_out"
	case runErr != nil:
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			result.Status = "failed"
		} else {
			result.Status = "runner_error"
		}
	default:
		result.Status = "passed"
	}

	parsed, warnings, parseErr := ParseTraceDir(traceDir)
	observation := Observation{
		Enabled:           true,
		Backend:           Backend,
		ProcessSummary:    parsed.ProcessSummary,
		FileSummary:       parsed.FileSummary,
		NetworkSummary:    parsed.NetworkSummary,
		ParseWarningCount: warnings,
	}
	switch {
	case parseErr != nil || parsed.ProcessSummary.TotalTracedProcesses == 0:
		observation.Status = StatusObservationFailed
		return observation, result, errors.New("runtime observation failed: no trace data captured")
	case warnings > 0:
		observation.Status = StatusPartial
	default:
		observation.Status = StatusCaptured
	}
	return observation, result, nil
}

// checkStraceAvailable verifies that strace exists inside image before any
// verification work begins, using the same hardened container flags as the
// verification run itself (minus the trace mount and SYS_PTRACE, which are
// unnecessary for a simple existence check).
func checkStraceAvailable(ctx context.Context, image string) error {
	checkCtx, cancel := context.WithTimeout(ctx, straceCheckTimeout)
	defer cancel()
	args := []string{
		"run", "--rm",
		"--network", "none",
		"--read-only",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"--tmpfs", "/tmp:rw,nosuid,nodev,size=64m",
		image, "/bin/sh", "-lc", "command -v strace",
	}
	cmd := exec.CommandContext(checkCtx, "docker", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("strace not available in image %q: %w (%s)", image, err, strings.TrimSpace(string(output)))
	}
	return nil
}

// dockerArgsForObservation builds the docker run invocation used for an
// observed verification: the same hardened base flags as an unobserved run
// (network none, read-only root filesystem, all capabilities dropped,
// no-new-privileges, and the existing PID/memory/CPU/tmpfs limits), plus
// only --cap-add SYS_PTRACE and a dedicated read-write mount for trace
// output. The repository mount remains read-only. The requested command is
// executed under strace via /bin/sh -lc inside the container.
func dockerArgsForObservation(cfg Config, traceDir string) []string {
	args := runner.BaseDockerArgs(runner.Config{Repo: cfg.Repo, Image: cfg.Image, Command: cfg.Command, Timeout: cfg.Timeout})
	args = append(args, "--cap-add", "SYS_PTRACE", "-v", traceDir+":"+traceMountPath+":rw")
	args = append(args, cfg.Image, "/bin/sh", "-lc", straceScript(cfg.Command))
	return args
}

// straceScript builds the shell fragment that runs the verification command
// under strace, following child processes and tracing only process, file,
// and network syscall categories. Raw traces are written only into
// /patchproof-trace, split one file per traced process (strace's -ff mode),
// never to stdout/stderr or anywhere else.
func straceScript(command string) string {
	inner := runner.CommandScript(command)
	return fmt.Sprintf(
		"strace -f -ff -s 256 -e trace=%%process,%%file,%%network -o %s/trace -- /bin/sh -c %s",
		traceMountPath,
		shellQuote(inner),
	)
}

// shellQuote wraps s in single quotes suitable for embedding inside a
// /bin/sh -lc argument, escaping any single quotes already present.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
