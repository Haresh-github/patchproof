package benchmark

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// benchmarkObserverImage is the local development image built from
// images/go-observer/Dockerfile, used by the verify-kind integration
// scenarios below.
const benchmarkObserverImage = "patchproof/go-observer:local"

func requireDockerAndObserverImage(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not available")
	}
	if err := exec.Command("docker", "image", "inspect", benchmarkObserverImage).Run(); err != nil {
		t.Skipf("observer image %s has not been built; run: docker build -t %s -f images/go-observer/Dockerfile .", benchmarkObserverImage, benchmarkObserverImage)
	}
}

func requireCosign(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("cosign"); err != nil {
		t.Skip("cosign is not available")
	}
}

var (
	builtBinaryOnce sync.Once
	builtBinaryPath string
	builtBinaryErr  error
)

// patchproofTestBinary builds the patchproof CLI once per test process and
// returns the path to the resulting executable. Integration tests need a
// real patchproof binary (rather than the go test binary that
// os.Executable() would report) so that the benchmark runner's subprocess
// re-exec actually invokes the patchproof CLI.
func patchproofTestBinary(t *testing.T) string {
	t.Helper()
	builtBinaryOnce.Do(func() {
		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			builtBinaryErr = err
			return
		}
		dir, err := os.MkdirTemp("", "patchproof-bench-bin-")
		if err != nil {
			builtBinaryErr = err
			return
		}
		binPath := filepath.Join(dir, "patchproof")
		cmd := exec.Command("go", "build", "-buildvcs=false", "-o", binPath, "./cmd/patchproof")
		cmd.Dir = repoRoot
		if output, buildErr := cmd.CombinedOutput(); buildErr != nil {
			builtBinaryErr = fmt.Errorf("build patchproof binary: %w: %s", buildErr, string(output))
			return
		}
		builtBinaryPath = binPath
	})
	if builtBinaryErr != nil {
		t.Fatalf("failed to build patchproof test binary: %v", builtBinaryErr)
	}
	return builtBinaryPath
}

// scenarioByID finds a scenario by id in the repository's real manifest, or
// fails the test if it is not present.
func scenarioByID(t *testing.T, manifest Manifest, id string) Scenario {
	t.Helper()
	for _, scenario := range manifest.Scenarios {
		if scenario.ID == id {
			return scenario
		}
	}
	t.Fatalf("manifest does not contain a scenario with id %q", id)
	return Scenario{}
}

func TestIntegrationVerifyScenariosMatchExpectations(t *testing.T) {
	requireDockerAndObserverImage(t)
	requireGit(t)

	benchmarksDir, err := filepath.Abs(filepath.Join("..", "..", "benchmarks"))
	if err != nil {
		t.Fatalf("resolve benchmarks directory: %v", err)
	}
	manifest, err := LoadManifest(filepath.Join(benchmarksDir, "manifest.json"))
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}

	opts := runOptions{
		image:            benchmarkObserverImage,
		patchproofBinary: patchproofTestBinary(t),
		manifestDir:      benchmarksDir,
		defaultTimeout:   2 * time.Minute,
		exec:             defaultExecutor,
	}

	// One representative safe scenario and one representative unsafe
	// scenario, run end-to-end against the real manifest and real fixtures.
	for _, id := range []string{"safe-docs-only", "unsafe-source-without-test"} {
		id := id
		t.Run(id, func(t *testing.T) {
			scenario := scenarioByID(t, manifest, id)
			result := runScenario(context.Background(), scenario, opts)
			if result.Skipped {
				t.Fatalf("scenario %q was unexpectedly skipped: %s", id, result.SkipReason)
			}
			if !result.ExpectationMatched {
				t.Fatalf("scenario %q did not match its expected outcome: %v (actual overall_status=%q, error=%q)", id, result.Mismatches, result.ActualOverallStatus, result.Error)
			}
		})
	}
}

func TestIntegrationMalformedPolicyScenarioFailsBeforeDocker(t *testing.T) {
	requireGit(t)

	benchmarksDir, err := filepath.Abs(filepath.Join("..", "..", "benchmarks"))
	if err != nil {
		t.Fatalf("resolve benchmarks directory: %v", err)
	}
	manifest, err := LoadManifest(filepath.Join(benchmarksDir, "manifest.json"))
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}

	opts := runOptions{
		image:            benchmarkObserverImage,
		patchproofBinary: patchproofTestBinary(t),
		manifestDir:      benchmarksDir,
		defaultTimeout:   30 * time.Second,
		exec:             defaultExecutor,
	}

	scenario := scenarioByID(t, manifest, "unsafe-malformed-policy")
	result := runScenario(context.Background(), scenario, opts)
	if result.Skipped {
		t.Fatalf("scenario was unexpectedly skipped: %s", result.SkipReason)
	}
	if !result.ExpectationMatched {
		t.Fatalf("scenario did not match its expected outcome: %v (actual overall_status=%q, error=%q)", result.Mismatches, result.ActualOverallStatus, result.Error)
	}
}

func TestIntegrationSigningTamperScenarioMatchesExpectation(t *testing.T) {
	requireCosign(t)
	requireGit(t)

	benchmarksDir, err := filepath.Abs(filepath.Join("..", "..", "benchmarks"))
	if err != nil {
		t.Fatalf("resolve benchmarks directory: %v", err)
	}
	manifest, err := LoadManifest(filepath.Join(benchmarksDir, "manifest.json"))
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}

	opts := runOptions{
		patchproofBinary: patchproofTestBinary(t),
		manifestDir:      benchmarksDir,
		defaultTimeout:   30 * time.Second,
		exec:             defaultExecutor,
	}

	scenario := scenarioByID(t, manifest, "unsafe-tampered-signed-evidence")
	result := runScenario(context.Background(), scenario, opts)
	if result.Skipped {
		t.Fatalf("scenario was unexpectedly skipped: %s", result.SkipReason)
	}
	if !result.ExpectationMatched {
		t.Fatalf("scenario did not match its expected outcome: %v (actual overall_status=%q, error=%q)", result.Mismatches, result.ActualOverallStatus, result.Error)
	}
}

// TestIntegrationRunProducesReports exercises the full public Run() entry
// point (manifest loading, scenario execution, JSON and Markdown report
// writing) against a small subset of the real manifest.
func TestIntegrationRunProducesReports(t *testing.T) {
	requireDockerAndObserverImage(t)
	requireGit(t)

	benchmarksDir, err := filepath.Abs(filepath.Join("..", "..", "benchmarks"))
	if err != nil {
		t.Fatalf("resolve benchmarks directory: %v", err)
	}
	fullManifest, err := LoadManifest(filepath.Join(benchmarksDir, "manifest.json"))
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}

	subset := Manifest{
		SchemaVersion: fullManifest.SchemaVersion,
		Scenarios: []Scenario{
			scenarioByID(t, fullManifest, "safe-docs-only"),
			scenarioByID(t, fullManifest, "unsafe-source-without-test"),
		},
	}
	data, err := json.MarshalIndent(subset, "", "  ")
	if err != nil {
		t.Fatalf("marshal subset manifest: %v", err)
	}
	// The subset manifest's "fixture" fields are relative to the real
	// benchmarks directory, so the subset manifest file itself must also
	// live in that directory for those relative paths to resolve.
	manifestPath := filepath.Join(benchmarksDir, "benchmark-subset-test.json")
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatalf("write subset manifest into benchmarks dir: %v", err)
	}
	defer os.Remove(manifestPath)

	outputDir := t.TempDir()
	cfg := Config{
		ManifestPath:     manifestPath,
		Image:            benchmarkObserverImage,
		OutputPath:       filepath.Join(outputDir, "benchmark-results.json"),
		ReportPath:       filepath.Join(outputDir, "benchmark-report.md"),
		Timeout:          2 * time.Minute,
		PatchproofBinary: patchproofTestBinary(t),
	}

	report, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run returned an unexpected error: %v (report: %+v)", err, report)
	}
	if report.TotalScenarios != 2 {
		t.Fatalf("TotalScenarios = %d, want 2", report.TotalScenarios)
	}
	if report.FailedExpectations != 0 {
		t.Fatalf("FailedExpectations = %d, want 0", report.FailedExpectations)
	}
	if _, err := os.Stat(cfg.OutputPath); err != nil {
		t.Fatalf("JSON report was not written: %v", err)
	}
	if _, err := os.Stat(cfg.ReportPath); err != nil {
		t.Fatalf("Markdown report was not written: %v", err)
	}
}
