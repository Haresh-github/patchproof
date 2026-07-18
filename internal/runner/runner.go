package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	Repo    string
	Image   string
	Command string
	Timeout time.Duration
}

type Result struct {
	Image       string    `json:"image"`
	Command     string    `json:"command"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
	Duration    string    `json:"duration"`
	ExitCode    int       `json:"exit_code"`
	Stdout      string    `json:"stdout"`
	Stderr      string    `json:"stderr"`
	TimedOut    bool      `json:"timed_out"`
	Status      string    `json:"status"`
}

func Run(ctx context.Context, cfg Config) (Result, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return Result{Status: "runner_error"}, fmt.Errorf("docker is not available: %w", err)
	}
	if strings.TrimSpace(cfg.Repo) == "" {
		return Result{Status: "runner_error"}, fmt.Errorf("--repo is required")
	}
	if info, err := os.Stat(cfg.Repo); err != nil {
		return Result{Status: "runner_error"}, fmt.Errorf("--repo must be an existing directory: %w", err)
	} else if !info.IsDir() {
		return Result{Status: "runner_error"}, fmt.Errorf("--repo must be a directory")
	}
	if strings.TrimSpace(cfg.Image) == "" {
		return Result{}, fmt.Errorf("--image is required")
	}
	if strings.TrimSpace(cfg.Command) == "" {
		return Result{}, fmt.Errorf("--command is required")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Minute
	}

	started := time.Now().UTC()
	var stdout, stderr bytes.Buffer

	dockerArgs := dockerArgs(cfg)
	if len(dockerArgs) == 0 {
		return Result{Status: "runner_error"}, errors.New("build docker arguments")
	}

	cmd := exec.CommandContext(ctx, "docker", dockerArgs...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	completed := time.Now().UTC()

	result := Result{
		Image:       cfg.Image,
		Command:     cfg.Command,
		StartedAt:   started,
		CompletedAt: completed,
		Duration:    completed.Sub(started).String(),
		ExitCode:    0,
		Stdout:      stdout.String(),
		Stderr:      stderr.String(),
		TimedOut:    false,
		Status:      "runner_error",
	}

	if err != nil {
		if ctx.Err() != nil {
			result.TimedOut = true
			result.Status = "timed_out"
			return result, nil
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			result.Status = "failed"
			return result, nil
		}
		result.Status = "runner_error"
		return result, fmt.Errorf("docker run: %w", err)
	}

	result.ExitCode = 0
	result.Status = "passed"
	return result, nil
}

func dockerArgs(cfg Config) []string {
	args := BaseDockerArgs(cfg)
	args = append(args, cfg.Image, "/bin/sh", "-lc", CommandScript(cfg.Command))
	return args
}

// BaseDockerArgs returns the shared, security-hardened `docker run` argument
// prefix used for verification containers: the container is unprivileged,
// isolated from the network, read-only at the root filesystem, stripped of
// all Linux capabilities, and given only a bounded, exec-enabled `/tmp`
// tmpfs. The repository is mounted read-only at /workspace. Callers append
// any additional flags (such as extra mounts or capability grants), followed
// by the image reference and the command to execute.
func BaseDockerArgs(cfg Config) []string {
	args := []string{
		"run",
		"--rm",
		"--network", "none",
		"--read-only",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"--pids-limit", "256",
		"--memory", "512m",
		"--cpus", "1",
		"--tmpfs", "/tmp:rw,nosuid,nodev,exec,size=512m",
		"--env", "TMPDIR=/tmp",
		"--env", "GOTMPDIR=/tmp/go-tmp",
		"--env", "GOCACHE=/tmp/go-cache",
		"--env", "GOPATH=/tmp/gopath",
		"--env", "GOMODCACHE=/tmp/gomodcache",
		"--env", "HOME=/tmp/home",
		"--env", "PATH=/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	}
	if goModCache := hostGoModCache(); goModCache != "" {
		args = append(args, "-v", goModCache+":/tmp/gomodcache:ro")
	}
	args = append(args, "-v", cfg.Repo+":/workspace:ro", "-w", "/workspace")
	return args
}

// CommandScript returns the shell script executed inside the verification
// container: it prepares writable scratch directories under the /tmp
// tmpfs, changes into /workspace, exports the same environment variables
// applied via --env, and finally runs command.
func CommandScript(command string) string {
	return fmt.Sprintf("mkdir -p /tmp/go-cache /tmp/go-tmp /tmp/gopath /tmp/gomodcache /tmp/home && cd /workspace && export TMPDIR=/tmp GOTMPDIR=/tmp/go-tmp GOCACHE=/tmp/go-cache GOPATH=/tmp/gopath GOMODCACHE=/tmp/gomodcache HOME=/tmp/home PATH=/usr/local/go/bin:$PATH; %s", command)
}

func hostGoModCache() string {
	for _, dir := range []string{
		strings.TrimSpace(os.Getenv("GOMODCACHE")),
		filepath.Join(firstPathEntry(os.Getenv("GOPATH")), "pkg", "mod"),
		filepath.Join(strings.TrimSpace(os.Getenv("HOME")), "go", "pkg", "mod"),
	} {
		if dir == "" {
			continue
		}
		info, err := os.Stat(dir)
		if err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}

func firstPathEntry(pathList string) string {
	for _, entry := range filepath.SplitList(pathList) {
		entry = strings.TrimSpace(entry)
		if entry != "" {
			return entry
		}
	}
	return ""
}
