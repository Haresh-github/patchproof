package evidence

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type ChangedFile struct {
	Status  string `json:"status"`
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
}

type Report struct {
	SchemaVersion string        `json:"schema_version"`
	RunID         string        `json:"run_id"`
	CreatedAt     string        `json:"created_at"`
	Status        string        `json:"status"`
	Repository    string        `json:"repository"`
	BaseRevision  string        `json:"base_revision"`
	HeadRevision  string        `json:"head_revision"`
	ChangedFiles  []ChangedFile `json:"changed_files"`
}

type Verification struct {
	Image       string `json:"image"`
	Command     string `json:"command"`
	StartedAt   string `json:"started_at"`
	CompletedAt string `json:"completed_at"`
	Duration    string `json:"duration"`
	ExitCode    int    `json:"exit_code"`
	Stdout      string `json:"stdout"`
	Stderr      string `json:"stderr"`
	TimedOut    bool   `json:"timed_out"`
	Status      string `json:"status"`
}

type PolicyFinding struct {
	RuleID        string   `json:"rule_id"`
	Severity      string   `json:"severity"`
	Message       string   `json:"message"`
	AffectedFiles []string `json:"affected_files"`
}

type Policy struct {
	Status       string          `json:"status"`
	PolicyFile   string          `json:"policy_file,omitempty"`
	EvaluatedAt  string          `json:"evaluated_at"`
	WarningCount int             `json:"warning_count"`
	ErrorCount   int             `json:"error_count"`
	Findings     []PolicyFinding `json:"findings,omitempty"`
}

type VerificationReport struct {
	SchemaVersion string        `json:"schema_version"`
	RunID         string        `json:"run_id"`
	CreatedAt     string        `json:"created_at"`
	CompletedAt   string        `json:"completed_at"`
	Duration      string        `json:"duration"`
	Status        string        `json:"status"`
	Repository    string        `json:"repository"`
	BaseRevision  string        `json:"base_revision"`
	HeadRevision  string        `json:"head_revision"`
	ChangedFiles  []ChangedFile `json:"changed_files"`
	Verification  Verification  `json:"verification"`
	Policy        Policy        `json:"policy"`
}

func NewReport(repository, baseRevision, headRevision string, changedFiles []ChangedFile) Report {
	files := changedFiles
	if files == nil {
		files = []ChangedFile{}
	}
	return Report{
		SchemaVersion: "1.0",
		RunID:         NewRunID(),
		CreatedAt:     utcNow().Format(time.RFC3339Nano),
		Status:        "analysis_completed",
		Repository:    repository,
		BaseRevision:  baseRevision,
		HeadRevision:  headRevision,
		ChangedFiles:  files,
	}
}

func WriteReport(path string, report Report) error {
	return writeJSON(path, report)
}

func WriteVerificationReport(path string, report VerificationReport) error {
	return writeJSON(path, report)
}

func writeJSON(path string, report any) error {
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

	tempFile, err := os.CreateTemp(dir, "evidence-*.json")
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

func NewRunID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "00000000000000000000000000000000"
	}
	return hex.EncodeToString(buf[:])
}

func utcNow() time.Time {
	return time.Now().UTC()
}
