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

type ImpactAnalysis struct {
	Mode                    string              `json:"mode"`
	DirectlyChangedPackages []string            `json:"directly_changed_packages"`
	AffectedPackages        []string            `json:"affected_packages"`
	SelectedTestPackages    []string            `json:"selected_test_packages"`
	FallbackToAllPackages   bool                `json:"fallback_to_all_packages"`
	FallbackReason          string              `json:"fallback_reason"`
	SelectionReasons        map[string][]string `json:"selection_reasons"`
	GeneratedTestCommand    string              `json:"generated_test_command"`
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

type Provenance struct {
	RequestedBaseRevision  string `json:"requested_base_revision"`
	RequestedHeadRevision  string `json:"requested_head_revision"`
	ResolvedBaseCommit     string `json:"resolved_base_commit"`
	ResolvedHeadCommit     string `json:"resolved_head_commit"`
	RequestedImage         string `json:"requested_image"`
	ResolvedImageReference string `json:"resolved_image_reference"`
	ImageID                string `json:"image_id,omitempty"`
	ImageDigest            string `json:"image_digest,omitempty"`
	DockerVersion          string `json:"docker_version,omitempty"`
}

type ReplayInputs struct {
	Command                       string         `json:"command,omitempty"`
	Mode                          string         `json:"mode,omitempty"`
	Timeout                       string         `json:"timeout,omitempty"`
	ResolvedBaseCommit            string         `json:"resolved_base_commit,omitempty"`
	ResolvedHeadCommit            string         `json:"resolved_head_commit,omitempty"`
	ResolvedContainerImage        string         `json:"resolved_container_image,omitempty"`
	NormalizedPolicyConfiguration map[string]any `json:"normalized_policy_configuration,omitempty"`
	NormalizedPolicyHash          string         `json:"normalized_policy_hash,omitempty"`
}

// Telemetry records the safe, non-sensitive subset of OpenTelemetry tracing
// state for a verify or replay run. Telemetry is disabled by default; when
// disabled, TraceID, RootSpanID, and Endpoint are empty and ExportStatus is
// "disabled".
type Telemetry struct {
	Enabled      bool   `json:"enabled"`
	ServiceName  string `json:"service_name"`
	TraceID      string `json:"trace_id,omitempty"`
	RootSpanID   string `json:"root_span_id,omitempty"`
	ExportStatus string `json:"export_status"`
	Endpoint     string `json:"endpoint,omitempty"`
}

// RuntimeExecutablePath records a distinct executable path observed via
// process-start events, and how many times it was executed.
type RuntimeExecutablePath struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// RuntimeWorkspaceFile records a distinct repository-relative file path
// observed via file-access events, and how many times it was accessed.
type RuntimeWorkspaceFile struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// RuntimeSystemPathCategory records a non-workspace system path category
// observed via file-access events, and how many times it was accessed.
type RuntimeSystemPathCategory struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// RuntimeNetworkAttempt records a sanitized network connection attempt. The
// destination address is never stored; only its SHA-256 hash is retained.
type RuntimeNetworkAttempt struct {
	Family          string `json:"family"`
	Port            int    `json:"port,omitempty"`
	Result          string `json:"result"`
	DestinationHash string `json:"destination_hash,omitempty"`
	Count           int    `json:"count"`
}

// RuntimeProcessSummary summarizes observed process-start activity.
type RuntimeProcessSummary struct {
	TotalTracedProcesses  int                     `json:"total_traced_processes"`
	UniqueExecutablePaths []RuntimeExecutablePath `json:"unique_executable_paths"`
	TotalProcessEvents    int                     `json:"total_process_events"`
}

// RuntimeFileSummary summarizes observed file-access activity.
type RuntimeFileSummary struct {
	WorkspaceFiles       []RuntimeWorkspaceFile      `json:"workspace_files"`
	SystemPathCategories []RuntimeSystemPathCategory `json:"system_path_categories"`
	TotalFileEvents      int                         `json:"total_file_events"`
}

// RuntimeNetworkSummary summarizes observed network connection attempts.
type RuntimeNetworkSummary struct {
	ConnectionAttempts []RuntimeNetworkAttempt `json:"connection_attempts"`
	TotalNetworkEvents int                     `json:"total_network_events"`
}

// RuntimeObservation records the sanitized, deterministic result of an
// optional runtime behavior observation. Runtime observation is disabled by
// default; when disabled, Status is "disabled" and the summaries are empty.
type RuntimeObservation struct {
	Enabled           bool                  `json:"enabled"`
	Backend           string                `json:"backend"`
	Status            string                `json:"status"`
	ProcessSummary    RuntimeProcessSummary `json:"process_summary"`
	FileSummary       RuntimeFileSummary    `json:"file_summary"`
	NetworkSummary    RuntimeNetworkSummary `json:"network_summary"`
	ParseWarningCount int                   `json:"parse_warning_count"`
}

type VerificationReport struct {
	SchemaVersion      string             `json:"schema_version"`
	RunID              string             `json:"run_id"`
	CreatedAt          string             `json:"created_at"`
	CompletedAt        string             `json:"completed_at"`
	Duration           string             `json:"duration"`
	Status             string             `json:"status"`
	Repository         string             `json:"repository"`
	BaseRevision       string             `json:"base_revision"`
	HeadRevision       string             `json:"head_revision"`
	ChangedFiles       []ChangedFile      `json:"changed_files"`
	Verification       Verification       `json:"verification"`
	Policy             Policy             `json:"policy"`
	Provenance         Provenance         `json:"provenance,omitempty"`
	ReplayInputs       ReplayInputs       `json:"replay_inputs,omitempty"`
	ImpactAnalysis     ImpactAnalysis     `json:"impact_analysis,omitempty"`
	Telemetry          Telemetry          `json:"telemetry"`
	RuntimeObservation RuntimeObservation `json:"runtime_observation"`
}

type ReplayComparison struct {
	VerificationStatus   bool `json:"verification_status"`
	VerificationExitCode bool `json:"verification_exit_code"`
	PolicyStatus         bool `json:"policy_status"`
	OverallStatus        bool `json:"overall_status"`
	RuntimeObservation   bool `json:"runtime_observation"`
}

type ReplayReport struct {
	SchemaVersion              string             `json:"schema_version"`
	RunID                      string             `json:"run_id"`
	ReplayOfRunID              string             `json:"replay_of_run_id"`
	CreatedAt                  string             `json:"created_at"`
	CompletedAt                string             `json:"completed_at"`
	Duration                   string             `json:"duration"`
	OriginalResolvedBaseCommit string             `json:"original_resolved_base_commit"`
	OriginalResolvedHeadCommit string             `json:"original_resolved_head_commit"`
	OriginalImageIdentity      string             `json:"original_image_identity"`
	ReplayImageIdentity        string             `json:"replay_image_identity"`
	Verification               Verification       `json:"verification"`
	Policy                     Policy             `json:"policy"`
	Status                     string             `json:"status"`
	Comparison                 ReplayComparison   `json:"comparison"`
	Repository                 string             `json:"repository,omitempty"`
	BaseRevision               string             `json:"base_revision,omitempty"`
	HeadRevision               string             `json:"head_revision,omitempty"`
	Telemetry                  Telemetry          `json:"telemetry"`
	RuntimeObservation         RuntimeObservation `json:"runtime_observation"`
}

func NewVerificationReport(repository, baseRevision, headRevision string, changedFiles []ChangedFile, verification Verification, policy Policy, provenance Provenance, replayInputs ReplayInputs, impactAnalysis ...ImpactAnalysis) VerificationReport {
	files := changedFiles
	if files == nil {
		files = []ChangedFile{}
	}
	analysis := ImpactAnalysis{}
	if len(impactAnalysis) > 0 {
		analysis = impactAnalysis[0]
	}
	if analysis.SelectionReasons == nil {
		analysis.SelectionReasons = map[string][]string{}
	}
	createdAt := utcNow().Format(time.RFC3339Nano)
	completedAt := createdAt
	duration := "0s"
	if verification.StartedAt != "" {
		createdAt = verification.StartedAt
	}
	if verification.CompletedAt != "" {
		completedAt = verification.CompletedAt
		if parsedStart, err := time.Parse(time.RFC3339Nano, verification.StartedAt); err == nil {
			if parsedEnd, err := time.Parse(time.RFC3339Nano, verification.CompletedAt); err == nil {
				duration = parsedEnd.Sub(parsedStart).String()
			}
		}
	}
	return VerificationReport{
		SchemaVersion:  "1.6",
		RunID:          NewRunID(),
		CreatedAt:      createdAt,
		CompletedAt:    completedAt,
		Duration:       duration,
		Status:         verification.Status,
		Repository:     repository,
		BaseRevision:   baseRevision,
		HeadRevision:   headRevision,
		ChangedFiles:   files,
		Verification:   verification,
		Policy:         policy,
		Provenance:     provenance,
		ReplayInputs:   replayInputs,
		ImpactAnalysis: analysis,
	}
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
