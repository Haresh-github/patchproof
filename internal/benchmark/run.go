package benchmark

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"patchproof/internal/evidence"
)

// DefaultScenarioTimeout is the per-scenario timeout applied when a
// scenario (and the CLI) does not specify one.
const DefaultScenarioTimeout = 2 * time.Minute

// ReportSchemaVersion identifies the shape of the JSON report produced by
// Run.
const ReportSchemaVersion = "1.0"

// Config configures a full benchmark run.
type Config struct {
	ManifestPath string
	Image        string
	OutputPath   string
	ReportPath   string
	Timeout      time.Duration
	// PatchproofBinary overrides the path to the patchproof executable
	// invoked for each scenario. When empty (the normal case for the CLI),
	// it defaults to the currently running executable via os.Executable().
	// Tests use this to point at a binary built specifically for testing.
	PatchproofBinary string
}

// ScenarioResult records the outcome of a single benchmark scenario.
type ScenarioResult struct {
	ID                             string   `json:"id"`
	Description                    string   `json:"description"`
	Category                       string   `json:"category"`
	Classification                 string   `json:"classification"`
	ExpectationMatched             bool     `json:"expectation_matched"`
	Mismatches                     []string `json:"mismatches,omitempty"`
	Skipped                        bool     `json:"skipped"`
	SkipReason                     string   `json:"skip_reason,omitempty"`
	DurationSeconds                float64  `json:"duration_seconds"`
	ActualOverallStatus            string   `json:"actual_overall_status,omitempty"`
	ActualVerificationStatus       string   `json:"actual_verification_status,omitempty"`
	ActualPolicyStatus             string   `json:"actual_policy_status,omitempty"`
	ActualRuntimeObservationStatus string   `json:"actual_runtime_observation_status,omitempty"`
	ActualFullTestFallback         bool     `json:"actual_full_test_fallback,omitempty"`
	ActualFindingRuleIDs           []string `json:"actual_finding_rule_ids,omitempty"`
	Error                          string   `json:"error,omitempty"`
}

// Report is the complete JSON benchmark report.
type Report struct {
	SchemaVersion string `json:"schema_version"`
	GeneratedAt   string `json:"generated_at"`
	Metrics
	ScenarioResults []ScenarioResult `json:"scenario_results"`
}

// actualOutcome captures the observable subset of a scenario's real result
// that expectations are compared against.
type actualOutcome struct {
	OverallStatus            string
	VerificationStatus       string
	PolicyStatus             string
	RuntimeObservationStatus string
	FullTestFallback         bool
	FindingRuleIDs           []string
}

// executor invokes the patchproof binary (or, for key generation, an
// external tool) as a subprocess. It is a variable so tests can substitute
// a fake implementation without requiring Docker or Cosign.
type executor func(ctx context.Context, binary string, args []string) (stdout, stderr []byte, err error)

func defaultExecutor(ctx context.Context, binary string, args []string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// runOptions carries the resolved, run-wide configuration passed to each
// scenario runner.
type runOptions struct {
	image            string
	patchproofBinary string
	manifestDir      string
	defaultTimeout   time.Duration
	exec             executor
}

// Run loads the manifest at cfg.ManifestPath, runs every scenario it
// defines, writes a JSON report to cfg.OutputPath and a Markdown report to
// cfg.ReportPath, and returns the report. It returns a non-nil error when
// one or more (non-skipped) scenarios did not match their expected outcome,
// even though the reports are still written.
func Run(ctx context.Context, cfg Config) (Report, error) {
	manifest, err := LoadManifest(cfg.ManifestPath)
	if err != nil {
		return Report{}, err
	}

	binary := cfg.PatchproofBinary
	if binary == "" {
		resolved, err := os.Executable()
		if err != nil {
			return Report{}, fmt.Errorf("resolve patchproof binary: %w", err)
		}
		binary = resolved
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultScenarioTimeout
	}

	opts := runOptions{
		image:            cfg.Image,
		patchproofBinary: binary,
		manifestDir:      filepath.Dir(cfg.ManifestPath),
		defaultTimeout:   timeout,
		exec:             defaultExecutor,
	}

	report := buildReport(runScenarios(ctx, manifest.Scenarios, opts))

	if err := writeJSONReport(cfg.OutputPath, report); err != nil {
		return report, err
	}
	if err := writeMarkdownReport(cfg.ReportPath, report); err != nil {
		return report, err
	}
	if report.FailedExpectations > 0 {
		return report, fmt.Errorf("benchmark completed with %d failed expectation(s) out of %d scenario(s)", report.FailedExpectations, report.TotalScenarios)
	}
	return report, nil
}

// runScenarios runs every scenario in manifest order, which keeps report
// ordering deterministic across runs of the same manifest.
func runScenarios(ctx context.Context, scenarios []Scenario, opts runOptions) []ScenarioResult {
	results := make([]ScenarioResult, 0, len(scenarios))
	for _, scenario := range scenarios {
		results = append(results, runScenario(ctx, scenario, opts))
	}
	return results
}

func buildReport(results []ScenarioResult) Report {
	return Report{
		SchemaVersion:   ReportSchemaVersion,
		GeneratedAt:     time.Now().UTC().Format(time.RFC3339Nano),
		Metrics:         ComputeMetrics(results),
		ScenarioResults: results,
	}
}

func runScenario(ctx context.Context, scenario Scenario, opts runOptions) ScenarioResult {
	start := time.Now()
	result := ScenarioResult{
		ID:          scenario.ID,
		Description: scenario.Description,
		Category:    scenario.Category,
	}

	if missing := missingTools(scenario.RequiresTools); len(missing) > 0 {
		result.Skipped = true
		result.Classification = ClassificationSkipped
		result.SkipReason = fmt.Sprintf("required tool(s) unavailable, scenario skipped: %s", strings.Join(missing, ", "))
		result.DurationSeconds = time.Since(start).Seconds()
		return result
	}

	var actual actualOutcome
	var runErr error
	if scenario.effectiveKind() == KindSigningTamper {
		actual, runErr = runSigningTamperScenario(ctx, scenario, opts)
	} else {
		actual, runErr = runVerifyScenario(ctx, scenario, opts)
	}

	result.DurationSeconds = time.Since(start).Seconds()
	result.ActualOverallStatus = actual.OverallStatus
	result.ActualVerificationStatus = actual.VerificationStatus
	result.ActualPolicyStatus = actual.PolicyStatus
	result.ActualRuntimeObservationStatus = actual.RuntimeObservationStatus
	result.ActualFullTestFallback = actual.FullTestFallback
	result.ActualFindingRuleIDs = actual.FindingRuleIDs
	if runErr != nil {
		result.Error = SanitizeError(runErr)
	}

	blocked := actual.OverallStatus != statusPassed
	result.Classification = classify(scenario.Category, blocked)
	result.ExpectationMatched, result.Mismatches = compareExpectation(scenario.Expected, actual)
	return result
}

func missingTools(tools []string) []string {
	missing := make([]string, 0, len(tools))
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	return missing
}

func compareExpectation(expected Expected, actual actualOutcome) (bool, []string) {
	var mismatches []string
	if expected.OverallStatus != "" && expected.OverallStatus != actual.OverallStatus {
		mismatches = append(mismatches, fmt.Sprintf("overall_status: expected %q, got %q", expected.OverallStatus, actual.OverallStatus))
	}
	if expected.VerificationStatus != "" && expected.VerificationStatus != actual.VerificationStatus {
		mismatches = append(mismatches, fmt.Sprintf("verification_status: expected %q, got %q", expected.VerificationStatus, actual.VerificationStatus))
	}
	if expected.PolicyStatus != "" && expected.PolicyStatus != actual.PolicyStatus {
		mismatches = append(mismatches, fmt.Sprintf("policy_status: expected %q, got %q", expected.PolicyStatus, actual.PolicyStatus))
	}
	if expected.RuntimeObservationStatus != "" && expected.RuntimeObservationStatus != actual.RuntimeObservationStatus {
		mismatches = append(mismatches, fmt.Sprintf("runtime_observation_status: expected %q, got %q", expected.RuntimeObservationStatus, actual.RuntimeObservationStatus))
	}
	if expected.FullTestFallbackExpected != actual.FullTestFallback {
		mismatches = append(mismatches, fmt.Sprintf("full_test_fallback: expected %v, got %v", expected.FullTestFallbackExpected, actual.FullTestFallback))
	}
	wantFindings := sortedCopy(expected.FindingRuleIDs)
	gotFindings := sortedCopy(actual.FindingRuleIDs)
	if !equalStringSlices(wantFindings, gotFindings) {
		mismatches = append(mismatches, fmt.Sprintf("finding_rule_ids: expected %v, got %v", wantFindings, gotFindings))
	}
	return len(mismatches) == 0, mismatches
}

func sortedCopy(values []string) []string {
	copied := append([]string(nil), values...)
	sort.Strings(copied)
	return copied
}

func equalStringSlices(a, b []string) bool {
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

func findingRuleIDs(findings []evidence.PolicyFinding) []string {
	ids := make([]string, 0, len(findings))
	for _, finding := range findings {
		ids = append(ids, finding.RuleID)
	}
	sort.Strings(ids)
	return ids
}

func firstLine(text string) string {
	text = strings.TrimSpace(text)
	if index := strings.IndexByte(text, '\n'); index >= 0 {
		text = text[:index]
	}
	return text
}

const statusPassed = "passed"

// benchBaseRevision and benchHeadRevision name the Git tags applied to a
// scenario's "base" and "head" fixture commits. They deliberately avoid the
// literal names "base" and "head": on case-insensitive filesystems (the
// macOS default), a tag literally named "head" is ambiguous with the
// special HEAD ref, which makes `git rev-parse` and `git diff` print an
// "ambiguous" warning to stderr alongside their normal output.
const (
	benchBaseRevision = "patchproof-bench-base"
	benchHeadRevision = "patchproof-bench-head"
)

// scenarioTimeout resolves the per-scenario timeout: the scenario's own
// override when set, otherwise the run-wide default.
func scenarioTimeout(scenario Scenario, opts runOptions) time.Duration {
	if strings.TrimSpace(scenario.Timeout) == "" {
		return opts.defaultTimeout
	}
	parsed, err := time.ParseDuration(scenario.Timeout)
	if err != nil {
		return opts.defaultTimeout
	}
	return parsed
}

// runVerifyScenario prepares a temporary Git repository from the scenario's
// "base" and "head" fixture directories, invokes the existing "verify"
// workflow as a subprocess, and reports its actual outcome. The original
// fixture directories are never opened for writing, and every temporary
// file is removed before this function returns.
func runVerifyScenario(ctx context.Context, scenario Scenario, opts runOptions) (actualOutcome, error) {
	tempDir, err := os.MkdirTemp("", "patchproof-bench-")
	if err != nil {
		return actualOutcome{}, fmt.Errorf("create temporary scenario directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	repoDir := filepath.Join(tempDir, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		return actualOutcome{}, fmt.Errorf("create temporary repository directory: %w", err)
	}

	fixtureDir := filepath.Join(opts.manifestDir, scenario.Fixture)
	baseDir := filepath.Join(fixtureDir, "base")
	headDir := filepath.Join(fixtureDir, "head")

	if err := copyDirTree(baseDir, repoDir); err != nil {
		return actualOutcome{}, fmt.Errorf("prepare base fixture: %w", err)
	}
	if err := gitCommitTag(ctx, repoDir, benchBaseRevision, true); err != nil {
		return actualOutcome{}, err
	}
	if err := replaceDirTree(repoDir, headDir); err != nil {
		return actualOutcome{}, fmt.Errorf("prepare head fixture: %w", err)
	}
	if err := gitCommitTag(ctx, repoDir, benchHeadRevision, false); err != nil {
		return actualOutcome{}, err
	}

	timeout := scenarioTimeout(scenario, opts)
	outputPath := filepath.Join(tempDir, "evidence.json")

	args := []string{
		"verify",
		"--repo", repoDir,
		"--base", benchBaseRevision,
		"--head", benchHeadRevision,
		"--image", opts.image,
		"--timeout", timeout.String(),
		"--output", outputPath,
	}
	if scenario.AutoTestGo {
		args = append(args, "--auto-test-go")
	} else {
		command := strings.TrimSpace(scenario.Command)
		if command == "" {
			command = "go test ./..."
		}
		args = append(args, "--command", command)
	}
	if strings.TrimSpace(scenario.Policy) != "" {
		args = append(args, "--policy", filepath.Join(opts.manifestDir, scenario.Policy))
	}
	if scenario.ObserveRuntime {
		args = append(args, "--observe-runtime")
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout+30*time.Second)
	defer cancel()

	_, stderr, runErr := opts.exec(runCtx, opts.patchproofBinary, args)

	data, readErr := os.ReadFile(outputPath)
	if readErr != nil {
		outcome := actualOutcome{OverallStatus: "cli_error", VerificationStatus: "not_run", PolicyStatus: "not_run"}
		if runErr != nil {
			return outcome, fmt.Errorf("verify invocation failed: %s", firstLine(string(stderr)))
		}
		return outcome, fmt.Errorf("verify did not produce an evidence report")
	}

	var report evidence.VerificationReport
	if err := json.Unmarshal(data, &report); err != nil {
		return actualOutcome{OverallStatus: "cli_error"}, fmt.Errorf("parse evidence report: %w", err)
	}

	return actualOutcome{
		OverallStatus:            report.Status,
		VerificationStatus:       report.Verification.Status,
		PolicyStatus:             report.Policy.Status,
		RuntimeObservationStatus: report.RuntimeObservation.Status,
		FullTestFallback:         report.ImpactAnalysis.FallbackToAllPackages,
		FindingRuleIDs:           findingRuleIDs(report.Policy.Findings),
	}, nil
}

// runGit runs a Git subcommand against repoDir using a local, throwaway
// committer identity so scenario execution never depends on (or mutates)
// the invoking user's global Git configuration.
func runGit(ctx context.Context, repoDir string, args ...string) error {
	fullArgs := append([]string{
		"-C", repoDir,
		"-c", "user.email=bench@example.invalid",
		"-c", "user.name=PatchProof Benchmark",
		"-c", "commit.gpgsign=false",
	}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, firstLine(stderr.String()))
	}
	return nil
}

// gitCommitTag stages every file in repoDir, commits it, and tags the
// commit with tag. When initRepo is true, it first initializes a new Git
// repository.
func gitCommitTag(ctx context.Context, repoDir, tag string, initRepo bool) error {
	if initRepo {
		if err := runGit(ctx, repoDir, "init", "-q"); err != nil {
			return err
		}
	}
	if err := runGit(ctx, repoDir, "add", "-A"); err != nil {
		return err
	}
	if err := runGit(ctx, repoDir, "commit", "-q", "--allow-empty", "-m", tag); err != nil {
		return err
	}
	return runGit(ctx, repoDir, "tag", tag)
}

// runSigningTamperScenario signs a static evidence fixture with an
// ephemeral, throwaway Cosign key pair, tampers with the signed evidence
// file, and confirms that signature verification correctly rejects it.
func runSigningTamperScenario(ctx context.Context, scenario Scenario, opts runOptions) (actualOutcome, error) {
	tempDir, err := os.MkdirTemp("", "patchproof-bench-sign-")
	if err != nil {
		return actualOutcome{}, fmt.Errorf("create temporary scenario directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	fixtureDir := filepath.Join(opts.manifestDir, scenario.Fixture)
	evidencePath := filepath.Join(tempDir, "evidence.json")
	if err := copyFile(filepath.Join(fixtureDir, "evidence.json"), evidencePath); err != nil {
		return actualOutcome{}, fmt.Errorf("prepare evidence fixture: %w", err)
	}

	timeout := scenarioTimeout(scenario, opts)
	keyPrefix := filepath.Join(tempDir, "cosign")

	// The throwaway key pair uses an empty passphrase. Cosign reads
	// COSIGN_PASSWORD from the environment for both key generation and,
	// via the "sign" subcommand this function shells out to below,
	// signing itself; without it, Cosign would otherwise prompt
	// interactively for a password that is never supplied.
	priorPassword, hadPriorPassword := os.LookupEnv("COSIGN_PASSWORD")
	if err := os.Setenv("COSIGN_PASSWORD", ""); err != nil {
		return actualOutcome{}, fmt.Errorf("set COSIGN_PASSWORD: %w", err)
	}
	defer func() {
		if hadPriorPassword {
			os.Setenv("COSIGN_PASSWORD", priorPassword)
		} else {
			os.Unsetenv("COSIGN_PASSWORD")
		}
	}()

	keyGenCmd := exec.CommandContext(ctx, "cosign", "generate-key-pair", "--output-key-prefix", keyPrefix)
	keyGenCmd.Env = os.Environ()
	var keyGenStderr bytes.Buffer
	keyGenCmd.Stderr = &keyGenStderr
	if err := keyGenCmd.Run(); err != nil {
		return actualOutcome{}, fmt.Errorf("generate throwaway signing key: %s", firstLine(keyGenStderr.String()))
	}

	bundlePath := filepath.Join(tempDir, "bundle.json")
	signArgs := []string{
		"sign",
		"--evidence", evidencePath,
		"--bundle", bundlePath,
		"--key", keyPrefix + ".key",
		"--timeout", timeout.String(),
	}
	if _, stderr, err := opts.exec(ctx, opts.patchproofBinary, signArgs); err != nil {
		return actualOutcome{OverallStatus: "cli_error"}, fmt.Errorf("sign evidence fixture: %s", firstLine(string(stderr)))
	}

	if err := tamperEvidenceFile(evidencePath); err != nil {
		return actualOutcome{}, fmt.Errorf("tamper evidence fixture: %w", err)
	}

	verifyArgs := []string{
		"verify-signature",
		"--evidence", evidencePath,
		"--bundle", bundlePath,
		"--key", keyPrefix + ".pub",
		"--timeout", timeout.String(),
	}
	_, _, verifyErr := opts.exec(ctx, opts.patchproofBinary, verifyArgs)
	if verifyErr == nil {
		return actualOutcome{OverallStatus: statusPassed}, fmt.Errorf("tampered evidence unexpectedly passed signature verification")
	}
	return actualOutcome{OverallStatus: "invalid"}, nil
}

func tamperEvidenceFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return err
	}
	payload["status"] = "tampered"
	tampered, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, tampered, 0o644)
}
