package signing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	StatusSigned            = "signed"
	StatusSigningFailed     = "signing_failed"
	StatusTimedOut          = "timed_out"
	StatusValid             = "valid"
	StatusInvalid           = "invalid"
	StatusVerificationError = "verification_error"

	SigningModeKey     = "key"
	SigningModeKeyless = "keyless"

	VerificationModeKey      = "key"
	VerificationModeIdentity = "identity"
	defaultTimeout           = 2 * time.Minute
	cosignBinary             = "cosign"
)

type SignConfig struct {
	EvidencePath string
	BundlePath   string
	KeyPath      string
	Keyless      bool
	Timeout      time.Duration
}

type VerifyConfig struct {
	EvidencePath          string
	BundlePath            string
	KeyPath               string
	CertificateIdentity   string
	CertificateOIDCIssuer string
	Timeout               time.Duration
}

type Result struct {
	Status           string `json:"status"`
	SigningMode      string `json:"signing_mode,omitempty"`
	VerificationMode string `json:"verification_mode,omitempty"`
	EvidencePath     string `json:"evidence_path"`
	BundlePath       string `json:"bundle_path"`
	EvidenceSHA256   string `json:"evidence_sha256"`
	StartedAt        string `json:"started_at"`
	CompletedAt      string `json:"completed_at"`
	Duration         string `json:"duration"`
}

func Sign(ctx context.Context, cfg SignConfig) (Result, error) {
	startedAt := time.Now().UTC()
	result := Result{
		Status:       StatusSigningFailed,
		SigningMode:  signingMode(cfg.KeyPath, cfg.Keyless),
		EvidencePath: cfg.EvidencePath,
		BundlePath:   cfg.BundlePath,
		StartedAt:    startedAt.Format(time.RFC3339Nano),
		CompletedAt:  startedAt.Format(time.RFC3339Nano),
		Duration:     "0s",
	}

	if err := validateSignConfig(cfg); err != nil {
		return finalizeResult(result, StatusSigningFailed, startedAt), err
	}

	evidenceSHA256, err := sha256File(cfg.EvidencePath)
	if err != nil {
		return finalizeResult(result, StatusSigningFailed, startedAt), err
	}
	result.EvidenceSHA256 = evidenceSHA256

	commandCtx, cancel := commandContext(ctx, cfg.Timeout)
	defer cancel()

	args := []string{"sign-blob", "--bundle", cfg.BundlePath, "--yes"}
	if cfg.Keyless {
		result.SigningMode = SigningModeKeyless
	} else {
		result.SigningMode = SigningModeKey
		args = []string{"sign-blob", "--key", cfg.KeyPath, "--bundle", cfg.BundlePath, "--yes"}
	}
	args = append(args, cfg.EvidencePath)

	if err := runCosign(commandCtx, args...); err != nil {
		result = finalizeResult(result, classifySigningError(commandCtx, err), startedAt)
		return result, err
	}

	result.Status = StatusSigned
	return finalizeResult(result, StatusSigned, startedAt), nil
}

func Verify(ctx context.Context, cfg VerifyConfig) (Result, error) {
	startedAt := time.Now().UTC()
	result := Result{
		Status:       StatusVerificationError,
		EvidencePath: cfg.EvidencePath,
		BundlePath:   cfg.BundlePath,
		StartedAt:    startedAt.Format(time.RFC3339Nano),
		CompletedAt:  startedAt.Format(time.RFC3339Nano),
		Duration:     "0s",
	}

	mode, err := verificationMode(cfg.KeyPath, cfg.CertificateIdentity, cfg.CertificateOIDCIssuer)
	if err != nil {
		return finalizeResult(result, StatusVerificationError, startedAt), err
	}
	result.VerificationMode = mode

	if err := validateVerifyConfig(cfg); err != nil {
		return finalizeResult(result, StatusVerificationError, startedAt), err
	}

	evidenceSHA256, err := sha256File(cfg.EvidencePath)
	if err != nil {
		return finalizeResult(result, StatusVerificationError, startedAt), err
	}
	result.EvidenceSHA256 = evidenceSHA256

	commandCtx, cancel := commandContext(ctx, cfg.Timeout)
	defer cancel()

	args := []string{"verify-blob", cfg.EvidencePath, "--bundle", cfg.BundlePath}
	switch mode {
	case VerificationModeKey:
		args = append(args, "--key", cfg.KeyPath)
	case VerificationModeIdentity:
		args = append(args, "--certificate-identity", cfg.CertificateIdentity, "--certificate-oidc-issuer", cfg.CertificateOIDCIssuer)
	}

	if err := runCosign(commandCtx, args...); err != nil {
		result = finalizeResult(result, classifyVerificationError(commandCtx, err), startedAt)
		return result, err
	}

	result.Status = StatusValid
	return finalizeResult(result, StatusValid, startedAt), nil
}

func validateSignConfig(cfg SignConfig) error {
	if strings.TrimSpace(cfg.EvidencePath) == "" {
		return errors.New("--evidence is required")
	}
	if strings.TrimSpace(cfg.BundlePath) == "" {
		return errors.New("--bundle is required")
	}
	if cfg.Timeout <= 0 {
		return errors.New("--timeout must be greater than zero")
	}
	if err := validateEvidencePath(cfg.EvidencePath); err != nil {
		return err
	}
	if err := validateBundlePath(cfg.BundlePath); err != nil {
		return err
	}
	if pathEqual(cfg.EvidencePath, cfg.BundlePath) {
		return errors.New("evidence and bundle paths must be different")
	}
	switch {
	case strings.TrimSpace(cfg.KeyPath) != "" && cfg.Keyless:
		return errors.New("select only one signing mode: --key or --keyless")
	case strings.TrimSpace(cfg.KeyPath) == "" && !cfg.Keyless:
		return errors.New("select a signing mode with --key or --keyless")
	}
	return nil
}

func validateVerifyConfig(cfg VerifyConfig) error {
	if strings.TrimSpace(cfg.EvidencePath) == "" {
		return errors.New("--evidence is required")
	}
	if strings.TrimSpace(cfg.BundlePath) == "" {
		return errors.New("--bundle is required")
	}
	if cfg.Timeout <= 0 {
		return errors.New("--timeout must be greater than zero")
	}
	if err := validateEvidencePath(cfg.EvidencePath); err != nil {
		return err
	}
	if err := validateBundlePath(cfg.BundlePath); err != nil {
		return err
	}
	if pathEqual(cfg.EvidencePath, cfg.BundlePath) {
		return errors.New("evidence and bundle paths must be different")
	}
	modeSelected := strings.TrimSpace(cfg.KeyPath) != ""
	identitySelected := strings.TrimSpace(cfg.CertificateIdentity) != "" || strings.TrimSpace(cfg.CertificateOIDCIssuer) != ""
	if modeSelected && identitySelected {
		return errors.New("select either --key or --certificate-identity and --certificate-oidc-issuer")
	}
	if modeSelected {
		return nil
	}
	if strings.TrimSpace(cfg.CertificateIdentity) == "" && strings.TrimSpace(cfg.CertificateOIDCIssuer) == "" {
		return errors.New("select a verification mode with --key or --certificate-identity and --certificate-oidc-issuer")
	}
	if strings.TrimSpace(cfg.CertificateIdentity) == "" || strings.TrimSpace(cfg.CertificateOIDCIssuer) == "" {
		return errors.New("both --certificate-identity and --certificate-oidc-issuer are required")
	}
	return nil
}

func validateEvidencePath(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("missing evidence file: %s", path)
		}
		return fmt.Errorf("stat evidence file: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("evidence path is a directory: %s", path)
	}
	return nil
}

func validateBundlePath(path string) error {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return fmt.Errorf("bundle path is a directory: %s", path)
	}
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("stat bundle path: %w", err)
	}
	return nil
}

func sha256File(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read evidence file: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func signingMode(keyPath string, keyless bool) string {
	switch {
	case keyless:
		return SigningModeKeyless
	case strings.TrimSpace(keyPath) != "":
		return SigningModeKey
	default:
		return ""
	}
}

func verificationMode(keyPath, identity, issuer string) (string, error) {
	keySelected := strings.TrimSpace(keyPath) != ""
	identitySelected := strings.TrimSpace(identity) != ""
	issuerSelected := strings.TrimSpace(issuer) != ""
	switch {
	case keySelected && (identitySelected || issuerSelected):
		return "", errors.New("select either --key or --certificate-identity and --certificate-oidc-issuer")
	case keySelected:
		return VerificationModeKey, nil
	case identitySelected && issuerSelected:
		return VerificationModeIdentity, nil
	case identitySelected || issuerSelected:
		return "", errors.New("both --certificate-identity and --certificate-oidc-issuer are required")
	default:
		return "", errors.New("select a verification mode with --key or --certificate-identity and --certificate-oidc-issuer")
	}
}

func runCosign(ctx context.Context, args ...string) error {
	if _, err := exec.LookPath(cosignBinary); err != nil {
		return fmt.Errorf("cosign is not available: %w", err)
	}
	command := exec.CommandContext(ctx, cosignBinary, args...)
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	return nil
}

func classifySigningError(ctx context.Context, err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return StatusTimedOut
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return StatusTimedOut
	}
	if isLookupError(err) {
		return StatusSigningFailed
	}
	return StatusSigningFailed
}

func classifyVerificationError(ctx context.Context, err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return StatusTimedOut
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return StatusTimedOut
	}
	if isLookupError(err) {
		return StatusVerificationError
	}
	return StatusInvalid
}

func isLookupError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), exec.ErrNotFound.Error()) || strings.Contains(err.Error(), "executable file not found") || strings.Contains(err.Error(), "cosign is not available")
}

func finalizeResult(result Result, status string, startedAt time.Time) Result {
	completedAt := time.Now().UTC()
	result.Status = status
	result.StartedAt = startedAt.UTC().Format(time.RFC3339Nano)
	result.CompletedAt = completedAt.Format(time.RFC3339Nano)
	result.Duration = completedAt.Sub(startedAt).String()
	return result
}

func commandContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return context.WithTimeout(parent, timeout)
}

func pathEqual(left, right string) bool {
	if left == "" || right == "" {
		return false
	}
	return filepath.Clean(left) == filepath.Clean(right)
}
