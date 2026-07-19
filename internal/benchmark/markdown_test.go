package benchmark

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleReport() Report {
	return Report{
		SchemaVersion: ReportSchemaVersion,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339Nano),
		Metrics: Metrics{
			TotalScenarios:            2,
			PassedExpectations:        1,
			FailedExpectations:        1,
			SafeScenarioCount:         1,
			UnsafeScenarioCount:       1,
			TruePositives:             0,
			TrueNegatives:             1,
			FalsePositives:            0,
			FalseNegatives:            1,
			UnsafeChangeDetectionRate: 0,
			SafeChangePassRate:        1,
		},
		ScenarioResults: []ScenarioResult{
			{ID: "safe-one", Description: "A safe scenario.", Category: CategorySafe, Classification: ClassificationTrueNegative, ExpectationMatched: true, DurationSeconds: 1.234},
			{ID: "unsafe-one", Description: "An unsafe scenario.", Category: CategoryUnsafe, Classification: ClassificationFalseNegative, ExpectationMatched: false, Mismatches: []string{"overall_status: expected \"policy_failed\", got \"passed\""}, DurationSeconds: 2.5},
		},
	}
}

func TestBuildMarkdownReportContainsRequiredSections(t *testing.T) {
	md := BuildMarkdownReport(sampleReport())
	required := []string{
		"# PatchProof Benchmark Report",
		"## Executive summary",
		"## Metrics",
		"## Scenario results",
		"## False positives",
		"## False negatives",
		"## Performance summary",
		"## Methodology",
		"## Limitations",
		"## Reproduction command",
	}
	for _, section := range required {
		if !strings.Contains(md, section) {
			t.Fatalf("Markdown report is missing required section %q", section)
		}
	}
}

func TestBuildMarkdownReportDisclaimsAccuracy(t *testing.T) {
	md := BuildMarkdownReport(sampleReport())
	if strings.Contains(strings.ToLower(md), "model accuracy") {
		t.Fatal("Markdown report must never describe the metrics as \"model accuracy\"")
	}
	if !strings.Contains(md, "not a measure of general-purpose model or tool accuracy") {
		t.Fatal("Markdown report must explicitly disclaim that metrics are not general-purpose accuracy")
	}
}

func TestBuildMarkdownReportListsFalseNegativeScenario(t *testing.T) {
	md := BuildMarkdownReport(sampleReport())
	if !strings.Contains(md, "unsafe-one") {
		t.Fatal("Markdown report should list the false-negative scenario by id")
	}
}

func TestWriteMarkdownReportIsAtomicAndCleansUpTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.md")

	if err := writeMarkdownReport(path, sampleReport()); err != nil {
		t.Fatalf("writeMarkdownReport returned an unexpected error: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("report file was not created: %v", err)
	}

	leftovers, err := filepath.Glob(filepath.Join(dir, "benchmark-report-*.md"))
	if err != nil {
		t.Fatalf("glob temp dir: %v", err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("leftover temporary report files: %v", leftovers)
	}
}
