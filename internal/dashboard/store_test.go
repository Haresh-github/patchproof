package dashboard

import (
	"path/filepath"
	"testing"

	"patchproof/internal/history"
)

func evidenceJSON(runID, createdAt, status string) string {
	return `{"schema_version":"1.6","run_id":"` + runID + `","created_at":"` + createdAt + `","status":"` + status + `","repository":"/home/tester/my project","verification":{"status":"passed","exit_code":0},"policy":{"status":"passed"},"runtime_observation":{"enabled":false,"backend":"strace","status":"disabled"},"telemetry":{"enabled":false,"export_status":"disabled"}}`
}

func TestLoadRunsSortsNewestFirstWithDeterministicTieBreak(t *testing.T) {
	dir := t.TempDir()
	run1 := "11111111111111111111111111111111"
	run2 := "22222222222222222222222222222222"
	run3 := "33333333333333333333333333333333"

	// run1 and run2 share a created_at timestamp; run3 is strictly newer.
	mustArchive(t, dir, run1, evidenceJSON(run1, "2024-01-01T00:00:00Z", "passed"))
	mustArchive(t, dir, run2, evidenceJSON(run2, "2024-01-01T00:00:00Z", "passed"))
	mustArchive(t, dir, run3, evidenceJSON(run3, "2024-02-01T00:00:00Z", "passed"))

	summaries, warningCount, err := LoadRuns(dir)
	if err != nil {
		t.Fatalf("LoadRuns() = %v", err)
	}
	if warningCount != 0 {
		t.Fatalf("warningCount = %d, want 0", warningCount)
	}
	if len(summaries) != 3 {
		t.Fatalf("len(summaries) = %d, want 3", len(summaries))
	}
	// run3 is newest, so it must be first. run1/run2 share a timestamp, so
	// the tie is broken deterministically by descending run ID: run2 > run1.
	want := []string{run3, run2, run1}
	for i, id := range want {
		if summaries[i].RunID != id {
			t.Errorf("summaries[%d].RunID = %q, want %q", i, summaries[i].RunID, id)
		}
	}
}

func TestLoadRunsIsDeterministicAcrossCalls(t *testing.T) {
	dir := t.TempDir()
	run1 := "11111111111111111111111111111111"
	run2 := "22222222222222222222222222222222"
	mustArchive(t, dir, run1, evidenceJSON(run1, "2024-01-01T00:00:00Z", "passed"))
	mustArchive(t, dir, run2, evidenceJSON(run2, "2024-01-02T00:00:00Z", "passed"))

	first, _, err := LoadRuns(dir)
	if err != nil {
		t.Fatalf("LoadRuns() = %v", err)
	}
	second, _, err := LoadRuns(dir)
	if err != nil {
		t.Fatalf("LoadRuns() = %v", err)
	}
	if len(first) != len(second) {
		t.Fatalf("result lengths differ: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i].RunID != second[i].RunID {
			t.Fatalf("non-deterministic ordering at index %d: %q vs %q", i, first[i].RunID, second[i].RunID)
		}
	}
}

func TestLoadRunsExcludesMalformedEvidenceAndReportsWarningCount(t *testing.T) {
	dir := t.TempDir()
	goodID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	malformedJSONID := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	mismatchedRunIDID := "cccccccccccccccccccccccccccccccc"
	missingFieldsID := "dddddddddddddddddddddddddddddddd"

	mustArchive(t, dir, goodID, evidenceJSON(goodID, "2024-01-01T00:00:00Z", "passed"))
	mustArchive(t, dir, malformedJSONID, "{ this is not valid JSON")
	mustArchive(t, dir, mismatchedRunIDID, evidenceJSON(goodID, "2024-01-01T00:00:00Z", "passed")) // embedded run_id != filename
	mustArchive(t, dir, missingFieldsID, `{"status":"passed"}`)                                    // missing run_id/schema_version

	summaries, warningCount, err := LoadRuns(dir)
	if err != nil {
		t.Fatalf("LoadRuns() = %v", err)
	}
	if len(summaries) != 1 || summaries[0].RunID != goodID {
		t.Fatalf("summaries = %v, want only %q", summaries, goodID)
	}
	if warningCount != 3 {
		t.Fatalf("warningCount = %d, want 3", warningCount)
	}
}

func TestLoadRunsDoesNotCrashOnEmptyHistoryDir(t *testing.T) {
	dir := t.TempDir()
	summaries, warningCount, err := LoadRuns(dir)
	if err != nil {
		t.Fatalf("LoadRuns() = %v", err)
	}
	if len(summaries) != 0 || warningCount != 0 {
		t.Fatalf("LoadRuns() = %v, %d, want empty", summaries, warningCount)
	}
}

func TestLoadRunsNeverExposesHostPaths(t *testing.T) {
	dir := t.TempDir()
	runID := "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	mustArchive(t, dir, runID, evidenceJSON(runID, "2024-01-01T00:00:00Z", "passed"))

	summaries, _, err := LoadRuns(dir)
	if err != nil {
		t.Fatalf("LoadRuns() = %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("len(summaries) = %d, want 1", len(summaries))
	}
	if summaries[0].Repository != "my project" {
		t.Errorf("Repository = %q, want %q", summaries[0].Repository, "my project")
	}
}

func TestLoadRunDetailUnknownRunID(t *testing.T) {
	dir := t.TempDir()
	_, err := LoadRunDetail(dir, "ffffffffffffffffffffffffffffffff")
	if err != history.ErrRunNotFound {
		t.Fatalf("LoadRunDetail() error = %v, want ErrRunNotFound", err)
	}
}

func TestLoadRunDetailRejectsInvalidRunID(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadRunDetail(dir, "../etc/passwd"); err == nil {
		t.Fatal("LoadRunDetail() with traversal run ID = nil, want error")
	}
}

func TestLoadRunDetailReturnsSanitizedDetail(t *testing.T) {
	dir := t.TempDir()
	runID := "11111111111111111111111111111111"
	mustArchive(t, dir, runID, evidenceJSON(runID, "2024-01-01T00:00:00Z", "passed"))

	detail, err := LoadRunDetail(dir, runID)
	if err != nil {
		t.Fatalf("LoadRunDetail() = %v", err)
	}
	if detail.Overview.RunID != runID {
		t.Errorf("Overview.RunID = %q, want %q", detail.Overview.RunID, runID)
	}
	if detail.Overview.Repository != "my project" {
		t.Errorf("Overview.Repository = %q, want %q", detail.Overview.Repository, "my project")
	}
}

func mustArchive(t *testing.T, dir, runID, data string) {
	t.Helper()
	if err := history.Archive(dir, runID, []byte(data)); err != nil {
		t.Fatalf("history.Archive(%s) = %v", runID, err)
	}
}

func TestLoadRunsHandlesRepositoryPathsContainingSpaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spacey history dir")
	runID := "11111111111111111111111111111111"
	mustArchive(t, dir, runID, evidenceJSON(runID, "2024-01-01T00:00:00Z", "passed"))

	summaries, _, err := LoadRuns(dir)
	if err != nil {
		t.Fatalf("LoadRuns() = %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("len(summaries) = %d, want 1", len(summaries))
	}
}
