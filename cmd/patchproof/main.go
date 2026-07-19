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

	"go.opentelemetry.io/otel/attribute"
	oteltrace "go.opentelemetry.io/otel/trace"

	"patchproof/internal/evidence"
	"patchproof/internal/gitdiff"
	"patchproof/internal/impact"
	"patchproof/internal/policy"
	"patchproof/internal/runner"
	"patchproof/internal/runtimeobs"
	"patchproof/internal/sarif"
	"patchproof/internal/signing"
	"patchproof/internal/telemetry"
)

type changedFile = gitdiff.ChangedFile

type diffResult struct {
	Files []changedFile `json:"files"`
}

var runDockerVerification = runner.Run
var runObservedVerification = runtimeobs.Observe

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "patchproof:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("expected a command (available: diff, impact, run, verify, replay, sign, verify-signature, sarif, benchmark, dashboard, version)")
	}

	switch args[0] {
	case "version":
		return runVersionCommand(args[1:], stdout, stderr)
	case "diff":
		return runDiff(args[1:], stdout, stderr)
	case "impact":
		return runImpact(args[1:], stdout, stderr)
	case "run":
		return runVerification(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "replay":
		return runReplay(args[1:], stdout, stderr)
	case "sign":
		return runSign(args[1:], stdout, stderr)
	case "verify-signature":
		return runVerifySignature(args[1:], stdout, stderr)
	case "sarif":
		return runSarif(args[1:], stdout, stderr)
	case "benchmark":
		return runBenchmark(args[1:], stdout, stderr)
	case "dashboard":
		return runDashboard(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runSarif(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("sarif", flag.ContinueOnError)
	flags.SetOutput(stderr)
	evidencePath := flags.String("evidence", "", "path to a PatchProof evidence JSON file")
	outputPath := flags.String("output", "", "path to write the SARIF report")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if strings.TrimSpace(*evidencePath) == "" {
		return errors.New("--evidence is required")
	}
	if strings.TrimSpace(*outputPath) == "" {
		return errors.New("--output is required")
	}

	summary, err := sarif.Generate(sarif.GenerateConfig{
		EvidencePath: *evidencePath,
		OutputPath:   *outputPath,
	})
	if encodeErr := encodeIndentedJSON(stdout, summary); encodeErr != nil {
		return encodeErr
	}
	return err
}

func runSign(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("sign", flag.ContinueOnError)
	flags.SetOutput(stderr)
	evidencePath := flags.String("evidence", "", "path to the evidence JSON file to sign")
	bundlePath := flags.String("bundle", "", "path to write the Sigstore bundle")
	keyPath := flags.String("key", "", "path to a Cosign private key")
	keyless := flags.Bool("keyless", false, "use keyless signing")
	timeout := flags.Duration("timeout", 2*time.Minute, "timeout for Cosign")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}

	result, err := signing.Sign(context.Background(), signing.SignConfig{
		EvidencePath: *evidencePath,
		BundlePath:   *bundlePath,
		KeyPath:      *keyPath,
		Keyless:      *keyless,
		Timeout:      *timeout,
	})
	if encodeErr := encodeIndentedJSON(stdout, result); encodeErr != nil {
		return encodeErr
	}
	if err != nil {
		return err
	}
	if result.Status == signing.StatusSigned {
		return nil
	}
	return fmt.Errorf("signing failed with status %q", result.Status)
}

func runVerifySignature(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("verify-signature", flag.ContinueOnError)
	flags.SetOutput(stderr)
	evidencePath := flags.String("evidence", "", "path to the evidence JSON file to verify")
	bundlePath := flags.String("bundle", "", "path to the Sigstore bundle")
	keyPath := flags.String("key", "", "path to a Cosign public key")
	certificateIdentity := flags.String("certificate-identity", "", "expected certificate identity")
	certificateOIDCIssuer := flags.String("certificate-oidc-issuer", "", "expected OIDC issuer")
	timeout := flags.Duration("timeout", 2*time.Minute, "timeout for Cosign")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}

	result, err := signing.Verify(context.Background(), signing.VerifyConfig{
		EvidencePath:          *evidencePath,
		BundlePath:            *bundlePath,
		KeyPath:               *keyPath,
		CertificateIdentity:   *certificateIdentity,
		CertificateOIDCIssuer: *certificateOIDCIssuer,
		Timeout:               *timeout,
	})
	if encodeErr := encodeIndentedJSON(stdout, result); encodeErr != nil {
		return encodeErr
	}
	if err != nil {
		return err
	}
	if result.Status == signing.StatusValid {
		return nil
	}
	return fmt.Errorf("signature verification failed with status %q", result.Status)
}

func encodeIndentedJSON(stdout io.Writer, payload any) error {
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(payload)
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
	observeRuntime := registerRuntimeObservationFlag(flags)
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

	if *observeRuntime {
		observation, result, err := runObservedVerification(ctx, runtimeobs.Config{
			Repo:    *repo,
			Image:   *image,
			Command: *command,
			Timeout: *timeout,
		})
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if encodeErr := encoder.Encode(observedRunOutput{Result: result, RuntimeObservation: &observation}); encodeErr != nil {
			return encodeErr
		}
		if err != nil {
			return err
		}
		if result.Status == "passed" {
			return nil
		}
		return fmt.Errorf("verification failed with status %q", result.Status)
	}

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
	autoTestGo := flags.Bool("auto-test-go", false, "select Go test packages automatically")
	timeout := flags.Duration("timeout", 2*time.Minute, "timeout for the container command")
	output := flags.String("output", "", "path to write verification evidence JSON")
	policyPath := flags.String("policy", "", "optional path to a JSON policy file")
	historyDir := registerHistoryDirFlag(flags)
	observeRuntime := registerRuntimeObservationFlag(flags)
	otel := registerOtelFlags(flags)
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
		{name: "--output", value: *output},
	} {
		if strings.TrimSpace(pair.value) == "" {
			return fmt.Errorf("%s is required", pair.name)
		}
	}
	if *autoTestGo && strings.TrimSpace(*command) != "" {
		return errors.New("--command and --auto-test-go are mutually exclusive")
	}
	if !*autoTestGo && strings.TrimSpace(*command) == "" {
		return errors.New("--command is required")
	}
	if *timeout <= 0 {
		return errors.New("--timeout must be greater than zero")
	}
	telemetryConfig := otel.config()
	if err := telemetryConfig.Validate(); err != nil {
		return err
	}

	tel := telemetry.Start(context.Background(), telemetryConfig, stderr)
	rootCtx, rootSpan := tel.Tracer().Start(context.Background(), "patchproof.verify")
	rootSpan.SetAttributes(attribute.String("patchproof.repository", telemetry.SanitizeRepositoryIdentity(*repo)))
	telemetryFinalized := false
	defer func() {
		if !telemetryFinalized && retErr != nil {
			telemetry.RecordError(rootSpan, "verify workflow failed")
		}
		rootSpan.End()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), telemetryShutdownTimeout)
		defer shutdownCancel()
		if shutdownErr := tel.Shutdown(shutdownCtx); shutdownErr != nil {
			fmt.Fprintln(stderr, "patchproof: telemetry export warning: failed to export trace data")
		}
	}()

	if err := validateRepository(*repo); err != nil {
		return err
	}

	_, resolveSpan := tel.Tracer().Start(rootCtx, "git.resolve_revisions")
	if err := validateRevision(*repo, *base, "base"); err != nil {
		telemetry.RecordError(resolveSpan, "revision resolution failed")
		resolveSpan.End()
		return err
	}
	if err := validateRevision(*repo, *head, "head"); err != nil {
		telemetry.RecordError(resolveSpan, "revision resolution failed")
		resolveSpan.End()
		return err
	}

	resolvedBase, err := resolveRevision(*repo, *base)
	if err != nil {
		telemetry.RecordError(resolveSpan, "revision resolution failed")
		resolveSpan.End()
		return err
	}
	resolvedHead, err := resolveRevision(*repo, *head)
	if err != nil {
		telemetry.RecordError(resolveSpan, "revision resolution failed")
		resolveSpan.End()
		return err
	}
	resolveSpan.SetAttributes(attribute.String("git.base_commit", resolvedBase), attribute.String("git.head_commit", resolvedHead))
	resolveSpan.End()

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

	ctx, cancel := context.WithTimeout(rootCtx, *timeout)
	defer cancel()

	_, diffSpan := tel.Tracer().Start(ctx, "git.diff")
	files, err := gitChangedFiles(*repo, resolvedBase, resolvedHead)
	if err != nil {
		telemetry.RecordError(diffSpan, "git diff failed")
		diffSpan.End()
		return err
	}
	diffSpan.SetAttributes(attribute.Int("git.changed_file_count", len(files)))
	diffSpan.End()

	impactResult, cleanup, err := analyzeImpact(ctx, *repo, *base, *head, resolvedBase, resolvedHead, tel.Tracer())
	if err != nil {
		return err
	}
	defer func() {
		_, cleanupSpan := tel.Tracer().Start(rootCtx, "worktree.cleanup")
		if cleanupErr := cleanup(); cleanupErr != nil {
			cleanupSpan.AddEvent("cleanup failure")
			telemetry.RecordError(cleanupSpan, "worktree cleanup failed")
			if retErr == nil {
				retErr = cleanupErr
			}
		}
		cleanupSpan.End()
	}()

	selectedCommand := strings.TrimSpace(*command)
	mode := impact.ModeCommand
	if *autoTestGo {
		mode = impact.ModeAutoTestGo
		selectedCommand = impactResult.GeneratedTestCommand
	}

	verificationStarted := time.Now().UTC()
	_, dockerRunSpan := tel.Tracer().Start(ctx, "docker.run")
	observation := runtimeobs.Disabled()
	var result runner.Result
	var runnerErr error
	if *observeRuntime {
		observeCtx, observeSpan := tel.Tracer().Start(ctx, "runtime.observe")
		observation, result, runnerErr = runObservedVerification(observeCtx, runtimeobs.Config{
			Repo:    impactResult.WorktreePath,
			Image:   *image,
			Command: selectedCommand,
			Timeout: *timeout,
		})
		if observation.Status == runtimeobs.StatusObservationFailed {
			telemetry.RecordError(observeSpan, "runtime observation failed")
		}
		observeSpan.SetAttributes(runtimeObservationAttributes(observation)...)
		observeSpan.End()
	} else {
		result, runnerErr = runDockerVerification(ctx, runner.Config{
			Repo:    impactResult.WorktreePath,
			Image:   *image,
			Command: selectedCommand,
			Timeout: *timeout,
		})
	}
	verificationCompleted := time.Now().UTC()
	if result.TimedOut {
		dockerRunSpan.AddEvent("verification timeout")
	}
	if runnerErr != nil {
		telemetry.RecordError(dockerRunSpan, "docker run failed")
	}
	dockerRunSpan.SetAttributes(
		attribute.String("verification.status", result.Status),
		attribute.Int("verification.exit_code", result.ExitCode),
	)
	dockerRunSpan.End()

	provenance := evidence.Provenance{
		RequestedBaseRevision:  *base,
		RequestedHeadRevision:  *head,
		ResolvedBaseCommit:     resolvedBase,
		ResolvedHeadCommit:     resolvedHead,
		RequestedImage:         *image,
		ResolvedImageReference: *image,
	}
	_, resolveImageSpan := tel.Tracer().Start(ctx, "docker.resolve_image")
	if imageInfo, infoErr := inspectDockerImage(ctx, *image); infoErr == nil {
		provenance.ResolvedImageReference = imageInfo.Reference
		provenance.ImageID = imageInfo.ID
		provenance.ImageDigest = imageInfo.Digest
		provenance.DockerVersion = imageInfo.Version
		if imageInfo.Digest != "" {
			resolveImageSpan.SetAttributes(attribute.String("docker.image_digest", imageInfo.Digest))
		}
	} else {
		telemetry.RecordError(resolveImageSpan, "docker image resolution failed")
	}
	resolveImageSpan.End()

	var normalizedPolicy map[string]any
	policyHash := ""
	if policyConfig.SchemaVersion != "" {
		normalizedPolicy, err = policyConfig.Normalize()
		if err != nil {
			return err
		}
		policyHash = policy.HashNormalizedConfiguration(normalizedPolicy)
	}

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

	_, policySpan := tel.Tracer().Start(ctx, "policy.evaluate")
	policyResult, policyErr := policyConfig.Evaluate(changedFilePaths(files), verificationStatus)
	if policyErr != nil {
		telemetry.RecordError(policySpan, "policy evaluation failed")
		policySpan.End()
		return policyErr
	}
	for _, finding := range policyResult.Findings {
		policySpan.AddEvent(policyFindingEventName(finding.Severity), oteltrace.WithAttributes(
			attribute.String("policy.rule_id", finding.RuleID),
			attribute.String("policy.severity", finding.Severity),
		))
	}
	policySpan.SetAttributes(
		attribute.String("policy.status", policyResult.Status),
		attribute.Int("policy.warning_count", policyResult.WarningCount),
		attribute.Int("policy.error_count", policyResult.ErrorCount),
	)
	policySpan.End()

	report := evidence.NewVerificationReport(
		*repo,
		*base,
		*head,
		toEvidenceFiles(files),
		evidence.Verification{
			Image:       *image,
			Command:     selectedCommand,
			StartedAt:   verificationStartedAt.Format(time.RFC3339Nano),
			CompletedAt: verificationCompletedAt.Format(time.RFC3339Nano),
			Duration:    verificationCompletedAt.Sub(verificationStartedAt).String(),
			ExitCode:    result.ExitCode,
			Stdout:      result.Stdout,
			Stderr:      result.Stderr,
			TimedOut:    result.TimedOut,
			Status:      verificationStatus,
		},
		evidence.Policy{
			Status:       policyResult.Status,
			PolicyFile:   policyFile,
			EvaluatedAt:  policyResult.EvaluatedAt,
			WarningCount: policyResult.WarningCount,
			ErrorCount:   policyResult.ErrorCount,
			Findings:     toEvidencePolicyFindings(policyResult.Findings),
		},
		provenance,
		evidence.ReplayInputs{
			Command:                       selectedCommand,
			Mode:                          mode,
			Timeout:                       (*timeout).String(),
			ResolvedBaseCommit:            resolvedBase,
			ResolvedHeadCommit:            resolvedHead,
			ResolvedContainerImage:        provenance.ResolvedImageReference,
			NormalizedPolicyConfiguration: normalizedPolicy,
			NormalizedPolicyHash:          policyHash,
		},
		impactAnalysisForEvidence(mode, impactResult),
	)
	if result.Image != "" {
		report.Verification.Image = result.Image
	}
	if result.Command != "" {
		report.Verification.Command = result.Command
	}
	if policyResult.ErrorCount > 0 {
		report.Status = "policy_failed"
	}
	report.RuntimeObservation = toEvidenceRuntimeObservation(observation)

	rootSpan.SetAttributes(verifyReportAttributes(report)...)
	if report.Status == "passed" {
		telemetry.SetOK(rootSpan)
	} else {
		telemetry.RecordError(rootSpan, report.Status)
	}
	flushCtx, flushCancel := context.WithTimeout(context.Background(), telemetryShutdownTimeout)
	tel.Flush(flushCtx)
	flushCancel()
	report.Telemetry = toEvidenceTelemetry(tel.Evidence(rootSpan))
	telemetryFinalized = true

	_, writeSpan := tel.Tracer().Start(rootCtx, "evidence.write")
	if writeErr := evidence.WriteVerificationReport(*output, report); writeErr != nil {
		telemetry.RecordError(writeSpan, "evidence write failed")
		writeSpan.End()
		return fmt.Errorf("write evidence report: %w", writeErr)
	}
	writeSpan.End()

	if archiveErr := archiveEvidenceToHistory(*historyDir, *output, report.RunID); archiveErr != nil {
		return archiveErr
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

func runReplay(args []string, stdout, stderr io.Writer) (retErr error) {
	flags := flag.NewFlagSet("replay", flag.ContinueOnError)
	flags.SetOutput(stderr)
	repo := flags.String("repo", ".", "path to the Git repository")
	evidencePath := flags.String("evidence", "", "path to a previous verification evidence file")
	output := flags.String("output", "", "path to write replay evidence JSON")
	historyDir := registerHistoryDirFlag(flags)
	otel := registerOtelFlags(flags)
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
		{name: "--evidence", value: *evidencePath},
		{name: "--output", value: *output},
	} {
		if strings.TrimSpace(pair.value) == "" {
			return fmt.Errorf("%s is required", pair.name)
		}
	}
	telemetryConfig := otel.config()
	if err := telemetryConfig.Validate(); err != nil {
		return err
	}

	tel := telemetry.Start(context.Background(), telemetryConfig, stderr)
	rootCtx, rootSpan := tel.Tracer().Start(context.Background(), "patchproof.replay")
	rootSpan.SetAttributes(attribute.String("patchproof.repository", telemetry.SanitizeRepositoryIdentity(*repo)))
	telemetryFinalized := false
	defer func() {
		if !telemetryFinalized && retErr != nil {
			telemetry.RecordError(rootSpan, "replay workflow failed")
		}
		rootSpan.End()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), telemetryShutdownTimeout)
		defer shutdownCancel()
		if shutdownErr := tel.Shutdown(shutdownCtx); shutdownErr != nil {
			fmt.Fprintln(stderr, "patchproof: telemetry export warning: failed to export trace data")
		}
	}()

	if err := validateRepository(*repo); err != nil {
		return err
	}

	data, err := os.ReadFile(*evidencePath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("missing evidence file: %s", *evidencePath)
		}
		return fmt.Errorf("read evidence file: %w", err)
	}
	var report evidence.VerificationReport
	if err := json.Unmarshal(data, &report); err != nil {
		return fmt.Errorf("malformed JSON: %w", err)
	}
	if report.SchemaVersion != "1.3" && report.SchemaVersion != "1.4" && report.SchemaVersion != "1.5" && report.SchemaVersion != "1.6" {
		return fmt.Errorf("unsupported schema version %q", report.SchemaVersion)
	}
	if report.Provenance.ResolvedBaseCommit == "" || report.Provenance.ResolvedHeadCommit == "" {
		return errors.New("unavailable Git commit")
	}
	if report.ReplayInputs.Command == "" || report.ReplayInputs.Timeout == "" || report.ReplayInputs.ResolvedBaseCommit == "" || report.ReplayInputs.ResolvedHeadCommit == "" {
		return errors.New("missing replay inputs")
	}
	imageReference := strings.TrimSpace(report.ReplayInputs.ResolvedContainerImage)
	if imageReference == "" {
		imageReference = strings.TrimSpace(report.Provenance.ResolvedImageReference)
	}
	if imageReference == "" {
		imageReference = strings.TrimSpace(report.Provenance.RequestedImage)
	}
	if imageReference == "" {
		return errors.New("unavailable Docker image")
	}
	if _, err := time.ParseDuration(report.ReplayInputs.Timeout); err != nil {
		return fmt.Errorf("invalid timeout: %w", err)
	}

	resolvedBase := report.ReplayInputs.ResolvedBaseCommit
	if resolvedBase == "" {
		resolvedBase = report.Provenance.ResolvedBaseCommit
	}
	resolvedHead := report.ReplayInputs.ResolvedHeadCommit
	if resolvedHead == "" {
		resolvedHead = report.Provenance.ResolvedHeadCommit
	}
	if resolvedBase == "" || resolvedHead == "" {
		return errors.New("unavailable Git commit")
	}

	_, resolveSpan := tel.Tracer().Start(rootCtx, "git.resolve_revisions")
	if _, err := exec.CommandContext(context.Background(), "git", "-C", *repo, "rev-parse", "--verify", resolvedBase+"^{commit}").CombinedOutput(); err != nil {
		telemetry.RecordError(resolveSpan, "revision resolution failed")
		resolveSpan.End()
		return errors.New("unavailable Git commit")
	}
	if _, err := exec.CommandContext(context.Background(), "git", "-C", *repo, "rev-parse", "--verify", resolvedHead+"^{commit}").CombinedOutput(); err != nil {
		telemetry.RecordError(resolveSpan, "revision resolution failed")
		resolveSpan.End()
		return errors.New("unavailable Git commit")
	}
	resolveSpan.SetAttributes(attribute.String("git.base_commit", resolvedBase), attribute.String("git.head_commit", resolvedHead))
	resolveSpan.End()

	ctx, cancel := context.WithTimeout(rootCtx, parseDuration(report.ReplayInputs.Timeout))
	defer cancel()
	mode := strings.TrimSpace(report.ReplayInputs.Mode)
	if mode == "" {
		mode = impact.ModeCommand
	}
	selectedCommand := report.ReplayInputs.Command
	originalGeneratedCommand := strings.TrimSpace(report.ImpactAnalysis.GeneratedTestCommand)
	worktreePath := ""
	var cleanup func() error
	if mode == impact.ModeAutoTestGo {
		analysis, cleanupFn, err := analyzeImpact(ctx, *repo, report.BaseRevision, report.HeadRevision, resolvedBase, resolvedHead, tel.Tracer())
		if err != nil {
			return err
		}
		cleanup = cleanupFn
		worktreePath = analysis.WorktreePath
		selectedCommand = analysis.GeneratedTestCommand
	} else {
		_, worktreeSpan := tel.Tracer().Start(ctx, "worktree.create")
		var err error
		worktreePath, cleanup, err = createDetachedWorktree(ctx, *repo, resolvedHead)
		if err != nil {
			telemetry.RecordError(worktreeSpan, "worktree creation failed")
			worktreeSpan.End()
			return err
		}
		worktreeSpan.End()
	}
	defer func() {
		_, cleanupSpan := tel.Tracer().Start(rootCtx, "worktree.cleanup")
		if cleanup != nil {
			if cleanupErr := cleanup(); cleanupErr != nil {
				cleanupSpan.AddEvent("cleanup failure")
				telemetry.RecordError(cleanupSpan, "worktree cleanup failed")
				_ = cleanupErr
			}
		}
		cleanupSpan.End()
	}()

	var policyConfig policy.Config
	if report.ReplayInputs.NormalizedPolicyConfiguration != nil {
		cfg, err := policy.ConfigFromNormalized(report.ReplayInputs.NormalizedPolicyConfiguration)
		if err != nil {
			return err
		}
		policyConfig = cfg
	}
	if policyConfig.SchemaVersion != "" {
		if _, err := policyConfig.Normalize(); err != nil {
			return err
		}
	}

	_, diffSpan := tel.Tracer().Start(ctx, "git.diff")
	files, err := gitChangedFiles(*repo, resolvedBase, resolvedHead)
	if err != nil {
		telemetry.RecordError(diffSpan, "git diff failed")
		diffSpan.End()
		return err
	}
	diffSpan.SetAttributes(attribute.Int("git.changed_file_count", len(files)))
	diffSpan.End()

	_, dockerRunSpan := tel.Tracer().Start(ctx, "docker.run")
	observeRuntime := report.RuntimeObservation.Enabled
	replayObservation := runtimeobs.Disabled()
	var result runner.Result
	var runnerErr error
	if observeRuntime {
		observeCtx, observeSpan := tel.Tracer().Start(ctx, "runtime.observe")
		replayObservation, result, runnerErr = runObservedVerification(observeCtx, runtimeobs.Config{
			Repo:    worktreePath,
			Image:   imageReference,
			Command: selectedCommand,
			Timeout: parseDuration(report.ReplayInputs.Timeout),
		})
		if replayObservation.Status == runtimeobs.StatusObservationFailed {
			telemetry.RecordError(observeSpan, "runtime observation failed")
		}
		observeSpan.SetAttributes(runtimeObservationAttributes(replayObservation)...)
		observeSpan.End()
	} else {
		result, runnerErr = runDockerVerification(ctx, runner.Config{
			Repo:    worktreePath,
			Image:   imageReference,
			Command: selectedCommand,
			Timeout: parseDuration(report.ReplayInputs.Timeout),
		})
	}
	if result.TimedOut {
		dockerRunSpan.AddEvent("verification timeout")
	}
	if runnerErr != nil {
		telemetry.RecordError(dockerRunSpan, "docker run failed")
	}
	dockerRunSpan.SetAttributes(
		attribute.String("verification.status", result.Status),
		attribute.Int("verification.exit_code", result.ExitCode),
	)
	dockerRunSpan.End()

	verificationStatus := result.Status
	if verificationStatus == "" {
		verificationStatus = "runner_error"
	}

	_, policySpan := tel.Tracer().Start(ctx, "policy.evaluate")
	policyResult, policyErr := policyConfig.Evaluate(changedFilePaths(files), verificationStatus)
	if policyErr != nil {
		telemetry.RecordError(policySpan, "policy evaluation failed")
		policySpan.End()
		return policyErr
	}
	for _, finding := range policyResult.Findings {
		policySpan.AddEvent(policyFindingEventName(finding.Severity), oteltrace.WithAttributes(
			attribute.String("policy.rule_id", finding.RuleID),
			attribute.String("policy.severity", finding.Severity),
		))
	}
	policySpan.SetAttributes(
		attribute.String("policy.status", policyResult.Status),
		attribute.Int("policy.warning_count", policyResult.WarningCount),
		attribute.Int("policy.error_count", policyResult.ErrorCount),
	)
	policySpan.End()

	requiredRuntimeObservationMatch := true
	if observeRuntime {
		requiredRuntimeObservationMatch = runtimeobs.Compare(fromEvidenceRuntimeObservation(report.RuntimeObservation), replayObservation).Matched()
	}

	replayStarted := time.Now().UTC()
	replayCompleted := time.Now().UTC()
	comparison := evidence.ReplayComparison{
		VerificationStatus:   verificationStatus == report.Verification.Status,
		VerificationExitCode: result.ExitCode == report.Verification.ExitCode,
		PolicyStatus:         policyResult.Status == report.Policy.Status,
		OverallStatus:        (policyResult.ErrorCount == 0 && verificationStatus == "passed" && report.Policy.ErrorCount == 0 && report.Status == "passed") || (policyResult.ErrorCount > 0 && verificationStatus != "passed" && report.Policy.ErrorCount > 0 && report.Status == "policy_failed"),
		RuntimeObservation:   requiredRuntimeObservationMatch,
	}
	status := "matched"
	if !comparison.VerificationStatus || !comparison.VerificationExitCode || !comparison.PolicyStatus || !comparison.OverallStatus || !comparison.RuntimeObservation {
		status = "mismatched"
	}
	if mode == impact.ModeAutoTestGo && originalGeneratedCommand != "" && originalGeneratedCommand != selectedCommand {
		status = "mismatched"
	}
	if runnerErr != nil {
		status = "replay_failed"
	}
	if report.Verification.Status == "" {
		status = "replay_failed"
	}

	replayReport := evidence.ReplayReport{
		SchemaVersion:              "1.6",
		RunID:                      evidence.NewRunID(),
		ReplayOfRunID:              report.RunID,
		CreatedAt:                  replayStarted.Format(time.RFC3339Nano),
		CompletedAt:                replayCompleted.Format(time.RFC3339Nano),
		Duration:                   replayCompleted.Sub(replayStarted).String(),
		OriginalResolvedBaseCommit: resolvedBase,
		OriginalResolvedHeadCommit: resolvedHead,
		OriginalImageIdentity:      report.Provenance.ResolvedImageReference,
		ReplayImageIdentity:        imageReference,
		Verification: evidence.Verification{
			Image:       imageReference,
			Command:     selectedCommand,
			StartedAt:   replayStarted.Format(time.RFC3339Nano),
			CompletedAt: replayCompleted.Format(time.RFC3339Nano),
			Duration:    replayCompleted.Sub(replayStarted).String(),
			ExitCode:    result.ExitCode,
			Stdout:      result.Stdout,
			Stderr:      result.Stderr,
			TimedOut:    result.TimedOut,
			Status:      verificationStatus,
		},
		Policy: evidence.Policy{
			Status:       policyResult.Status,
			EvaluatedAt:  policyResult.EvaluatedAt,
			WarningCount: policyResult.WarningCount,
			ErrorCount:   policyResult.ErrorCount,
			Findings:     toEvidencePolicyFindings(policyResult.Findings),
		},
		Status:       status,
		Comparison:   comparison,
		Repository:   *repo,
		BaseRevision: resolvedBase,
		HeadRevision: resolvedHead,
	}
	replayReport.RuntimeObservation = toEvidenceRuntimeObservation(replayObservation)

	rootSpan.SetAttributes(replayReportAttributes(replayReport)...)
	if status == "matched" {
		telemetry.SetOK(rootSpan)
	} else {
		telemetry.RecordError(rootSpan, status)
	}
	flushCtx, flushCancel := context.WithTimeout(context.Background(), telemetryShutdownTimeout)
	tel.Flush(flushCtx)
	flushCancel()
	replayReport.Telemetry = toEvidenceTelemetry(tel.Evidence(rootSpan))
	telemetryFinalized = true

	_, writeSpan := tel.Tracer().Start(rootCtx, "evidence.write")
	if err := writeReplayReport(*output, replayReport); err != nil {
		telemetry.RecordError(writeSpan, "evidence write failed")
		writeSpan.End()
		return fmt.Errorf("write evidence report: %w", err)
	}
	writeSpan.End()

	if archiveErr := archiveEvidenceToHistory(*historyDir, *output, replayReport.RunID); archiveErr != nil {
		return archiveErr
	}

	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(replayReport); err != nil {
		return err
	}
	if status == "matched" {
		return nil
	}
	if status == "replay_failed" {
		return errors.New("replay failed")
	}
	return fmt.Errorf("replay mismatch")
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

func resolveRevision(repo, revision string) (string, error) {
	command := exec.CommandContext(context.Background(), "git", "-C", repo, "rev-parse", "--verify", revision+"^{commit}")
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("revision %q does not exist", revision)
	}
	commit := strings.TrimSpace(string(output))
	if commit == "" {
		return "", fmt.Errorf("revision %q does not exist", revision)
	}
	return commit, nil
}

func parseDuration(value string) time.Duration {
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0
	}
	return duration
}

type dockerImageInfo struct {
	Reference string
	ID        string
	Digest    string
	Version   string
}

func inspectDockerImage(ctx context.Context, image string) (dockerImageInfo, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return dockerImageInfo{}, fmt.Errorf("docker is not available: %w", err)
	}
	versionOut, err := exec.CommandContext(ctx, "docker", "version", "--format", "{{.Server.Version}}").CombinedOutput()
	if err != nil {
		return dockerImageInfo{}, fmt.Errorf("docker version: %w", err)
	}
	imageInspectArgs := []string{"image", "inspect", image}
	imageOut, err := exec.CommandContext(ctx, "docker", imageInspectArgs...).CombinedOutput()
	if err != nil {
		return dockerImageInfo{}, fmt.Errorf("docker inspect: %w", err)
	}
	var payload []map[string]any
	if err := json.Unmarshal(imageOut, &payload); err != nil {
		return dockerImageInfo{}, fmt.Errorf("parse docker inspect: %w", err)
	}
	if len(payload) == 0 {
		return dockerImageInfo{}, errors.New("docker inspect returned no image data")
	}
	info := dockerImageInfo{Reference: image, Version: strings.TrimSpace(string(versionOut))}
	if id, ok := payload[0]["Id"].(string); ok {
		info.ID = id
	}
	if repoDigests, ok := payload[0]["RepoDigests"].([]any); ok && len(repoDigests) > 0 {
		if digest, ok := repoDigests[0].(string); ok && strings.TrimSpace(digest) != "" {
			info.Reference = digest
			info.Digest = digest
		}
	}
	if info.Digest == "" {
		if rootFS, ok := payload[0]["RootFS"].(map[string]any); ok {
			if typeVal, ok := rootFS["Type"].(string); ok && typeVal == "layers" {
				if diffIDs, ok := rootFS["Layers"].([]any); ok && len(diffIDs) > 0 {
					info.Digest = fmt.Sprintf("sha256:%s", strings.TrimPrefix(info.ID, "sha256:"))
				}
			}
		}
	}
	if info.Digest == "" && info.ID != "" {
		info.Digest = info.ID
	}
	return info, nil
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

func writeReplayReport(path string, report evidence.ReplayReport) error {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return fmt.Errorf("output path is a directory: %s", path)
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("stat output path: %w", err)
	}

	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	tempFile, err := os.CreateTemp(dir, "replay-*.json")
	if err != nil {
		return fmt.Errorf("create temporary evidence file: %w", err)
	}
	tempPath := tempFile.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()

	encoder := json.NewEncoder(tempFile)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("write evidence report: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temporary evidence file: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace evidence file: %w", err)
	}
	return nil
}
