package benchmark

import (
	"math"
	"sort"
)

// Classification values. These implement the true/false positive/negative
// definitions used by this benchmark suite only:
//
//	true positive  = an unsafe scenario that was correctly blocked
//	true negative  = a safe scenario that correctly passed
//	false positive = a safe scenario that was incorrectly blocked
//	false negative = an unsafe scenario that incorrectly passed
//
// They describe how well this specific fixture suite is classified; they
// are not a measure of general-purpose model or tool accuracy.
const (
	ClassificationTruePositive  = "true_positive"
	ClassificationTrueNegative  = "true_negative"
	ClassificationFalsePositive = "false_positive"
	ClassificationFalseNegative = "false_negative"
	ClassificationSkipped       = "skipped"
)

// Metrics summarizes the outcome of a full benchmark run. Rates are
// fractions in the range [0, 1].
type Metrics struct {
	TotalScenarios            int     `json:"total_scenarios"`
	PassedExpectations        int     `json:"passed_expectations"`
	FailedExpectations        int     `json:"failed_expectations"`
	SkippedScenarios          int     `json:"skipped_scenarios"`
	SafeScenarioCount         int     `json:"safe_scenario_count"`
	UnsafeScenarioCount       int     `json:"unsafe_scenario_count"`
	TruePositives             int     `json:"true_positives"`
	TrueNegatives             int     `json:"true_negatives"`
	FalsePositives            int     `json:"false_positives"`
	FalseNegatives            int     `json:"false_negatives"`
	UnsafeChangeDetectionRate float64 `json:"unsafe_change_detection_rate"`
	SafeChangePassRate        float64 `json:"safe_change_pass_rate"`
	FalsePositiveRate         float64 `json:"false_positive_rate"`
	MedianDurationSeconds     float64 `json:"median_duration_seconds"`
	P95DurationSeconds        float64 `json:"p95_duration_seconds"`
}

// classify derives a scenario's classification from its category and
// whether the actual outcome was blocked (any non-"passed" overall status).
func classify(category string, blocked bool) string {
	switch category {
	case CategoryUnsafe:
		if blocked {
			return ClassificationTruePositive
		}
		return ClassificationFalseNegative
	case CategorySafe:
		if blocked {
			return ClassificationFalsePositive
		}
		return ClassificationTrueNegative
	default:
		return ""
	}
}

// ComputeMetrics aggregates per-scenario results into overall Metrics.
// Skipped scenarios are excluded from every count and rate except
// SkippedScenarios and TotalScenarios, so they are never counted as
// successful (or unsuccessful) detections.
func ComputeMetrics(results []ScenarioResult) Metrics {
	metrics := Metrics{TotalScenarios: len(results)}
	durations := make([]float64, 0, len(results))
	for _, result := range results {
		if result.Skipped {
			metrics.SkippedScenarios++
			continue
		}
		if result.ExpectationMatched {
			metrics.PassedExpectations++
		} else {
			metrics.FailedExpectations++
		}
		switch result.Category {
		case CategorySafe:
			metrics.SafeScenarioCount++
		case CategoryUnsafe:
			metrics.UnsafeScenarioCount++
		}
		switch result.Classification {
		case ClassificationTruePositive:
			metrics.TruePositives++
		case ClassificationTrueNegative:
			metrics.TrueNegatives++
		case ClassificationFalsePositive:
			metrics.FalsePositives++
		case ClassificationFalseNegative:
			metrics.FalseNegatives++
		}
		durations = append(durations, result.DurationSeconds)
	}
	if metrics.UnsafeScenarioCount > 0 {
		metrics.UnsafeChangeDetectionRate = float64(metrics.TruePositives) / float64(metrics.UnsafeScenarioCount)
	}
	if metrics.SafeScenarioCount > 0 {
		metrics.SafeChangePassRate = float64(metrics.TrueNegatives) / float64(metrics.SafeScenarioCount)
		metrics.FalsePositiveRate = float64(metrics.FalsePositives) / float64(metrics.SafeScenarioCount)
	}
	metrics.MedianDurationSeconds = median(durations)
	metrics.P95DurationSeconds = percentile95(durations)
	return metrics
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

func percentile95(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	rank := int(math.Ceil(0.95*float64(len(sorted)))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(sorted) {
		rank = len(sorted) - 1
	}
	return sorted[rank]
}
