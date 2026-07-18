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
	"path/filepath"
	"strings"
	"time"

	"patchproof/internal/evidence"
	"patchproof/internal/gitdiff"
	"patchproof/internal/policy"
	"patchproof/internal/runner"
)

type changedFile = gitdiff.ChangedFile

type diffResult struct {
	Files []changedFile `json:"files"`
}

var runDockerVerification = runner.Run

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "patchproof:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("expected a command (available: diff, run, verify)")
	}

	switch args[0] {
	case "diff":
		return runDiff(args[1:], stdout, stderr)
	case "run":
		return runVerification(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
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

func runVerify(args []string, stdout, stderr io.Writer) (retErr error) {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	repo := flags.String("repo", ".", "path to the Git repository")
	base := flags.String("base", "", "base Git revision")
	head := flags.String("head", "", "head Git revision")
	image := flags.String("image", "", "Docker image to run")
	command := flags.String("command", "", "command to run inside the container")
	timeout := flags.Duration("timeout", 2*time.Minute, "timeout for the container command")
	output := flags.String("output", "", "path to write verification evidence JSON")
	policyPath := flags.String("policy", "", "optional path to a JSON policy file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	for _, pair := range []struct {
		name  string
		value string
	}{
		{name: "--repo", value: *repo},
		{name: "--base", value: *base},
		{name: "--head", value: *head},
		{name: "--image", value: *image},
		{name: "--command", value: *command},
		{name: "--output", value: *output},
	} {
		if strings.TrimSpace(pair.value) == "" {
			return fmt.Errorf("%s is required", pair.name)
		}
	}
	if *timeout <= 0 {
		return errors.New("--timeout must be greater than zero")
	}

	if err := validateRepository(*repo); err != nil {
		return err
	}
	if err := validateRevision(*repo, *base, "base"); err != nil {
		return err
	}
	if err := validateRevision(*repo, *head, "head"); err != nil {
		return err
	}

	var policyConfig policy.Config
	var policyFile string
	if strings.TrimSpace(*policyPath) != "" {
		loadedPolicy, err := policy.LoadFile(*policyPath)
		if err != nil {
			return err
		}
		policyConfig = loadedPolicy
		policyFile = *policyPath
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	files, err := gitChangedFiles(*repo, *base, *head)
	if err != nil {
		return err
	}

	worktreePath, cleanup, err := createDetachedWorktree(ctx, *repo, *head)
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := cleanup(); cleanupErr != nil && retErr == nil {
			retErr = cleanupErr
		}
	}()

	verificationStarted := time.Now().UTC()
	result, runnerErr := runDockerVerification(ctx, runner.Config{
		Repo:    worktreePath,
		Image:   *image,
		Command: *command,
		Timeout: *timeout,
	})
	verificationCompleted := time.Now().UTC()

	verificationStatus := result.Status
	if verificationStatus == "" {
		verificationStatus = "runner_error"
	}
	verificationStartedAt := verificationStarted
	if !result.StartedAt.IsZero() {
		verificationStartedAt = result.StartedAt.UTC()
	}
	verificationCompletedAt := verificationCompleted
	if !result.CompletedAt.IsZero() {
		verificationCompletedAt = result.CompletedAt.UTC()
	}

	policyResult, policyErr := policyConfig.Evaluate(changedFilePaths(files), verificationStatus)
	if policyErr != nil {
		return policyErr
	}

	report := evidence.VerificationReport{
		SchemaVersion: "1.2",
		RunID:         evidence.NewRunID(),
		CreatedAt:     verificationStartedAt.Format(time.RFC3339Nano),
		CompletedAt:   verificationCompletedAt.Format(time.RFC3339Nano),
		Duration:      verificationCompletedAt.Sub(verificationStartedAt).String(),
		Status:        verificationStatus,
		Repository:    *repo,
		BaseRevision:  *base,
		HeadRevision:  *head,
		ChangedFiles:  toEvidenceFiles(files),
		Verification: evidence.Verification{
			Image:       *image,
			Command:     *command,
			StartedAt:   verificationStartedAt.Format(time.RFC3339Nano),
			CompletedAt: verificationCompletedAt.Format(time.RFC3339Nano),
			Duration:    verificationCompletedAt.Sub(verificationStartedAt).String(),
			ExitCode:    result.ExitCode,
			Stdout:      result.Stdout,
			Stderr:      result.Stderr,
			TimedOut:    result.TimedOut,
			Status:      verificationStatus,
		},
	}
	if result.Image != "" {
		report.Verification.Image = result.Image
	}
	if result.Command != "" {
		report.Verification.Command = result.Command
	}
	if policyResult.ErrorCount > 0 {
		report.Status = "policy_failed"
	}
	report.Policy = evidence.Policy{
		Status:       policyResult.Status,
		PolicyFile:   policyFile,
		EvaluatedAt:  policyResult.EvaluatedAt,
		WarningCount: policyResult.WarningCount,
		ErrorCount:   policyResult.ErrorCount,
		Findings:     toEvidencePolicyFindings(policyResult.Findings),
	}

	if writeErr := evidence.WriteVerificationReport(*output, report); writeErr != nil {
		return fmt.Errorf("write evidence report: %w", writeErr)
	}

	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return err
	}

	if runnerErr != nil {
		return fmt.Errorf("verification runner error: %w", runnerErr)
	}
	if policyResult.ErrorCount > 0 {
		return fmt.Errorf("verification policy failed")
	}
	if result.Status == "passed" {
		return nil
	}
	return fmt.Errorf("verification failed with status %q", result.Status)
}

func validateRepository(repo string) error {
	if strings.TrimSpace(repo) == "" {
		return errors.New("--repo is required")
	}
	if info, err := os.Stat(repo); err != nil {
		return fmt.Errorf("repository path %q does not exist: %w", repo, err)
	} else if !info.IsDir() {
		return fmt.Errorf("repository path %q is not a directory", repo)
	}
	command := exec.CommandContext(context.Background(), "git", "-C", repo, "rev-parse", "--is-inside-work-tree")
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("repository %q is not a Git repository: %w", repo, err)
	}
	if strings.TrimSpace(string(output)) != "true" {
		return fmt.Errorf("repository %q is not a Git repository", repo)
	}
	return nil
}

func validateRevision(repo, revision, label string) error {
	command := exec.CommandContext(context.Background(), "git", "-C", repo, "rev-parse", "--verify", revision+"^{commit}")
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s revision %q does not exist", label, revision)
	}
	if strings.TrimSpace(string(output)) == "" {
		return fmt.Errorf("%s revision %q does not exist", label, revision)
	}
	return nil
}

func createDetachedWorktree(ctx context.Context, repo, head string) (string, func() error, error) {
	tempDir, err := os.MkdirTemp("", "patchproof-worktree-*")
	if err != nil {
		return "", nil, fmt.Errorf("create temporary directory: %w", err)
	}
	worktreePath := filepath.Join(tempDir, "worktree")
	addCmd := exec.CommandContext(ctx, "git", "-C", repo, "worktree", "add", "--detach", worktreePath, head)
	if output, err := addCmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(tempDir)
		return "", nil, fmt.Errorf("create detached worktree: %w: %s", err, strings.TrimSpace(string(output)))
	}
	cleanup := func() error {
		removeCmd := exec.CommandContext(context.Background(), "git", "-C", repo, "worktree", "remove", "--force", worktreePath)
		if err := removeCmd.Run(); err != nil {
			return fmt.Errorf("remove detached worktree: %w", err)
		}
		if err := os.RemoveAll(tempDir); err != nil {
			return fmt.Errorf("remove temporary worktree directory: %w", err)
		}
		return nil
	}
	return worktreePath, cleanup, nil
}

func gitChangedFiles(repo, base, head string) ([]changedFile, error) {
	files, err := gitdiff.ChangedFiles(repo, base, head)
	if err != nil {
		return nil, err
	}
	result := make([]changedFile, 0, len(files))
	for _, file := range files {
		result = append(result, changedFile{Status: file.Status, Path: file.Path, OldPath: file.OldPath})
	}
	return result, nil
}

func changedFilePaths(files []changedFile) []string {
	paths := make([]string, 0, len(files)*2)
	for _, file := range files {
		paths = append(paths, file.Path)
		if file.OldPath != "" {
			paths = append(paths, file.OldPath)
		}
	}
	return paths
}

func toEvidenceFiles(files []changedFile) []evidence.ChangedFile {
	converted := make([]evidence.ChangedFile, 0, len(files))
	for _, file := range files {
		converted = append(converted, evidence.ChangedFile{Status: file.Status, Path: file.Path, OldPath: file.OldPath})
	}
	return converted
}

func toEvidencePolicyFindings(findings []policy.Finding) []evidence.PolicyFinding {
	converted := make([]evidence.PolicyFinding, 0, len(findings))
	for _, finding := range findings {
		converted = append(converted, evidence.PolicyFinding{RuleID: finding.RuleID, Severity: finding.Severity, Message: finding.Message, AffectedFiles: finding.AffectedFiles})
	}
	return converted
}
