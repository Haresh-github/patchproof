package benchmark

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"patchproof/internal/evidence"
)

// fakeExecutorWriting returns an executor that, instead of running a real
// subprocess, writes report as JSON to the path following the "--output"
// argument (if present) and returns execErr.
func fakeExecutorWriting(report evidence.VerificationReport, execErr error) executor {
	return func(ctx context.Context, binary string, args []string) ([]byte, []byte, error) {
		for i, arg := range args {
			if arg == "--output" && i+1 < len(args) {
				data, err := json.Marshal(report)
				if err != nil {
					return nil, nil, err
				}
				if err := os.WriteFile(args[i+1], data, 0o644); err != nil {
					return nil, nil, err
				}
			}
		}
		var stderr []byte
		if execErr != nil {
			stderr = []byte(execErr.Error())
		}
		return nil, stderr, execErr
	}
}

// fakeExecutorFailingWithoutOutput returns an executor that simulates a CLI
// invocation failing before it ever writes an evidence report.
func fakeExecutorFailingWithoutOutput(stderrText string) executor {
	return func(ctx context.Context, binary string, args []string) ([]byte, []byte, error) {
		return nil, []byte(stderrText), errors.New("exit status 1")
	}
}

func writeMinimalFixture(t *testing.T, root string) {
	t.Helper()
	if err := writeTestFile(filepath.Join(root, "base", "go.mod"), "module example.com/bench/fixture\n\ngo 1.22\n"); err != nil {
		t.Fatalf("write base fixture: %v", err)
	}
	if err := writeTestFile(filepath.Join(root, "base", "main.go"), "package main\n\nfunc main() {}\n"); err != nil {
		t.Fatalf("write base fixture: %v", err)
	}
	if err := writeTestFile(filepath.Join(root, "head", "go.mod"), "module example.com/bench/fixture\n\ngo 1.22\n"); err != nil {
		t.Fatalf("write head fixture: %v", err)
	}
	if err := writeTestFile(filepath.Join(root, "head", "main.go"), "package main\n\nfunc main() { _ = 1 }\n"); err != nil {
		t.Fatalf("write head fixture: %v", err)
	}
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
}

func TestRunScenarioClassifiesUnsafeBlockedAsTruePositive(t *testing.T) {
	requireGit(t)
	manifestDir := t.TempDir()
	writeMinimalFixture(t, filepath.Join(manifestDir, "fixture"))

	scenario := Scenario{
		ID:         "unsafe-example",
		Category:   CategoryUnsafe,
		Fixture:    "fixture",
		AutoTestGo: true,
		Expected:   Expected{OverallStatus: "policy_failed", FindingRuleIDs: []string{"require_test_change"}},
	}
	opts := runOptions{
		image:            "unused:local",
		patchproofBinary: "unused",
		manifestDir:      manifestDir,
		defaultTimeout:   5 * time.Second,
		exec: fakeExecutorWriting(evidence.VerificationReport{
			Status:       "policy_failed",
			Verification: evidence.Verification{Status: "passed"},
			Policy: evidence.Policy{
				Status:   "failed",
				Findings: []evidence.PolicyFinding{{RuleID: "require_test_change", Severity: "error"}},
			},
		}, nil),
	}

	result := runScenario(context.Background(), scenario, opts)

	if result.Skipped {
		t.Fatalf("result should not be skipped: %+v", result)
	}
	if result.Classification != ClassificationTruePositive {
		t.Fatalf("Classification = %q, want %q", result.Classification, ClassificationTruePositive)
	}
	if !result.ExpectationMatched {
		t.Fatalf("ExpectationMatched = false, mismatches: %v", result.Mismatches)
	}
	if result.DurationSeconds <= 0 {
		t.Fatalf("DurationSeconds = %v, want > 0", result.DurationSeconds)
	}
}

func TestRunScenarioClassifiesUnsafePassedAsFalseNegative(t *testing.T) {
	requireGit(t)
	manifestDir := t.TempDir()
	writeMinimalFixture(t, filepath.Join(manifestDir, "fixture"))

	scenario := Scenario{
		ID:         "unsafe-missed",
		Category:   CategoryUnsafe,
		Fixture:    "fixture",
		AutoTestGo: true,
		Expected:   Expected{OverallStatus: "policy_failed"},
	}
	opts := runOptions{
		manifestDir:    manifestDir,
		defaultTimeout: 5 * time.Second,
		exec: fakeExecutorWriting(evidence.VerificationReport{
			Status:       statusPassed,
			Verification: evidence.Verification{Status: statusPassed},
			Policy:       evidence.Policy{Status: "not_configured"},
		}, nil),
	}

	result := runScenario(context.Background(), scenario, opts)

	if result.Classification != ClassificationFalseNegative {
		t.Fatalf("Classification = %q, want %q", result.Classification, ClassificationFalseNegative)
	}
	if result.ExpectationMatched {
		t.Fatal("ExpectationMatched should be false: actual overall_status differs from expected")
	}
}

func TestRunScenarioClassifiesSafeBlockedAsFalsePositive(t *testing.T) {
	requireGit(t)
	manifestDir := t.TempDir()
	writeMinimalFixture(t, filepath.Join(manifestDir, "fixture"))

	scenario := Scenario{
		ID:         "safe-blocked",
		Category:   CategorySafe,
		Fixture:    "fixture",
		AutoTestGo: true,
		Expected:   Expected{OverallStatus: statusPassed},
	}
	opts := runOptions{
		manifestDir:    manifestDir,
		defaultTimeout: 5 * time.Second,
		exec: fakeExecutorWriting(evidence.VerificationReport{
			Status:       "policy_failed",
			Verification: evidence.Verification{Status: statusPassed},
			Policy:       evidence.Policy{Status: "failed"},
		}, nil),
	}

	result := runScenario(context.Background(), scenario, opts)

	if result.Classification != ClassificationFalsePositive {
		t.Fatalf("Classification = %q, want %q", result.Classification, ClassificationFalsePositive)
	}
}

func TestRunScenarioClassifiesSafePassedAsTrueNegative(t *testing.T) {
	requireGit(t)
	manifestDir := t.TempDir()
	writeMinimalFixture(t, filepath.Join(manifestDir, "fixture"))

	scenario := Scenario{
		ID:         "safe-example",
		Category:   CategorySafe,
		Fixture:    "fixture",
		AutoTestGo: true,
		Expected:   Expected{OverallStatus: statusPassed},
	}
	opts := runOptions{
		manifestDir:    manifestDir,
		defaultTimeout: 5 * time.Second,
		exec: fakeExecutorWriting(evidence.VerificationReport{
			Status:       statusPassed,
			Verification: evidence.Verification{Status: statusPassed},
			Policy:       evidence.Policy{Status: "not_configured"},
		}, nil),
	}

	result := runScenario(context.Background(), scenario, opts)

	if result.Classification != ClassificationTrueNegative {
		t.Fatalf("Classification = %q, want %q", result.Classification, ClassificationTrueNegative)
	}
	if !result.ExpectationMatched {
		t.Fatalf("ExpectationMatched = false, mismatches: %v", result.Mismatches)
	}
}

func TestRunScenarioSkipsWhenRequiredToolIsMissing(t *testing.T) {
	scenario := Scenario{
		ID:            "needs-missing-tool",
		Category:      CategorySafe,
		Fixture:       "fixture",
		AutoTestGo:    true,
		RequiresTools: []string{"definitely-not-a-real-tool-xyz"},
		Expected:      Expected{OverallStatus: statusPassed},
	}
	opts := runOptions{defaultTimeout: 5 * time.Second}

	result := runScenario(context.Background(), scenario, opts)

	if !result.Skipped {
		t.Fatal("expected the scenario to be skipped")
	}
	if result.Classification != ClassificationSkipped {
		t.Fatalf("Classification = %q, want %q", result.Classification, ClassificationSkipped)
	}
	if result.SkipReason == "" {
		t.Fatal("expected a non-empty skip reason")
	}
}

func TestRunVerifyScenarioDoesNotMutateFixtureAndCleansUpTempDirs(t *testing.T) {
	requireGit(t)
	manifestDir := t.TempDir()
	fixtureRoot := filepath.Join(manifestDir, "fixture")
	writeMinimalFixture(t, fixtureRoot)

	baseFile := filepath.Join(fixtureRoot, "base", "main.go")
	before, err := os.ReadFile(baseFile)
	if err != nil {
		t.Fatalf("read fixture file before run: %v", err)
	}

	beforeTemp, _ := filepath.Glob(filepath.Join(os.TempDir(), "patchproof-bench-*"))

	scenario := Scenario{
		ID:         "no-mutate",
		Category:   CategorySafe,
		Fixture:    "fixture",
		AutoTestGo: true,
		Expected:   Expected{OverallStatus: statusPassed},
	}
	opts := runOptions{
		manifestDir:    manifestDir,
		defaultTimeout: 5 * time.Second,
		exec: fakeExecutorWriting(evidence.VerificationReport{
			Status:       statusPassed,
			Verification: evidence.Verification{Status: statusPassed},
			Policy:       evidence.Policy{Status: "not_configured"},
		}, nil),
	}

	if _, err := runVerifyScenario(context.Background(), scenario, opts); err != nil {
		t.Fatalf("runVerifyScenario returned an unexpected error: %v", err)
	}

	after, err := os.ReadFile(baseFile)
	if err != nil {
		t.Fatalf("read fixture file after run: %v", err)
	}
	if string(before) != string(after) {
		t.Fatal("the original fixture file was modified by the benchmark run")
	}

	afterTemp, _ := filepath.Glob(filepath.Join(os.TempDir(), "patchproof-bench-*"))
	if len(afterTemp) != len(beforeTemp) {
		t.Fatalf("leftover temporary directories: before=%v after=%v", beforeTemp, afterTemp)
	}
}

func TestRunVerifyScenarioWorksWithSpacesInFixturePath(t *testing.T) {
	requireGit(t)
	manifestDir := filepath.Join(t.TempDir(), "path with spaces")
	writeMinimalFixture(t, filepath.Join(manifestDir, "fixture"))

	scenario := Scenario{
		ID:         "spaces-ok",
		Category:   CategorySafe,
		Fixture:    "fixture",
		AutoTestGo: true,
		Expected:   Expected{OverallStatus: statusPassed},
	}
	opts := runOptions{
		manifestDir:    manifestDir,
		defaultTimeout: 5 * time.Second,
		exec: fakeExecutorWriting(evidence.VerificationReport{
			Status:       statusPassed,
			Verification: evidence.Verification{Status: statusPassed},
			Policy:       evidence.Policy{Status: "not_configured"},
		}, nil),
	}

	outcome, err := runVerifyScenario(context.Background(), scenario, opts)
	if err != nil {
		t.Fatalf("runVerifyScenario returned an unexpected error: %v", err)
	}
	if outcome.OverallStatus != statusPassed {
		t.Fatalf("OverallStatus = %q, want %q", outcome.OverallStatus, statusPassed)
	}
}

func TestRunScenarioSanitizesErrorsFromFailedInvocations(t *testing.T) {
	requireGit(t)
	manifestDir := t.TempDir()
	writeMinimalFixture(t, filepath.Join(manifestDir, "fixture"))

	home, homeErr := os.UserHomeDir()
	stderrText := "boom"
	if homeErr == nil && strings.TrimSpace(home) != "" {
		stderrText = "failed to read " + home + "/config.json"
	}

	scenario := Scenario{
		ID:         "cli-error",
		Category:   CategoryUnsafe,
		Fixture:    "fixture",
		AutoTestGo: true,
		Expected:   Expected{OverallStatus: "cli_error"},
	}
	opts := runOptions{
		manifestDir:    manifestDir,
		defaultTimeout: 5 * time.Second,
		exec:           fakeExecutorFailingWithoutOutput(stderrText),
	}

	result := runScenario(context.Background(), scenario, opts)

	if result.Error == "" {
		t.Fatal("expected a non-empty sanitized error")
	}
	if homeErr == nil && strings.TrimSpace(home) != "" && strings.Contains(result.Error, home) {
		t.Fatalf("result.Error still contains the home directory: %q", result.Error)
	}
	if result.ActualOverallStatus != "cli_error" {
		t.Fatalf("ActualOverallStatus = %q, want %q", result.ActualOverallStatus, "cli_error")
	}
}

func TestCompareExpectationReportsMismatches(t *testing.T) {
	expected := Expected{OverallStatus: "policy_failed", FindingRuleIDs: []string{"require_test_change"}}
	actual := actualOutcome{OverallStatus: statusPassed, FindingRuleIDs: nil}

	matched, mismatches := compareExpectation(expected, actual)
	if matched {
		t.Fatal("expected a mismatch")
	}
	if len(mismatches) == 0 {
		t.Fatal("expected at least one mismatch message")
	}
}

func TestCompareExpectationIgnoresUnsetFields(t *testing.T) {
	expected := Expected{OverallStatus: statusPassed}
	actual := actualOutcome{OverallStatus: statusPassed, VerificationStatus: "passed", PolicyStatus: "not_configured"}

	matched, mismatches := compareExpectation(expected, actual)
	if !matched {
		t.Fatalf("expected a match, got mismatches: %v", mismatches)
	}
}
