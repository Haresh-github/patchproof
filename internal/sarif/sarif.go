// Package sarif converts PatchProof's deterministic policy findings into a
// SARIF 2.1.0 report that GitHub code scanning can display on pull requests.
//
// The conversion only reads the evidence fields required to build a safe,
// deterministic report: the evidence schema version, run ID, resolved base
// and head commits, overall status, policy status, and policy findings.
// Sensitive evidence fields (stdout, stderr, environment variables,
// credentials, host paths, OpenTelemetry endpoints, Git remote URLs, and the
// complete policy configuration) are never read or copied into the report.
package sarif

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	// Version is the SARIF format version emitted by this package.
	Version = "2.1.0"
	// SchemaURI is the official SARIF 2.1.0 JSON schema URI.
	SchemaURI = "https://raw.githubusercontent.com/oasis-tcs/sarif-spec/master/Schemata/sarif-schema-2.1.0.json"

	// ToolName is the SARIF tool.driver.name reported by PatchProof.
	ToolName = "PatchProof"
	// ToolInformationURI points at the public PatchProof repository.
	ToolInformationURI = "https://github.com/Haresh-github/patchproof"

	// LevelWarning is the SARIF result level for PatchProof "warning" findings.
	LevelWarning = "warning"
	// LevelError is the SARIF result level for PatchProof "error" findings.
	LevelError = "error"

	// StatusGenerated indicates a SARIF report, including an empty one, was
	// written successfully.
	StatusGenerated = "generated"
	// StatusGenerationFailed indicates SARIF generation failed.
	StatusGenerationFailed = "generation_failed"
)

// supportedSchemaVersions lists the PatchProof evidence schema versions that
// carry the policy findings and provenance fields required to build a SARIF
// report. This mirrors the schema versions accepted by the replay command.
var supportedSchemaVersions = map[string]bool{
	"1.3": true,
	"1.4": true,
	"1.5": true,
	"1.6": true,
}

var driveLetterPattern = regexp.MustCompile(`^[A-Za-z]:`)

// ruleCatalog holds stable, human-readable metadata for the deterministic
// policy rule identifiers PatchProof can produce. Rule identifiers not found
// here (for example, from a future policy rule) fall back to a generic
// description derived from the rule identifier itself.
var ruleCatalog = map[string]struct {
	Name             string
	ShortDescription string
	FullDescription  string
}{
	"max_changed_files": {
		Name:             "MaxChangedFiles",
		ShortDescription: "Change set exceeds the configured maximum number of files.",
		FullDescription:  "PatchProof policy rule max_changed_files fails when the number of files changed between the base and head revisions exceeds the configured max_changed_files limit.",
	},
	"deny_path_regex": {
		Name:             "DenyPathRegex",
		ShortDescription: "Changed path matches a denied path pattern.",
		FullDescription:  "PatchProof policy rule deny_path_regex fails when a changed file path matches one of the configured deny_path_regexes patterns.",
	},
	"require_test_change": {
		Name:             "RequireTestChange",
		ShortDescription: "Source files changed without a matching test-file change.",
		FullDescription:  "PatchProof policy rule require_test_change flags source path changes that are not accompanied by a corresponding test path change, as configured by require_test_change.",
	},
	"require_verification_passed": {
		Name:             "RequireVerificationPassed",
		ShortDescription: "PatchProof verification did not pass.",
		FullDescription:  "PatchProof policy rule require_verification_passed fails when the underlying verification run did not complete with a passed status.",
	},
}

// Log is the top-level SARIF 2.1.0 document.
type Log struct {
	Schema  string `json:"$schema"`
	Version string `json:"version"`
	Runs    []Run  `json:"runs"`
}

// Run is a single SARIF run produced by the PatchProof tool.
type Run struct {
	Tool       Tool           `json:"tool"`
	Results    []Result       `json:"results"`
	Properties map[string]any `json:"properties,omitempty"`
}

// Tool describes the analysis tool that produced the run.
type Tool struct {
	Driver ToolComponent `json:"driver"`
}

// ToolComponent describes PatchProof and the rules it can report.
type ToolComponent struct {
	Name           string                `json:"name"`
	InformationURI string                `json:"informationUri"`
	Rules          []ReportingDescriptor `json:"rules"`
}

// ReportingDescriptor describes a single PatchProof policy rule identifier.
type ReportingDescriptor struct {
	ID                   string                 `json:"id"`
	Name                 string                 `json:"name"`
	ShortDescription     MultiformatMessage     `json:"shortDescription"`
	FullDescription      MultiformatMessage     `json:"fullDescription"`
	DefaultConfiguration ReportingConfiguration `json:"defaultConfiguration"`
}

// MultiformatMessage is a plain-text SARIF message.
type MultiformatMessage struct {
	Text string `json:"text"`
}

// ReportingConfiguration carries the default severity level for a rule.
type ReportingConfiguration struct {
	Level string `json:"level"`
}

// Result is a single SARIF finding.
type Result struct {
	RuleID    string     `json:"ruleId"`
	Level     string     `json:"level"`
	Message   Message    `json:"message"`
	Locations []Location `json:"locations,omitempty"`
}

// Message is a plain-text SARIF result message.
type Message struct {
	Text string `json:"text"`
}

// Location wraps a physical file location for a SARIF result.
type Location struct {
	PhysicalLocation PhysicalLocation `json:"physicalLocation"`
}

// PhysicalLocation identifies the affected artifact without a fabricated
// line-level region.
type PhysicalLocation struct {
	ArtifactLocation ArtifactLocation `json:"artifactLocation"`
}

// ArtifactLocation is a repository-relative, forward-slash artifact URI.
type ArtifactLocation struct {
	URI string `json:"uri"`
}

// Finding is a deterministic policy finding to convert into SARIF results.
type Finding struct {
	RuleID        string
	Severity      string
	Message       string
	AffectedFiles []string
}

// RunMetadata carries the safe, non-sensitive run metadata surfaced through
// SARIF run properties.
type RunMetadata struct {
	EvidenceSchemaVersion string
	RunID                 string
	BaseCommit            string
	HeadCommit            string
	OverallStatus         string
	PolicyStatus          string
}

// GenerateConfig configures a single SARIF generation request.
type GenerateConfig struct {
	EvidencePath string
	OutputPath   string
}

// Summary is the concise JSON summary the CLI prints to stdout.
type Summary struct {
	Status       string `json:"status"`
	EvidencePath string `json:"evidence_path"`
	OutputPath   string `json:"output_path"`
	WarningCount int    `json:"warning_count"`
	ErrorCount   int    `json:"error_count"`
	ResultCount  int    `json:"result_count"`
}

type evidenceDocument struct {
	SchemaVersion string `json:"schema_version"`
	RunID         string `json:"run_id"`
	Status        string `json:"status"`
	BaseRevision  string `json:"base_revision"`
	HeadRevision  string `json:"head_revision"`
	Provenance    struct {
		ResolvedBaseCommit string `json:"resolved_base_commit"`
		ResolvedHeadCommit string `json:"resolved_head_commit"`
	} `json:"provenance"`
	Policy struct {
		Status   string             `json:"status"`
		Findings []policyFindingDoc `json:"findings"`
	} `json:"policy"`
}

type policyFindingDoc struct {
	RuleID        string   `json:"rule_id"`
	Severity      string   `json:"severity"`
	Message       string   `json:"message"`
	AffectedFiles []string `json:"affected_files"`
}

// Generate loads a PatchProof evidence JSON file, converts its deterministic
// policy findings into a SARIF 2.1.0 report, and atomically writes the
// report to cfg.OutputPath. It returns a summary describing the outcome
// regardless of success, and a non-nil error when generation failed.
func Generate(cfg GenerateConfig) (Summary, error) {
	summary := Summary{
		Status:       StatusGenerationFailed,
		EvidencePath: cfg.EvidencePath,
		OutputPath:   cfg.OutputPath,
	}

	if strings.TrimSpace(cfg.EvidencePath) == "" {
		return summary, fmt.Errorf("--evidence is required")
	}
	if strings.TrimSpace(cfg.OutputPath) == "" {
		return summary, fmt.Errorf("--output is required")
	}

	data, err := os.ReadFile(cfg.EvidencePath)
	if err != nil {
		if os.IsNotExist(err) {
			return summary, fmt.Errorf("missing evidence file: %s", cfg.EvidencePath)
		}
		return summary, fmt.Errorf("read evidence file: %w", err)
	}

	var doc evidenceDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return summary, fmt.Errorf("malformed evidence JSON: %w", err)
	}
	if !supportedSchemaVersions[doc.SchemaVersion] {
		return summary, fmt.Errorf("unsupported evidence schema version %q", doc.SchemaVersion)
	}

	findings := make([]Finding, 0, len(doc.Policy.Findings))
	for _, finding := range doc.Policy.Findings {
		findings = append(findings, Finding{
			RuleID:        finding.RuleID,
			Severity:      finding.Severity,
			Message:       finding.Message,
			AffectedFiles: finding.AffectedFiles,
		})
	}

	log, err := BuildLog(findings, runMetadataFromDocument(doc))
	if err != nil {
		return summary, err
	}

	if err := writeAtomic(cfg.OutputPath, log); err != nil {
		return summary, err
	}

	results := log.Runs[0].Results
	summary.Status = StatusGenerated
	summary.ResultCount = len(results)
	for _, result := range results {
		switch result.Level {
		case LevelWarning:
			summary.WarningCount++
		case LevelError:
			summary.ErrorCount++
		}
	}
	return summary, nil
}

func runMetadataFromDocument(doc evidenceDocument) RunMetadata {
	base := strings.TrimSpace(doc.Provenance.ResolvedBaseCommit)
	if base == "" {
		base = strings.TrimSpace(doc.BaseRevision)
	}
	head := strings.TrimSpace(doc.Provenance.ResolvedHeadCommit)
	if head == "" {
		head = strings.TrimSpace(doc.HeadRevision)
	}
	return RunMetadata{
		EvidenceSchemaVersion: doc.SchemaVersion,
		RunID:                 doc.RunID,
		BaseCommit:            base,
		HeadCommit:            head,
		OverallStatus:         doc.Status,
		PolicyStatus:          doc.Policy.Status,
	}
}

// BuildLog converts deterministic policy findings and safe run metadata into
// a valid SARIF 2.1.0 log with exactly one run.
func BuildLog(findings []Finding, meta RunMetadata) (Log, error) {
	results := []Result{}
	ruleLevels := map[string]string{}

	for _, finding := range findings {
		level, err := severityToLevel(finding.Severity)
		if err != nil {
			return Log{}, err
		}
		if _, seen := ruleLevels[finding.RuleID]; !seen {
			ruleLevels[finding.RuleID] = level
		}
		message := Message{Text: finding.Message}

		if len(finding.AffectedFiles) == 0 {
			results = append(results, Result{RuleID: finding.RuleID, Level: level, Message: message})
			continue
		}

		seenFiles := map[string]bool{}
		for _, raw := range finding.AffectedFiles {
			cleaned, err := sanitizeAffectedFile(raw)
			if err != nil {
				return Log{}, err
			}
			if seenFiles[cleaned] {
				continue
			}
			seenFiles[cleaned] = true
			results = append(results, Result{
				RuleID:  finding.RuleID,
				Level:   level,
				Message: message,
				Locations: []Location{{
					PhysicalLocation: PhysicalLocation{
						ArtifactLocation: ArtifactLocation{URI: toArtifactURI(cleaned)},
					},
				}},
			})
		}
	}

	sortResults(results)

	rules := make([]ReportingDescriptor, 0, len(ruleLevels))
	ruleIDs := make([]string, 0, len(ruleLevels))
	for ruleID := range ruleLevels {
		ruleIDs = append(ruleIDs, ruleID)
	}
	sort.Strings(ruleIDs)
	for _, ruleID := range ruleIDs {
		rules = append(rules, reportingDescriptorFor(ruleID, ruleLevels[ruleID]))
	}

	run := Run{
		Tool: Tool{
			Driver: ToolComponent{
				Name:           ToolName,
				InformationURI: ToolInformationURI,
				Rules:          rules,
			},
		},
		Results: results,
		Properties: map[string]any{
			"patchproof_evidence_schema_version": meta.EvidenceSchemaVersion,
			"patchproof_run_id":                  meta.RunID,
			"patchproof_resolved_base_commit":    meta.BaseCommit,
			"patchproof_resolved_head_commit":    meta.HeadCommit,
			"patchproof_status":                  meta.OverallStatus,
			"patchproof_policy_status":           meta.PolicyStatus,
		},
	}

	return Log{
		Schema:  SchemaURI,
		Version: Version,
		Runs:    []Run{run},
	}, nil
}

func severityToLevel(severity string) (string, error) {
	switch severity {
	case "warning":
		return LevelWarning, nil
	case "error":
		return LevelError, nil
	default:
		return "", fmt.Errorf("unsupported policy finding severity %q", severity)
	}
}

func reportingDescriptorFor(ruleID, level string) ReportingDescriptor {
	if catalogEntry, ok := ruleCatalog[ruleID]; ok {
		return ReportingDescriptor{
			ID:                   ruleID,
			Name:                 catalogEntry.Name,
			ShortDescription:     MultiformatMessage{Text: catalogEntry.ShortDescription},
			FullDescription:      MultiformatMessage{Text: catalogEntry.FullDescription},
			DefaultConfiguration: ReportingConfiguration{Level: level},
		}
	}
	return ReportingDescriptor{
		ID:                   ruleID,
		Name:                 ruleID,
		ShortDescription:     MultiformatMessage{Text: fmt.Sprintf("PatchProof policy rule %q.", ruleID)},
		FullDescription:      MultiformatMessage{Text: fmt.Sprintf("PatchProof deterministic policy finding for rule identifier %q.", ruleID)},
		DefaultConfiguration: ReportingConfiguration{Level: level},
	}
}

func sortResults(results []Result) {
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].RuleID != results[j].RuleID {
			return results[i].RuleID < results[j].RuleID
		}
		uriI, uriJ := resultURI(results[i]), resultURI(results[j])
		if uriI != uriJ {
			return uriI < uriJ
		}
		return results[i].Message.Text < results[j].Message.Text
	})
}

func resultURI(result Result) string {
	if len(result.Locations) == 0 {
		return ""
	}
	return result.Locations[0].PhysicalLocation.ArtifactLocation.URI
}

// sanitizeAffectedFile normalizes an affected-file path recorded in evidence
// into a safe, repository-relative, forward-slash path. It rejects absolute
// paths (Unix and Windows), home-directory shorthand, and paths that
// traverse outside the repository.
func sanitizeAffectedFile(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("unsafe affected file path %q: path is empty", raw)
	}
	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("unsafe affected file path %q: absolute paths are not allowed", raw)
	}
	if driveLetterPattern.MatchString(normalized) {
		return "", fmt.Errorf("unsafe affected file path %q: absolute paths are not allowed", raw)
	}
	if strings.HasPrefix(normalized, "~") {
		return "", fmt.Errorf("unsafe affected file path %q: home-directory paths are not allowed", raw)
	}

	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == "" {
		return "", fmt.Errorf("unsafe affected file path %q: path is empty after normalization", raw)
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("unsafe affected file path %q: path traversal is not allowed", raw)
	}
	if strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("unsafe affected file path %q: absolute paths are not allowed", raw)
	}
	return cleaned, nil
}

// toArtifactURI percent-encodes each path segment so the result is a valid
// SARIF artifactLocation.uri, while preserving forward slashes as segment
// separators.
func toArtifactURI(cleanedPath string) string {
	segments := strings.Split(cleanedPath, "/")
	encoded := make([]string, len(segments))
	for index, segment := range segments {
		encoded[index] = url.PathEscape(segment)
	}
	return strings.Join(encoded, "/")
}

func writeAtomic(outputPath string, log Log) error {
	if info, err := os.Stat(outputPath); err == nil && info.IsDir() {
		return fmt.Errorf("output path is a directory: %s", outputPath)
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("stat output path: %w", err)
	}

	dir := filepath.Dir(outputPath)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	tempFile, err := os.CreateTemp(dir, "patchproof-sarif-*.json")
	if err != nil {
		return fmt.Errorf("create temporary SARIF file: %w", err)
	}
	tempPath := tempFile.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()

	encoder := json.NewEncoder(tempFile)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(log); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("write SARIF report: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temporary SARIF file: %w", err)
	}
	if err := os.Rename(tempPath, outputPath); err != nil {
		return fmt.Errorf("replace SARIF file: %w", err)
	}
	return nil
}
