package signing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSignKeyBasedArguments(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	bundlePath := filepath.Join(t.TempDir(), "bundle.sigstore.json")
	keyPath := filepath.Join(t.TempDir(), "cosign.key")
	result, args, err := runSignWithFakeCosign(t, signSuccessBody(), SignConfig{EvidencePath: evidencePath, BundlePath: bundlePath, KeyPath: keyPath, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Sign returned error: %v", err)
	}
	if result.Status != StatusSigned {
		t.Fatalf("status = %q, want %q", result.Status, StatusSigned)
	}
	assertArgs(t, args, []string{"sign-blob", "--key", keyPath, "--bundle", bundlePath, "--yes", evidencePath})
}

func TestSignKeylessArguments(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	bundlePath := filepath.Join(t.TempDir(), "bundle.sigstore.json")
	result, args, err := runSignWithFakeCosign(t, signSuccessBody(), SignConfig{EvidencePath: evidencePath, BundlePath: bundlePath, Keyless: true, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Sign returned error: %v", err)
	}
	if result.Status != StatusSigned {
		t.Fatalf("status = %q, want %q", result.Status, StatusSigned)
	}
	assertArgs(t, args, []string{"sign-blob", "--bundle", bundlePath, "--yes", evidencePath})
}

func TestVerifyKeyBasedArguments(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	bundlePath := filepath.Join(t.TempDir(), "bundle.sigstore.json")
	keyPath := filepath.Join(t.TempDir(), "cosign.pub")
	result, args, err := runVerifyWithFakeCosign(t, verifySuccessBody(), VerifyConfig{EvidencePath: evidencePath, BundlePath: bundlePath, KeyPath: keyPath, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Verify returned error: %v", err)
	}
	if result.Status != StatusValid {
		t.Fatalf("status = %q, want %q", result.Status, StatusValid)
	}
	assertArgs(t, args, []string{"verify-blob", evidencePath, "--bundle", bundlePath, "--key", keyPath})
}

func TestVerifyIdentityBasedArguments(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	bundlePath := filepath.Join(t.TempDir(), "bundle.sigstore.json")
	identity := "https://github.com/Haresh-github/patchproof/.github/workflows/sign-evidence.yml@refs/heads/main"
	issuer := "https://token.actions.githubusercontent.com"
	result, args, err := runVerifyWithFakeCosign(t, verifySuccessBody(), VerifyConfig{EvidencePath: evidencePath, BundlePath: bundlePath, CertificateIdentity: identity, CertificateOIDCIssuer: issuer, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Verify returned error: %v", err)
	}
	if result.Status != StatusValid {
		t.Fatalf("status = %q, want %q", result.Status, StatusValid)
	}
	assertArgs(t, args, []string{"verify-blob", evidencePath, "--bundle", bundlePath, "--certificate-identity", identity, "--certificate-oidc-issuer", issuer})
}

func TestSignRejectsConflictingModes(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	_, err := Sign(context.Background(), SignConfig{EvidencePath: evidencePath, BundlePath: filepath.Join(t.TempDir(), "bundle.sigstore.json"), KeyPath: filepath.Join(t.TempDir(), "cosign.key"), Keyless: true, Timeout: time.Second})
	if err == nil {
		t.Fatal("expected conflicting signing mode error")
	}
	if !strings.Contains(err.Error(), "select only one signing mode") {
		t.Fatalf("error = %v, want conflicting signing mode", err)
	}
}

func TestVerifyRejectsIncompleteModes(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	_, err := Verify(context.Background(), VerifyConfig{EvidencePath: evidencePath, BundlePath: filepath.Join(t.TempDir(), "bundle.sigstore.json"), CertificateIdentity: "identity-only", Timeout: time.Second})
	if err == nil {
		t.Fatal("expected incomplete verification mode error")
	}
	if !strings.Contains(err.Error(), "both --certificate-identity and --certificate-oidc-issuer are required") {
		t.Fatalf("error = %v, want incomplete verification mode", err)
	}
}

func TestSignRejectsMissingEvidence(t *testing.T) {
	_, err := Sign(context.Background(), SignConfig{EvidencePath: filepath.Join(t.TempDir(), "missing.json"), BundlePath: filepath.Join(t.TempDir(), "bundle.sigstore.json"), Keyless: true, Timeout: time.Second})
	if err == nil {
		t.Fatal("expected missing evidence error")
	}
	if !strings.Contains(err.Error(), "missing evidence file") {
		t.Fatalf("error = %v, want missing evidence file", err)
	}
}

func TestSignRejectsInvalidBundlePath(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	_, err := Sign(context.Background(), SignConfig{EvidencePath: evidencePath, BundlePath: t.TempDir(), Keyless: true, Timeout: time.Second})
	if err == nil {
		t.Fatal("expected bundle directory error")
	}
	if !strings.Contains(err.Error(), "bundle path is a directory") {
		t.Fatalf("error = %v, want bundle path is a directory", err)
	}
}

func TestSignRejectsMissingCosignBinary(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	t.Setenv("PATH", filepath.Join(t.TempDir(), "empty"))
	result, err := Sign(context.Background(), SignConfig{EvidencePath: evidencePath, BundlePath: filepath.Join(t.TempDir(), "bundle.sigstore.json"), Keyless: true, Timeout: time.Second})
	if err == nil {
		t.Fatal("expected missing cosign binary error")
	}
	if result.Status != StatusSigningFailed {
		t.Fatalf("status = %q, want %q", result.Status, StatusSigningFailed)
	}
	if !strings.Contains(err.Error(), "cosign is not available") {
		t.Fatalf("error = %v, want cosign unavailable", err)
	}
}

func TestVerifyRejectsMissingCosignBinary(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	t.Setenv("PATH", filepath.Join(t.TempDir(), "empty"))
	result, err := Verify(context.Background(), VerifyConfig{EvidencePath: evidencePath, BundlePath: filepath.Join(t.TempDir(), "bundle.sigstore.json"), KeyPath: filepath.Join(t.TempDir(), "cosign.pub"), Timeout: time.Second})
	if err == nil {
		t.Fatal("expected missing cosign binary error")
	}
	if result.Status != StatusVerificationError {
		t.Fatalf("status = %q, want %q", result.Status, StatusVerificationError)
	}
	if !strings.Contains(err.Error(), "cosign is not available") {
		t.Fatalf("error = %v, want cosign unavailable", err)
	}
}

func TestSignTimeoutBehavior(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	binDir, argsFile := installFakeCosign(t, signTimeoutBody())
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COSIGN_ARGS_FILE", argsFile)
	result, err := Sign(context.Background(), SignConfig{EvidencePath: evidencePath, BundlePath: filepath.Join(t.TempDir(), "bundle.sigstore.json"), Keyless: true, Timeout: 100 * time.Millisecond})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if result.Status != StatusTimedOut {
		t.Fatalf("status = %q, want %q", result.Status, StatusTimedOut)
	}
}

func TestEvidenceSHA256Generation(t *testing.T) {
	contents := "evidence bytes\n"
	evidencePath := writeTempFile(t, "evidence.json", contents)
	bundlePath := filepath.Join(t.TempDir(), "bundle.sigstore.json")
	result, _, err := runSignWithFakeCosign(t, signSuccessBody(), SignConfig{EvidencePath: evidencePath, BundlePath: bundlePath, Keyless: true, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Sign returned error: %v", err)
	}
	sum := sha256.Sum256([]byte(contents))
	if result.EvidenceSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha256 = %q, want %q", result.EvidenceSHA256, hex.EncodeToString(sum[:]))
	}
}

func TestPathsContainingSpaces(t *testing.T) {
	root := t.TempDir()
	evidencePath := writeTempFile(t, filepath.Join("evidence dir", "evidence file.json"), "{\"a\":1}\n")
	bundlePath := filepath.Join(root, "bundle dir", "bundle file.sigstore.json")
	keyPath := filepath.Join(root, "key dir", "cosign key.pem")
	if err := os.MkdirAll(filepath.Dir(bundlePath), 0o755); err != nil {
		t.Fatalf("mkdir bundle dir: %v", err)
	}
	result, args, err := runSignWithFakeCosign(t, signSuccessBody(), SignConfig{EvidencePath: evidencePath, BundlePath: bundlePath, KeyPath: keyPath, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Sign returned error: %v", err)
	}
	if result.Status != StatusSigned {
		t.Fatalf("status = %q, want signed", result.Status)
	}
	assertArgs(t, args, []string{"sign-blob", "--key", keyPath, "--bundle", bundlePath, "--yes", evidencePath})
}

func TestSuccessfulFakeCosignExecution(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	result, _, err := runSignWithFakeCosign(t, signSuccessBody(), SignConfig{EvidencePath: evidencePath, BundlePath: filepath.Join(t.TempDir(), "bundle.sigstore.json"), Keyless: true, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Sign returned error: %v", err)
	}
	if result.Status != StatusSigned {
		t.Fatalf("status = %q, want signed", result.Status)
	}
}

func TestFailedFakeCosignExecution(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	result, _, err := runSignWithFakeCosign(t, signFailureBody(), SignConfig{EvidencePath: evidencePath, BundlePath: filepath.Join(t.TempDir(), "bundle.sigstore.json"), Keyless: true, Timeout: time.Second})
	if err == nil {
		t.Fatal("expected fake cosign failure")
	}
	if result.Status != StatusSigningFailed {
		t.Fatalf("status = %q, want %q", result.Status, StatusSigningFailed)
	}
}

func TestResultJSONMarshalsIndentedFields(t *testing.T) {
	result := Result{Status: StatusSigned, SigningMode: SigningModeKeyless, EvidencePath: "/tmp/evidence.json", BundlePath: "/tmp/bundle.sigstore.json", EvidenceSHA256: "abc", StartedAt: "2026-07-17T00:00:00Z", CompletedAt: "2026-07-17T00:00:01Z", Duration: "1s"}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	text := string(data)
	for _, want := range []string{`"status": "signed"`, `"signing_mode": "keyless"`, `"evidence_path": "/tmp/evidence.json"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("json = %q, want %q", text, want)
		}
	}
}

func TestVerifyIdentityModeErrorOnMissingIssuer(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	_, err := Verify(context.Background(), VerifyConfig{EvidencePath: evidencePath, BundlePath: filepath.Join(t.TempDir(), "bundle.sigstore.json"), CertificateIdentity: "identity", Timeout: time.Second})
	if err == nil {
		t.Fatal("expected missing issuer error")
	}
	if !strings.Contains(err.Error(), "both --certificate-identity and --certificate-oidc-issuer are required") {
		t.Fatalf("error = %v, want missing issuer error", err)
	}
}

func TestVerifyTamperedEvidenceFails(t *testing.T) {
	evidencePath := writeTempFile(t, "evidence.json", "{\"a\":1}\n")
	bundlePath := filepath.Join(t.TempDir(), "bundle.sigstore.json")
	_, _, err := runSignWithFakeCosign(t, signSuccessBody(), SignConfig{EvidencePath: evidencePath, BundlePath: bundlePath, Keyless: true, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Sign returned error: %v", err)
	}
	if err := os.WriteFile(evidencePath, []byte("{\"a\":2}\n"), 0o644); err != nil {
		t.Fatalf("tamper evidence: %v", err)
	}
	result, _, err := runVerifyWithFakeCosign(t, verifyFailureBody(), VerifyConfig{EvidencePath: evidencePath, BundlePath: bundlePath, KeyPath: filepath.Join(t.TempDir(), "cosign.pub"), Timeout: time.Second})
	if err == nil {
		t.Fatal("expected tampered evidence failure")
	}
	if result.Status != StatusInvalid {
		t.Fatalf("status = %q, want %q", result.Status, StatusInvalid)
	}
}

func runSignWithFakeCosign(t *testing.T, body string, cfg SignConfig) (Result, []string, error) {
	t.Helper()
	binDir, argsFile := installFakeCosign(t, body)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COSIGN_ARGS_FILE", argsFile)
	result, err := Sign(context.Background(), cfg)
	return result, readArgs(t, argsFile), err
}

func runVerifyWithFakeCosign(t *testing.T, body string, cfg VerifyConfig) (Result, []string, error) {
	t.Helper()
	binDir, argsFile := installFakeCosign(t, body)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COSIGN_ARGS_FILE", argsFile)
	result, err := Verify(context.Background(), cfg)
	return result, readArgs(t, argsFile), err
}

func installFakeCosign(t *testing.T, body string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := "#!/bin/sh\nset -eu\n: \"${COSIGN_ARGS_FILE:?COSIGN_ARGS_FILE must be set}\"\nprintf '%s\n' \"$@\" > \"$COSIGN_ARGS_FILE\"\n" + body
	path := filepath.Join(dir, "cosign")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake cosign: %v", err)
	}
	return dir, argsFile
}

func readArgs(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func writeTempFile(t *testing.T, relativePath, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), relativePath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	return path
}

func assertArgs(t *testing.T, actual, want []string) {
	t.Helper()
	if len(actual) != len(want) {
		t.Fatalf("args = %#v, want %#v", actual, want)
	}
	for index := range want {
		if actual[index] != want[index] {
			t.Fatalf("args = %#v, want %#v", actual, want)
		}
	}
}

func signSuccessBody() string {
	return `
case "$1" in
sign-blob)
	shift
	bundle=""
	while [ $# -gt 0 ]; do
		case "$1" in
			--bundle)
				bundle="$2"
				shift 2
				;;
			--key)
				shift 2
				;;
			--yes)
				shift
				;;
			*)
				evidence="$1"
				shift
				;;
		esac
	done
	: > "$bundle"
	exit 0
	;;
verify-blob)
	exit 0
	;;
*)
	exit 99
	;;
esac
`
}

func verifySuccessBody() string {
	return `
case "$1" in
verify-blob)
	exit 0
	;;
*)
	exit 99
	;;
esac
`
}

func signFailureBody() string {
	return `
case "$1" in
sign-blob)
	exit 23
	;;
*)
	exit 99
	;;
esac
`
}

func signTimeoutBody() string {
	return `
case "$1" in
sign-blob)
	sleep 2
	exit 0
	;;
*)
	exit 99
	;;
esac
`
}

func verifyFailureBody() string {
	return `
case "$1" in
verify-blob)
	exit 1
	;;
*)
	exit 99
	;;
esac
`
}
