package dashboard

import (
	"sort"
	"time"

	"patchproof/internal/history"
)

// LoadRuns discovers every archived run inside historyDir, parses and
// sanitizes each one into a RunSummary, and returns them sorted by creation
// time descending, with deterministic tie-breaking by run ID (descending)
// when two runs share a timestamp.
//
// Evidence files that cannot be read or parsed safely are excluded from the
// returned summaries entirely; warningCount reports how many were excluded,
// without ever exposing which file was malformed or why.
func LoadRuns(historyDir string) (summaries []RunSummary, warningCount int, err error) {
	runIDs, err := history.ListRunIDs(historyDir)
	if err != nil {
		return nil, 0, err
	}

	type timedSummary struct {
		summary   RunSummary
		createdAt time.Time
	}
	timed := make([]timedSummary, 0, len(runIDs))

	for _, runID := range runIDs {
		data, readErr := history.ReadRun(historyDir, runID)
		if readErr != nil {
			warningCount++
			continue
		}
		env, parseErr := parseEvidence(data)
		if parseErr != nil {
			warningCount++
			continue
		}
		if env.RunID != runID {
			warningCount++
			continue
		}
		createdAt, timeErr := time.Parse(time.RFC3339Nano, env.CreatedAt)
		if timeErr != nil {
			warningCount++
			continue
		}
		timed = append(timed, timedSummary{summary: summaryFromEnvelope(env), createdAt: createdAt})
	}

	sort.SliceStable(timed, func(i, j int) bool {
		if !timed[i].createdAt.Equal(timed[j].createdAt) {
			return timed[i].createdAt.After(timed[j].createdAt)
		}
		return timed[i].summary.RunID > timed[j].summary.RunID
	})

	summaries = make([]RunSummary, 0, len(timed))
	for _, entry := range timed {
		summaries = append(summaries, entry.summary)
	}
	return summaries, warningCount, nil
}

// LoadRunDetail loads and sanitizes the full detail view for a single run.
// runID is validated before it is ever used to construct a file system
// path; it is never accepted as, or converted from, an arbitrary path.
func LoadRunDetail(historyDir, runID string) (*RunDetail, error) {
	if err := history.ValidateRunID(runID); err != nil {
		return nil, err
	}
	data, err := history.ReadRun(historyDir, runID)
	if err != nil {
		return nil, err
	}
	env, err := parseEvidence(data)
	if err != nil {
		return nil, err
	}
	if env.RunID != runID {
		return nil, history.ErrRunNotFound
	}
	detail := detailFromEnvelope(env)
	return &detail, nil
}
