package benchmark

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func writeMarkdownReport(path string, report Report) error {
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create report directory: %w", err)
	}
	tempFile, err := os.CreateTemp(dir, "benchmark-report-*.md")
	if err != nil {
		return fmt.Errorf("create temporary report file: %w", err)
	}
	tempPath := tempFile.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()

	if _, err := tempFile.WriteString(BuildMarkdownReport(report)); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("write markdown report: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temporary report file: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace markdown report: %w", err)
	}
	return nil
}

// BuildMarkdownReport renders report as a Markdown document containing an
// executive summary, a metrics table, a per-scenario results table, false
// positive/negative listings, a performance summary, methodology,
// limitations, and the exact command used to reproduce the run.
func BuildMarkdownReport(report Report) string {
	m := report.Metrics
	var b strings.Builder

	b.WriteString("# PatchProof Benchmark Report\n\n")
	fmt.Fprintf(&b, "Generated at: %s\n\n", report.GeneratedAt)

	b.WriteString("## Executive summary\n\n")
	fmt.Fprintf(&b, "This report summarizes %d benchmark scenario(s): %d matched their expected outcome, %d did not, and %d were skipped (for example, because Docker or another required tool was unavailable in this environment). The metrics below describe how reliably this specific, hand-authored fixture suite was classified by PatchProof. They are not a measure of general-purpose model or tool accuracy against real-world changes.\n\n", m.TotalScenarios, m.PassedExpectations, m.FailedExpectations, m.SkippedScenarios)

	b.WriteString("## Metrics\n\n")
	b.WriteString("| Metric | Value |\n| --- | --- |\n")
	for _, row := range metricsRows(m) {
		fmt.Fprintf(&b, "| %s | %s |\n", row[0], row[1])
	}
	b.WriteString("\n")

	b.WriteString("## Scenario results\n\n")
	b.WriteString("| ID | Category | Classification | Expectation matched | Duration (s) | Overall status |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	for _, result := range report.ScenarioResults {
		status := result.ActualOverallStatus
		classification := result.Classification
		if result.Skipped {
			status = "skipped"
			classification = ClassificationSkipped
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %v | %.3f | %s |\n", result.ID, result.Category, classification, result.ExpectationMatched, result.DurationSeconds, status)
	}
	b.WriteString("\n")

	b.WriteString("## False positives\n\n")
	writeScenarioList(&b, filterByClassification(report.ScenarioResults, ClassificationFalsePositive))

	b.WriteString("## False negatives\n\n")
	writeScenarioList(&b, filterByClassification(report.ScenarioResults, ClassificationFalseNegative))

	b.WriteString("## Performance summary\n\n")
	fmt.Fprintf(&b, "Median scenario duration: %.3fs. p95 scenario duration: %.3fs. Durations include fixture preparation (copying the fixture, initializing Git history), subprocess execution of the existing PatchProof workflow, and evidence parsing for each scenario; they depend on host and container performance and are not directly comparable across machines.\n\n", m.MedianDurationSeconds, m.P95DurationSeconds)

	b.WriteString("## Methodology\n\n")
	b.WriteString("Each scenario copies a self-contained fixture repository into a new temporary directory, initializes Git history (a `base` commit and, for most scenarios, a subsequent `head` commit), and runs the existing `patchproof verify` workflow (or, for the signed-evidence tampering scenario, the existing `sign` and `verify-signature` workflows) as a subprocess against that temporary repository using the requested container image. The resulting evidence is compared against the expectations declared in the benchmark manifest. The original fixture files are never opened for writing, and every temporary file and directory is removed after each scenario runs, whether it passes, fails, or errors. Scenarios continue running independently after an earlier scenario fails.\n\n")

	b.WriteString("## Limitations\n\n")
	b.WriteString("- This benchmark exercises a small, hand-authored set of fixtures. It is not a statistically representative sample of real-world changes and should not be treated as one.\n")
	b.WriteString("- Scenarios that require Docker or Cosign are skipped, not scored as failures, when those tools are unavailable in the current environment. A report generated in such an environment covers fewer scenarios than a full run.\n")
	b.WriteString("- The detection rate, pass rate, and false-positive rate above describe this fixture suite only. They are not a measure of general-purpose model or tool accuracy against real-world changes.\n")
	b.WriteString("- Timing figures depend on host and container performance (including image pull and Go build cache state) and are not directly comparable across different machines or runs.\n\n")

	b.WriteString("## Reproduction command\n\n")
	b.WriteString("```sh\ngo run ./cmd/patchproof benchmark \\\n  --manifest benchmarks/manifest.json \\\n  --image patchproof/go-observer:local \\\n  --output benchmark-results.json \\\n  --report benchmark-report.md\n```\n")

	return b.String()
}

func metricsRows(m Metrics) [][2]string {
	return [][2]string{
		{"Total scenarios", fmt.Sprintf("%d", m.TotalScenarios)},
		{"Passed expectations", fmt.Sprintf("%d", m.PassedExpectations)},
		{"Failed expectations", fmt.Sprintf("%d", m.FailedExpectations)},
		{"Skipped scenarios", fmt.Sprintf("%d", m.SkippedScenarios)},
		{"Safe scenario count", fmt.Sprintf("%d", m.SafeScenarioCount)},
		{"Unsafe scenario count", fmt.Sprintf("%d", m.UnsafeScenarioCount)},
		{"True positives", fmt.Sprintf("%d", m.TruePositives)},
		{"True negatives", fmt.Sprintf("%d", m.TrueNegatives)},
		{"False positives", fmt.Sprintf("%d", m.FalsePositives)},
		{"False negatives", fmt.Sprintf("%d", m.FalseNegatives)},
		{"Unsafe-change detection rate", formatRate(m.UnsafeChangeDetectionRate)},
		{"Safe-change pass rate", formatRate(m.SafeChangePassRate)},
		{"False-positive rate", formatRate(m.FalsePositiveRate)},
		{"Median duration (s)", fmt.Sprintf("%.3f", m.MedianDurationSeconds)},
		{"p95 duration (s)", fmt.Sprintf("%.3f", m.P95DurationSeconds)},
	}
}

func formatRate(rate float64) string {
	return fmt.Sprintf("%.1f%%", rate*100)
}

func filterByClassification(results []ScenarioResult, classification string) []ScenarioResult {
	filtered := make([]ScenarioResult, 0)
	for _, result := range results {
		if result.Classification == classification {
			filtered = append(filtered, result)
		}
	}
	return filtered
}

func writeScenarioList(b *strings.Builder, results []ScenarioResult) {
	if len(results) == 0 {
		b.WriteString("None.\n\n")
		return
	}
	for _, result := range results {
		fmt.Fprintf(b, "- **%s**: %s\n", result.ID, result.Description)
		for _, mismatch := range result.Mismatches {
			fmt.Fprintf(b, "  - %s\n", mismatch)
		}
	}
	b.WriteString("\n")
}
