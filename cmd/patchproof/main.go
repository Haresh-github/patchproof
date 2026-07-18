package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"patchproof/internal/evidence"
	"patchproof/internal/runner"
)

type changedFile struct {
	Status  string `json:"status"`
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
}

type diffResult struct {
	Files []changedFile `json:"files"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "patchproof:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("expected a command (available: diff, run)")
	}

	switch args[0] {
	case "diff":
		return runDiff(args[1:], stdout, stderr)
	case "run":
		return runVerification(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runDiff(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("diff", flag.ContinueOnError)
	flags.SetOutput(stderr)
	repo := flags.String("repo", ".", "path to the Git repository")
	base := flags.String("base", "", "base Git revision")
	head := flags.String("head", "", "head Git revision")
	output := flags.String("output", "", "optional path to write evidence JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if *base == "" || *head == "" {
		return errors.New("--base and --head are required")
	}

	files, err := gitChangedFiles(*repo, *base, *head)
	if err != nil {
		return err
	}

	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(diffResult{Files: files}); err != nil {
		return err
	}

	if *output == "" {
		return nil
	}

	changedFiles := make([]evidence.ChangedFile, 0, len(files))
	for _, file := range files {
		changedFiles = append(changedFiles, evidence.ChangedFile{Status: file.Status, Path: file.Path, OldPath: file.OldPath})
	}

	report := evidence.NewReport(*repo, *base, *head, changedFiles)
	if err := evidence.WriteReport(*output, report); err != nil {
		return fmt.Errorf("write evidence report: %w", err)
	}
	return nil
}

func runVerification(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	repo := flags.String("repo", ".", "path to the repository to mount")
	image := flags.String("image", "", "Docker image to run")
	command := flags.String("command", "", "command to run inside the container")
	timeout := flags.Duration("timeout", 2*time.Minute, "timeout for the container command")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if strings.TrimSpace(*repo) == "" {
		return errors.New("--repo is required")
	}
	if strings.TrimSpace(*image) == "" {
		return errors.New("--image is required")
	}
	if strings.TrimSpace(*command) == "" {
		return errors.New("--command is required")
	}
	if *timeout <= 0 {
		return errors.New("--timeout must be greater than zero")
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	result, err := runner.Run(ctx, runner.Config{
		Repo:    *repo,
		Image:   *image,
		Command: *command,
		Timeout: *timeout,
	})
	if err != nil {
		return err
	}

	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		return err
	}
	if result.Status == "passed" {
		return nil
	}
	return fmt.Errorf("verification failed with status %q", result.Status)
}

func gitChangedFiles(repo, base, head string) ([]changedFile, error) {
	command := exec.Command("git", "-C", repo, "diff", "--name-status", "-z", "--find-renames", base, head)
	output, err := command.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("git diff failed: %s", strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("run git diff: %w", err)
	}

	files, err := parseNameStatus(output)
	if err != nil {
		return nil, fmt.Errorf("parse git diff output: %w", err)
	}
	return files, nil
}

func parseNameStatus(output []byte) ([]changedFile, error) {
	files := make([]changedFile, 0)
	fields := strings.Split(string(output), "\x00")
	for index := 0; index < len(fields)-1; {
		statusCode := fields[index]
		index++
		if statusCode == "" || index >= len(fields)-1 {
			return nil, errors.New("malformed name-status output")
		}

		status, renamed := normalizeStatus(statusCode)
		if status == "" {
			return nil, fmt.Errorf("unsupported Git status %q", statusCode)
		}
		if renamed {
			if index+1 >= len(fields)-1 {
				return nil, errors.New("malformed rename entry")
			}
			files = append(files, changedFile{Status: status, OldPath: fields[index], Path: fields[index+1]})
			index += 2
			continue
		}

		files = append(files, changedFile{Status: status, Path: fields[index]})
		index++
	}
	return files, nil
}

func normalizeStatus(status string) (string, bool) {
	switch status[0] {
	case 'A':
		return "added", false
	case 'M':
		return "modified", false
	case 'D':
		return "deleted", false
	case 'R':
		return "renamed", true
	default:
		return "", false
	}
}
