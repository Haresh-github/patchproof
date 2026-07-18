package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	SchemaVersion   = "1.0"
	SchemaVersion12 = "1.2"
)

type Config struct {
	SchemaVersion             string             `json:"schema_version"`
	MaxChangedFiles           int                `json:"max_changed_files,omitempty"`
	DenyPathRegexes           []string           `json:"deny_path_regexes,omitempty"`
	RequireTestChange         *RequireTestChange `json:"require_test_change,omitempty"`
	RequireVerificationPassed bool               `json:"require_verification_passed,omitempty"`
}

type RequireTestChange struct {
	Enabled           bool     `json:"enabled"`
	SourcePathRegexes []string `json:"source_path_regexes,omitempty"`
	TestPathRegexes   []string `json:"test_path_regexes,omitempty"`
	Severity          string   `json:"severity,omitempty"`
}

type Finding struct {
	RuleID        string   `json:"rule_id"`
	Severity      string   `json:"severity"`
	Message       string   `json:"message"`
	AffectedFiles []string `json:"affected_files"`
}

type EvalResult struct {
	Status       string    `json:"status"`
	WarningCount int       `json:"warning_count"`
	ErrorCount   int       `json:"error_count"`
	Findings     []Finding `json:"findings"`
	EvaluatedAt  string    `json:"evaluated_at"`
}

func LoadFile(path string) (Config, error) {
	if strings.TrimSpace(path) == "" {
		return Config{}, fmt.Errorf("policy file is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Config{}, fmt.Errorf("policy file %q does not exist", path)
		}
		return Config{}, fmt.Errorf("read policy file: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse policy JSON: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.SchemaVersion) == "" {
		return fmt.Errorf("policy schema_version is required")
	}
	if c.SchemaVersion != "1.0" {
		return fmt.Errorf("unsupported policy schema version %q", c.SchemaVersion)
	}
	if c.MaxChangedFiles < 0 {
		return fmt.Errorf("max_changed_files must be non-negative")
	}
	if c.RequireTestChange != nil {
		if c.RequireTestChange.Severity != "" && c.RequireTestChange.Severity != "warning" && c.RequireTestChange.Severity != "error" {
			return fmt.Errorf("require_test_change.severity must be warning or error")
		}
		for _, pattern := range c.RequireTestChange.SourcePathRegexes {
			if _, err := regexp.Compile(pattern); err != nil {
				return fmt.Errorf("invalid source regex %q: %w", pattern, err)
			}
		}
		for _, pattern := range c.RequireTestChange.TestPathRegexes {
			if _, err := regexp.Compile(pattern); err != nil {
				return fmt.Errorf("invalid test regex %q: %w", pattern, err)
			}
		}
	}
	for _, pattern := range c.DenyPathRegexes {
		if _, err := regexp.Compile(pattern); err != nil {
			return fmt.Errorf("invalid deny path regex %q: %w", pattern, err)
		}
	}
	return nil
}

func (c Config) Normalize() (map[string]any, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	result := map[string]any{
		"schema_version":              c.SchemaVersion,
		"max_changed_files":           c.MaxChangedFiles,
		"deny_path_regexes":           cloneAndSortStrings(c.DenyPathRegexes),
		"require_verification_passed": c.RequireVerificationPassed,
	}
	if c.RequireTestChange != nil {
		result["require_test_change"] = map[string]any{
			"enabled":             c.RequireTestChange.Enabled,
			"source_path_regexes": cloneAndSortStrings(c.RequireTestChange.SourcePathRegexes),
			"test_path_regexes":   cloneAndSortStrings(c.RequireTestChange.TestPathRegexes),
			"severity":            c.RequireTestChange.Severity,
		}
	} else {
		result["require_test_change"] = nil
	}
	return result, nil
}

func ConfigFromNormalized(normalized map[string]any) (Config, error) {
	if len(normalized) == 0 {
		return Config{}, nil
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func HashNormalizedConfiguration(normalized map[string]any) string {
	if len(normalized) == 0 {
		return ""
	}
	payload, err := json.Marshal(normalized)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func (c Config) Evaluate(changedFiles []string, verificationStatus string) (EvalResult, error) {
	if c.SchemaVersion == "" {
		return EvalResult{Status: "not_configured", EvaluatedAt: time.Now().UTC().Format(time.RFC3339Nano)}, nil
	}
	if err := c.Validate(); err != nil {
		return EvalResult{}, err
	}

	result := EvalResult{Status: "passed", EvaluatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if c.MaxChangedFiles > 0 && len(changedFiles) > c.MaxChangedFiles {
		result.addFinding("max_changed_files", "error", fmt.Sprintf("changed files %d exceeds maximum %d", len(changedFiles), c.MaxChangedFiles), changedFiles)
	}
	for _, pattern := range c.DenyPathRegexes {
		for _, path := range changedFiles {
			if matched, err := regexp.MatchString(pattern, path); err == nil && matched {
				result.addFinding("deny_path_regex", "error", fmt.Sprintf("path %q matches denied pattern %q", path, pattern), []string{path})
			}
		}
	}
	if c.RequireTestChange != nil && c.RequireTestChange.Enabled {
		sourceChanged := false
		testChanged := false
		for _, path := range changedFiles {
			for _, pattern := range c.RequireTestChange.SourcePathRegexes {
				if matched, err := regexp.MatchString(pattern, path); err == nil && matched {
					sourceChanged = true
					break
				}
			}
			for _, pattern := range c.RequireTestChange.TestPathRegexes {
				if matched, err := regexp.MatchString(pattern, path); err == nil && matched {
					testChanged = true
					break
				}
			}
		}
		if sourceChanged && !testChanged {
			severity := c.RequireTestChange.Severity
			if severity == "" {
				severity = "warning"
			}
			result.addFinding("require_test_change", severity, "source files changed without a matching test-file change", changedFiles)
		}
	}
	if c.RequireVerificationPassed {
		if verificationStatus != "passed" {
			result.addFinding("require_verification_passed", "error", "verification did not pass", nil)
		}
	}
	result.finalizeStatus()
	return result, nil
}

func (r *EvalResult) addFinding(ruleID, severity, message string, affectedFiles []string) {
	if severity != "warning" && severity != "error" {
		severity = "error"
	}
	if severity == "warning" {
		r.WarningCount++
	} else {
		r.ErrorCount++
	}
	r.Findings = append(r.Findings, Finding{RuleID: ruleID, Severity: severity, Message: message, AffectedFiles: affectedFiles})
}

func (r *EvalResult) finalizeStatus() {
	switch {
	case r.ErrorCount > 0:
		r.Status = "failed"
	case r.WarningCount > 0:
		r.Status = "passed_with_warnings"
	default:
		r.Status = "passed"
	}
}

func cloneAndSortStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	cloned := append([]string(nil), values...)
	sort.Strings(cloned)
	return cloned
}
