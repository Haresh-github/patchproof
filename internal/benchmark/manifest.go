// Package benchmark implements a reproducible benchmark and seeded scenario
// suite for PatchProof. It runs the existing verify (and sign/verify-signature)
// workflows as subprocesses against small, self-contained fixture
// repositories with known-good and known-bad changes, compares the actual
// results against expectations declared in a manifest file, and produces
// JSON and Markdown reports.
package benchmark

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// ManifestSchemaVersion is the only manifest schema version accepted by
// LoadManifest and ParseManifest.
const ManifestSchemaVersion = "1.0"

// Scenario kinds.
const (
	// KindVerify exercises the existing "verify" workflow against a
	// base/head Git fixture. This is the default kind.
	KindVerify = "verify"
	// KindSigningTamper exercises the existing "sign" and
	// "verify-signature" workflows against a static evidence fixture that
	// is tampered with after signing.
	KindSigningTamper = "signing_tamper"
)

// Scenario categories.
const (
	CategorySafe   = "safe"
	CategoryUnsafe = "unsafe"
)

// Expected declares the outcome a scenario must produce for the benchmark
// suite to consider it passing. Fields left empty (or, for
// FindingRuleIDs, nil/empty) are not checked.
type Expected struct {
	OverallStatus            string   `json:"overall_status"`
	VerificationStatus       string   `json:"verification_status,omitempty"`
	PolicyStatus             string   `json:"policy_status,omitempty"`
	RuntimeObservationStatus string   `json:"runtime_observation_status,omitempty"`
	FindingRuleIDs           []string `json:"finding_rule_ids,omitempty"`
	FullTestFallbackExpected bool     `json:"full_test_fallback_expected,omitempty"`
}

// Scenario describes a single benchmark scenario: a harmless, self-contained
// repository fixture, how PatchProof should be invoked against it, and the
// outcome that invocation is expected to produce.
type Scenario struct {
	ID             string   `json:"id"`
	Description    string   `json:"description"`
	Category       string   `json:"category"`
	Kind           string   `json:"kind,omitempty"`
	Fixture        string   `json:"fixture,omitempty"`
	Command        string   `json:"command,omitempty"`
	AutoTestGo     bool     `json:"auto_test_go,omitempty"`
	Policy         string   `json:"policy,omitempty"`
	Timeout        string   `json:"timeout,omitempty"`
	ObserveRuntime bool     `json:"observe_runtime,omitempty"`
	RequiresTools  []string `json:"requires_tools,omitempty"`
	Expected       Expected `json:"expected"`
}

// Manifest is the top-level benchmark manifest document.
type Manifest struct {
	SchemaVersion string     `json:"schema_version"`
	Scenarios     []Scenario `json:"scenarios"`
}

// LoadManifest reads and parses a manifest JSON file from disk.
func LoadManifest(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Manifest{}, fmt.Errorf("manifest file %q does not exist", path)
		}
		return Manifest{}, fmt.Errorf("read manifest file: %w", err)
	}
	return ParseManifest(data)
}

// ParseManifest parses and validates manifest JSON content.
func ParseManifest(data []byte) (Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("parse manifest JSON: %w", err)
	}
	if err := manifest.Validate(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// Validate checks the manifest schema version and every scenario definition,
// including duplicate scenario IDs.
func (m Manifest) Validate() error {
	if strings.TrimSpace(m.SchemaVersion) == "" {
		return fmt.Errorf("manifest schema_version is required")
	}
	if m.SchemaVersion != ManifestSchemaVersion {
		return fmt.Errorf("unsupported manifest schema version %q", m.SchemaVersion)
	}
	if len(m.Scenarios) == 0 {
		return fmt.Errorf("manifest must define at least one scenario")
	}
	seen := make(map[string]struct{}, len(m.Scenarios))
	for index, scenario := range m.Scenarios {
		if err := scenario.validate(index); err != nil {
			return err
		}
		if _, exists := seen[scenario.ID]; exists {
			return fmt.Errorf("duplicate scenario id %q", scenario.ID)
		}
		seen[scenario.ID] = struct{}{}
	}
	return nil
}

func (s Scenario) validate(index int) error {
	if strings.TrimSpace(s.ID) == "" {
		return fmt.Errorf("scenario %d: id is required", index)
	}
	if strings.TrimSpace(s.Description) == "" {
		return fmt.Errorf("scenario %q: description is required", s.ID)
	}
	if s.Category != CategorySafe && s.Category != CategoryUnsafe {
		return fmt.Errorf("scenario %q: category must be %q or %q", s.ID, CategorySafe, CategoryUnsafe)
	}
	kind := s.effectiveKind()
	if kind != KindVerify && kind != KindSigningTamper {
		return fmt.Errorf("scenario %q: unsupported kind %q", s.ID, s.Kind)
	}
	if kind == KindVerify && strings.TrimSpace(s.Fixture) == "" {
		return fmt.Errorf("scenario %q: fixture is required for kind %q", s.ID, kind)
	}
	if kind == KindSigningTamper && strings.TrimSpace(s.Fixture) == "" {
		return fmt.Errorf("scenario %q: fixture is required for kind %q", s.ID, kind)
	}
	if s.AutoTestGo && strings.TrimSpace(s.Command) != "" {
		return fmt.Errorf("scenario %q: command and auto_test_go are mutually exclusive", s.ID)
	}
	if strings.TrimSpace(s.Timeout) != "" {
		if _, err := time.ParseDuration(s.Timeout); err != nil {
			return fmt.Errorf("scenario %q: invalid timeout %q: %w", s.ID, s.Timeout, err)
		}
	}
	if strings.TrimSpace(s.Expected.OverallStatus) == "" {
		return fmt.Errorf("scenario %q: expected.overall_status is required", s.ID)
	}
	return nil
}

func (s Scenario) effectiveKind() string {
	if strings.TrimSpace(s.Kind) == "" {
		return KindVerify
	}
	return s.Kind
}
