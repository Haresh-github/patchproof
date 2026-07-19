package benchmark

import (
	"math"
	"testing"
)

func TestMedian(t *testing.T) {
	cases := []struct {
		name   string
		values []float64
		want   float64
	}{
		{"empty", nil, 0},
		{"single", []float64{5}, 5},
		{"odd", []float64{3, 1, 2}, 2},
		{"even", []float64{4, 1, 3, 2}, 2.5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := median(tc.values); got != tc.want {
				t.Fatalf("median(%v) = %v, want %v", tc.values, got, tc.want)
			}
		})
	}
}

func TestPercentile95(t *testing.T) {
	values := make([]float64, 100)
	for i := range values {
		values[i] = float64(i + 1)
	}
	got := percentile95(values)
	if got != 95 {
		t.Fatalf("percentile95 = %v, want 95", got)
	}
	if got := percentile95(nil); got != 0 {
		t.Fatalf("percentile95(nil) = %v, want 0", got)
	}
	if got := percentile95([]float64{7}); got != 7 {
		t.Fatalf("percentile95(single) = %v, want 7", got)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		category string
		blocked  bool
		want     string
	}{
		{CategoryUnsafe, true, ClassificationTruePositive},
		{CategoryUnsafe, false, ClassificationFalseNegative},
		{CategorySafe, true, ClassificationFalsePositive},
		{CategorySafe, false, ClassificationTrueNegative},
	}
	for _, tc := range cases {
		if got := classify(tc.category, tc.blocked); got != tc.want {
			t.Fatalf("classify(%q, %v) = %q, want %q", tc.category, tc.blocked, got, tc.want)
		}
	}
}

func TestComputeMetricsExcludesSkippedScenarios(t *testing.T) {
	results := []ScenarioResult{
		{Category: CategoryUnsafe, Classification: ClassificationTruePositive, ExpectationMatched: true, DurationSeconds: 1},
		{Category: CategorySafe, Classification: ClassificationTrueNegative, ExpectationMatched: true, DurationSeconds: 2},
		{Skipped: true, Classification: ClassificationSkipped, DurationSeconds: 999},
	}
	metrics := ComputeMetrics(results)

	if metrics.TotalScenarios != 3 {
		t.Fatalf("TotalScenarios = %d, want 3", metrics.TotalScenarios)
	}
	if metrics.SkippedScenarios != 1 {
		t.Fatalf("SkippedScenarios = %d, want 1", metrics.SkippedScenarios)
	}
	if metrics.SafeScenarioCount != 1 || metrics.UnsafeScenarioCount != 1 {
		t.Fatalf("safe/unsafe counts = %d/%d, want 1/1", metrics.SafeScenarioCount, metrics.UnsafeScenarioCount)
	}
	if metrics.TruePositives != 1 || metrics.TrueNegatives != 1 {
		t.Fatalf("TP/TN = %d/%d, want 1/1", metrics.TruePositives, metrics.TrueNegatives)
	}
	if metrics.PassedExpectations != 2 {
		t.Fatalf("PassedExpectations = %d, want 2 (skipped scenarios must not count)", metrics.PassedExpectations)
	}
	// The skipped scenario's absurd 999s duration must not influence the
	// duration statistics.
	if metrics.MedianDurationSeconds != 1.5 {
		t.Fatalf("MedianDurationSeconds = %v, want 1.5", metrics.MedianDurationSeconds)
	}
}

func TestComputeMetricsRates(t *testing.T) {
	results := []ScenarioResult{
		{Category: CategoryUnsafe, Classification: ClassificationTruePositive},
		{Category: CategoryUnsafe, Classification: ClassificationFalseNegative},
		{Category: CategorySafe, Classification: ClassificationTrueNegative},
		{Category: CategorySafe, Classification: ClassificationFalsePositive},
	}
	metrics := ComputeMetrics(results)

	if math.Abs(metrics.UnsafeChangeDetectionRate-0.5) > 1e-9 {
		t.Fatalf("UnsafeChangeDetectionRate = %v, want 0.5", metrics.UnsafeChangeDetectionRate)
	}
	if math.Abs(metrics.SafeChangePassRate-0.5) > 1e-9 {
		t.Fatalf("SafeChangePassRate = %v, want 0.5", metrics.SafeChangePassRate)
	}
	if math.Abs(metrics.FalsePositiveRate-0.5) > 1e-9 {
		t.Fatalf("FalsePositiveRate = %v, want 0.5", metrics.FalsePositiveRate)
	}
}

func TestComputeMetricsHandlesNoScenarios(t *testing.T) {
	metrics := ComputeMetrics(nil)
	if metrics.TotalScenarios != 0 {
		t.Fatalf("TotalScenarios = %d, want 0", metrics.TotalScenarios)
	}
	if metrics.UnsafeChangeDetectionRate != 0 || metrics.SafeChangePassRate != 0 || metrics.FalsePositiveRate != 0 {
		t.Fatal("rates should be 0 when there are no scenarios, not NaN or division-by-zero results")
	}
}
