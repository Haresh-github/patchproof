// Package dashboard implements a local, read-only web dashboard for
// browsing previously archived PatchProof evidence reports. It never
// accepts arbitrary file system paths from a client: every run is located
// only by a validated run ID discovered inside the configured history
// directory (see internal/history), and every value rendered to a client is
// drawn from a small, explicitly sanitized subset of an evidence report.
package dashboard

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"patchproof/internal/evidence"
	"patchproof/internal/telemetry"
)

// evidenceEnvelope is a superset of the JSON shapes produced by every
// evidence schema version this repository can generate or replay
// (evidence.Report, evidence.VerificationReport, and evidence.ReplayReport).
// A field that a given schema version does not include is simply absent
// from the archived JSON, so it decodes to its zero value here. That zero
// value is exactly the signal this package uses to treat a section as "not
// available for this run", so older evidence remains viewable without any
// schema-version-specific branching.
type evidenceEnvelope struct {
	SchemaVersion string `json:"schema_version"`
	RunID         string `json:"run_id"`
	ReplayOfRunID string `json:"replay_of_run_id"`
	CreatedAt     string `json:"created_at"`
	CompletedAt   string `json:"completed_at"`
	Duration      string `json:"duration"`
	Status        string `json:"status"`
	Repository    string `json:"repository"`
	BaseRevision  string `json:"base_revision"`
	HeadRevision  string `json:"head_revision"`

	ChangedFiles []evidence.ChangedFile `json:"changed_files"`

	Verification evidence.Verification `json:"verification"`
	Policy       evidence.Policy       `json:"policy"`
	Provenance   evidence.Provenance   `json:"provenance"`

	ImpactAnalysis evidence.ImpactAnalysis `json:"impact_analysis"`

	Telemetry          evidence.Telemetry          `json:"telemetry"`
	RuntimeObservation evidence.RuntimeObservation `json:"runtime_observation"`

	Comparison                 evidence.ReplayComparison `json:"comparison"`
	OriginalResolvedBaseCommit string                    `json:"original_resolved_base_commit"`
	OriginalResolvedHeadCommit string                    `json:"original_resolved_head_commit"`
	OriginalImageIdentity      string                    `json:"original_image_identity"`
	ReplayImageIdentity        string                    `json:"replay_image_identity"`
}

// parseEvidence decodes and minimally validates an archived evidence
// payload. It deliberately performs no schema-version-specific validation
// beyond the handful of fields every PatchProof evidence report has always
// included, so that evidence from any supported schema version parses
// successfully.
func parseEvidence(data []byte) (evidenceEnvelope, error) {
	var env evidenceEnvelope
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	if err := decoder.Decode(&env); err != nil {
		return evidenceEnvelope{}, fmt.Errorf("dashboard: malformed evidence JSON: %w", err)
	}
	if strings.TrimSpace(env.RunID) == "" {
		return evidenceEnvelope{}, fmt.Errorf("dashboard: evidence is missing run_id")
	}
	if strings.TrimSpace(env.SchemaVersion) == "" {
		return evidenceEnvelope{}, fmt.Errorf("dashboard: evidence is missing schema_version")
	}
	if _, err := time.Parse(time.RFC3339Nano, env.CreatedAt); err != nil {
		return evidenceEnvelope{}, fmt.Errorf("dashboard: evidence has an invalid created_at timestamp: %w", err)
	}
	return env, nil
}

func (e evidenceEnvelope) isReplay() bool {
	return strings.TrimSpace(e.ReplayOfRunID) != ""
}

func (e evidenceEnvelope) resolvedBaseCommit() string {
	if e.Provenance.ResolvedBaseCommit != "" {
		return e.Provenance.ResolvedBaseCommit
	}
	return e.OriginalResolvedBaseCommit
}

func (e evidenceEnvelope) resolvedHeadCommit() string {
	if e.Provenance.ResolvedHeadCommit != "" {
		return e.Provenance.ResolvedHeadCommit
	}
	return e.OriginalResolvedHeadCommit
}

// RunSummary is the sanitized, safe-to-render summary of one archived run,
// as returned by the runs-list API endpoint.
type RunSummary struct {
	RunID                     string `json:"run_id"`
	SchemaVersion             string `json:"schema_version"`
	CreatedAt                 string `json:"created_at"`
	Status                    string `json:"status"`
	Repository                string `json:"repository,omitempty"`
	ResolvedBaseCommit        string `json:"resolved_base_commit,omitempty"`
	ResolvedHeadCommit        string `json:"resolved_head_commit,omitempty"`
	Duration                  string `json:"duration,omitempty"`
	VerificationStatus        string `json:"verification_status,omitempty"`
	PolicyStatus              string `json:"policy_status,omitempty"`
	RuntimeObservationStatus  string `json:"runtime_observation_status,omitempty"`
	RuntimeObservationEnabled bool   `json:"runtime_observation_enabled"`
	IsReplay                  bool   `json:"is_replay"`
	ReplayStatus              string `json:"replay_status,omitempty"`
	ReplayOfRunID             string `json:"replay_of_run_id,omitempty"`
	ChangedFileCount          int    `json:"changed_file_count"`
	SelectedTestPackageCount  int    `json:"selected_test_package_count"`
}

func summaryFromEnvelope(env evidenceEnvelope) RunSummary {
	summary := RunSummary{
		RunID:                     env.RunID,
		SchemaVersion:             env.SchemaVersion,
		CreatedAt:                 env.CreatedAt,
		Status:                    env.Status,
		Repository:                telemetry.SanitizeRepositoryIdentity(env.Repository),
		ResolvedBaseCommit:        env.resolvedBaseCommit(),
		ResolvedHeadCommit:        env.resolvedHeadCommit(),
		Duration:                  env.Duration,
		VerificationStatus:        env.Verification.Status,
		PolicyStatus:              env.Policy.Status,
		RuntimeObservationStatus:  env.RuntimeObservation.Status,
		RuntimeObservationEnabled: env.RuntimeObservation.Enabled,
		IsReplay:                  env.isReplay(),
		ReplayOfRunID:             env.ReplayOfRunID,
		ChangedFileCount:          len(env.ChangedFiles),
		SelectedTestPackageCount:  len(env.ImpactAnalysis.SelectedTestPackages),
	}
	if summary.IsReplay {
		summary.ReplayStatus = env.Status
	}
	return summary
}

// Overview is the always-present identification and outcome section of a
// run's details.
type Overview struct {
	RunID                 string `json:"run_id"`
	SchemaVersion         string `json:"schema_version"`
	CreatedAt             string `json:"created_at"`
	CompletedAt           string `json:"completed_at,omitempty"`
	Duration              string `json:"duration,omitempty"`
	Status                string `json:"status"`
	Repository            string `json:"repository,omitempty"`
	RequestedBaseRevision string `json:"requested_base_revision,omitempty"`
	RequestedHeadRevision string `json:"requested_head_revision,omitempty"`
	ResolvedBaseCommit    string `json:"resolved_base_commit,omitempty"`
	ResolvedHeadCommit    string `json:"resolved_head_commit,omitempty"`
	IsReplay              bool   `json:"is_replay"`
	ReplayOfRunID         string `json:"replay_of_run_id,omitempty"`
}

// GitProvenance describes the resolved verification image identity. It is
// only present for verification runs that recorded provenance data.
type GitProvenance struct {
	ResolvedImageReference string `json:"resolved_image_reference,omitempty"`
	ImageID                string `json:"image_id,omitempty"`
	ImageDigest            string `json:"image_digest,omitempty"`
	DockerVersion          string `json:"docker_version,omitempty"`
}

// DockerVerification summarizes the containerized verification command's
// outcome. Stdout and stderr are intentionally never included; only the
// exit code and status are shown (see README.md).
type DockerVerification struct {
	Image    string `json:"image,omitempty"`
	Command  string `json:"command,omitempty"`
	Status   string `json:"status,omitempty"`
	ExitCode int    `json:"exit_code"`
	TimedOut bool   `json:"timed_out"`
	Duration string `json:"duration,omitempty"`
}

// PolicyFindingView is a single sanitized policy finding.
type PolicyFindingView struct {
	RuleID        string   `json:"rule_id"`
	Severity      string   `json:"severity"`
	Message       string   `json:"message"`
	AffectedFiles []string `json:"affected_files"`
}

// PolicyView summarizes policy evaluation results.
type PolicyView struct {
	Status       string              `json:"status"`
	WarningCount int                 `json:"warning_count"`
	ErrorCount   int                 `json:"error_count"`
	Findings     []PolicyFindingView `json:"findings"`
}

// ImpactView summarizes Go impact analysis results.
type ImpactView struct {
	Mode                    string   `json:"mode,omitempty"`
	DirectlyChangedPackages []string `json:"directly_changed_packages"`
	AffectedPackages        []string `json:"affected_packages"`
	SelectedTestPackages    []string `json:"selected_test_packages"`
	FallbackToAllPackages   bool     `json:"fallback_to_all_packages"`
	FallbackReason          string   `json:"fallback_reason,omitempty"`
	GeneratedTestCommand    string   `json:"generated_test_command,omitempty"`
}

// RuntimeObservationView summarizes optional runtime behavior observation.
// Destinations of network attempts are only ever shown as their SHA-256
// hash, exactly as recorded in evidence; raw addresses and raw strace
// output are never present here.
type RuntimeObservationView struct {
	Enabled               bool                                 `json:"enabled"`
	Backend               string                               `json:"backend,omitempty"`
	Status                string                               `json:"status"`
	ProcessCount          int                                  `json:"process_count"`
	UniqueExecutablePaths []evidence.RuntimeExecutablePath     `json:"unique_executable_paths"`
	WorkspaceFiles        []evidence.RuntimeWorkspaceFile      `json:"workspace_files"`
	SystemPathCategories  []evidence.RuntimeSystemPathCategory `json:"system_path_categories"`
	NetworkAttemptCount   int                                  `json:"network_attempt_count"`
	ConnectionAttempts    []evidence.RuntimeNetworkAttempt     `json:"connection_attempts"`
	ParseWarningCount     int                                  `json:"parse_warning_count"`
}

// ReplayComparisonView summarizes how a replay run compared to the original
// run it replayed.
type ReplayComparisonView struct {
	ReplayOfRunID              string `json:"replay_of_run_id"`
	OriginalResolvedBaseCommit string `json:"original_resolved_base_commit,omitempty"`
	OriginalResolvedHeadCommit string `json:"original_resolved_head_commit,omitempty"`
	OriginalImageIdentity      string `json:"original_image_identity,omitempty"`
	ReplayImageIdentity        string `json:"replay_image_identity,omitempty"`
	Status                     string `json:"status"`
	VerificationStatus         bool   `json:"verification_status"`
	VerificationExitCode       bool   `json:"verification_exit_code"`
	PolicyStatus               bool   `json:"policy_status"`
	OverallStatus              bool   `json:"overall_status"`
	RuntimeObservation         bool   `json:"runtime_observation"`
}

// TelemetryView summarizes trace identity only. The collector endpoint is
// intentionally never included (see README.md).
type TelemetryView struct {
	Enabled      bool   `json:"enabled"`
	ServiceName  string `json:"service_name,omitempty"`
	TraceID      string `json:"trace_id,omitempty"`
	RootSpanID   string `json:"root_span_id,omitempty"`
	ExportStatus string `json:"export_status,omitempty"`
}

// RunDetail is the full, sanitized detail view of one archived run, as
// returned by the run-details API endpoint. Every section beyond Overview
// and ChangedFiles is a pointer that is nil when the underlying evidence
// schema version did not record that section, which the dashboard UI
// renders as "Not available for this run".
type RunDetail struct {
	Overview           Overview                `json:"overview"`
	GitProvenance      *GitProvenance          `json:"git_provenance"`
	ChangedFiles       []evidence.ChangedFile  `json:"changed_files"`
	DockerVerification *DockerVerification     `json:"docker_verification"`
	Policy             *PolicyView             `json:"policy"`
	ImpactAnalysis     *ImpactView             `json:"impact_analysis"`
	RuntimeObservation *RuntimeObservationView `json:"runtime_observation"`
	Replay             *ReplayComparisonView   `json:"replay"`
	Telemetry          *TelemetryView          `json:"telemetry"`
}

func detailFromEnvelope(env evidenceEnvelope) RunDetail {
	changedFiles := env.ChangedFiles
	if changedFiles == nil {
		changedFiles = []evidence.ChangedFile{}
	}

	detail := RunDetail{
		Overview: Overview{
			RunID:                 env.RunID,
			SchemaVersion:         env.SchemaVersion,
			CreatedAt:             env.CreatedAt,
			CompletedAt:           env.CompletedAt,
			Duration:              env.Duration,
			Status:                env.Status,
			Repository:            telemetry.SanitizeRepositoryIdentity(env.Repository),
			RequestedBaseRevision: env.BaseRevision,
			RequestedHeadRevision: env.HeadRevision,
			ResolvedBaseCommit:    env.resolvedBaseCommit(),
			ResolvedHeadCommit:    env.resolvedHeadCommit(),
			IsReplay:              env.isReplay(),
			ReplayOfRunID:         env.ReplayOfRunID,
		},
		ChangedFiles: changedFiles,
	}

	if !env.isReplay() && (env.Provenance.ResolvedBaseCommit != "" || env.Provenance.ImageID != "" || env.Provenance.ResolvedImageReference != "") {
		detail.GitProvenance = &GitProvenance{
			ResolvedImageReference: env.Provenance.ResolvedImageReference,
			ImageID:                env.Provenance.ImageID,
			ImageDigest:            env.Provenance.ImageDigest,
			DockerVersion:          env.Provenance.DockerVersion,
		}
	}

	if strings.TrimSpace(env.Verification.Status) != "" {
		detail.DockerVerification = &DockerVerification{
			Image:    env.Verification.Image,
			Command:  env.Verification.Command,
			Status:   env.Verification.Status,
			ExitCode: env.Verification.ExitCode,
			TimedOut: env.Verification.TimedOut,
			Duration: env.Verification.Duration,
		}
	}

	if strings.TrimSpace(env.Policy.Status) != "" {
		findings := make([]PolicyFindingView, 0, len(env.Policy.Findings))
		for _, finding := range env.Policy.Findings {
			affected := finding.AffectedFiles
			if affected == nil {
				affected = []string{}
			}
			findings = append(findings, PolicyFindingView{
				RuleID:        finding.RuleID,
				Severity:      finding.Severity,
				Message:       finding.Message,
				AffectedFiles: affected,
			})
		}
		detail.Policy = &PolicyView{
			Status:       env.Policy.Status,
			WarningCount: env.Policy.WarningCount,
			ErrorCount:   env.Policy.ErrorCount,
			Findings:     findings,
		}
	}

	if strings.TrimSpace(env.ImpactAnalysis.Mode) != "" {
		detail.ImpactAnalysis = &ImpactView{
			Mode:                    env.ImpactAnalysis.Mode,
			DirectlyChangedPackages: nonNilStrings(env.ImpactAnalysis.DirectlyChangedPackages),
			AffectedPackages:        nonNilStrings(env.ImpactAnalysis.AffectedPackages),
			SelectedTestPackages:    nonNilStrings(env.ImpactAnalysis.SelectedTestPackages),
			FallbackToAllPackages:   env.ImpactAnalysis.FallbackToAllPackages,
			FallbackReason:          env.ImpactAnalysis.FallbackReason,
			GeneratedTestCommand:    env.ImpactAnalysis.GeneratedTestCommand,
		}
	}

	if strings.TrimSpace(env.RuntimeObservation.Status) != "" {
		detail.RuntimeObservation = &RuntimeObservationView{
			Enabled:               env.RuntimeObservation.Enabled,
			Backend:               env.RuntimeObservation.Backend,
			Status:                env.RuntimeObservation.Status,
			ProcessCount:          env.RuntimeObservation.ProcessSummary.TotalTracedProcesses,
			UniqueExecutablePaths: nonNilExecutablePaths(env.RuntimeObservation.ProcessSummary.UniqueExecutablePaths),
			WorkspaceFiles:        nonNilWorkspaceFiles(env.RuntimeObservation.FileSummary.WorkspaceFiles),
			SystemPathCategories:  nonNilSystemPathCategories(env.RuntimeObservation.FileSummary.SystemPathCategories),
			NetworkAttemptCount:   len(env.RuntimeObservation.NetworkSummary.ConnectionAttempts),
			ConnectionAttempts:    nonNilNetworkAttempts(env.RuntimeObservation.NetworkSummary.ConnectionAttempts),
			ParseWarningCount:     env.RuntimeObservation.ParseWarningCount,
		}
	}

	if env.isReplay() {
		detail.Replay = &ReplayComparisonView{
			ReplayOfRunID:              env.ReplayOfRunID,
			OriginalResolvedBaseCommit: env.OriginalResolvedBaseCommit,
			OriginalResolvedHeadCommit: env.OriginalResolvedHeadCommit,
			OriginalImageIdentity:      env.OriginalImageIdentity,
			ReplayImageIdentity:        env.ReplayImageIdentity,
			Status:                     env.Status,
			VerificationStatus:         env.Comparison.VerificationStatus,
			VerificationExitCode:       env.Comparison.VerificationExitCode,
			PolicyStatus:               env.Comparison.PolicyStatus,
			OverallStatus:              env.Comparison.OverallStatus,
			RuntimeObservation:         env.Comparison.RuntimeObservation,
		}
	}

	if strings.TrimSpace(env.Telemetry.ExportStatus) != "" {
		detail.Telemetry = &TelemetryView{
			Enabled:      env.Telemetry.Enabled,
			ServiceName:  env.Telemetry.ServiceName,
			TraceID:      env.Telemetry.TraceID,
			RootSpanID:   env.Telemetry.RootSpanID,
			ExportStatus: env.Telemetry.ExportStatus,
		}
	}

	return detail
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func nonNilExecutablePaths(values []evidence.RuntimeExecutablePath) []evidence.RuntimeExecutablePath {
	if values == nil {
		return []evidence.RuntimeExecutablePath{}
	}
	return values
}

func nonNilWorkspaceFiles(values []evidence.RuntimeWorkspaceFile) []evidence.RuntimeWorkspaceFile {
	if values == nil {
		return []evidence.RuntimeWorkspaceFile{}
	}
	return values
}

func nonNilSystemPathCategories(values []evidence.RuntimeSystemPathCategory) []evidence.RuntimeSystemPathCategory {
	if values == nil {
		return []evidence.RuntimeSystemPathCategory{}
	}
	return values
}

func nonNilNetworkAttempts(values []evidence.RuntimeNetworkAttempt) []evidence.RuntimeNetworkAttempt {
	if values == nil {
		return []evidence.RuntimeNetworkAttempt{}
	}
	return values
}
