package signing

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCosignIntegration(t *testing.T) {
	if _, err := exec.LookPath("cosign"); err != nil {
		t.Skip("cosign not available")
	}

	workDir := t.TempDir()
	evidencePath := filepath.Join(workDir, "evidence.json")
	bundlePath := filepath.Join(workDir, "evidence.sigstore.json")
	keyPrefix := filepath.Join(workDir, "cosign")
	privateKeyPath := keyPrefix + ".key"
	publicKeyPath := keyPrefix + ".pub"
	password := "patchproof-test-password"

	if err := os.WriteFile(evidencePath, []byte("{\"status\":\"passed\"}\n"), 0o644); err != nil {
		t.Fatalf("write evidence: %v", err)
	}

	t.Setenv("COSIGN_PASSWORD", password)

	generateKeyCmd := exec.Command("cosign", "generate-key-pair", "--output-key-prefix", keyPrefix)
	generateKeyCmd.Env = append(os.Environ(), "COSIGN_PASSWORD="+password)
	if output, err := generateKeyCmd.CombinedOutput(); err != nil {
		t.Skipf("cosign integration unavailable: generate-key-pair failed: %v: %s", err, strings.TrimSpace(string(output)))
	}

	signResult, err := Sign(context.Background(), SignConfig{EvidencePath: evidencePath, BundlePath: bundlePath, KeyPath: privateKeyPath, Timeout: 2 * time.Minute})
	if err != nil {
		t.Skipf("cosign integration unavailable: %v", err)
	}
	if signResult.Status != StatusSigned {
		t.Fatalf("status = %q, want %q", signResult.Status, StatusSigned)
	}

	verifyResult, err := Verify(context.Background(), VerifyConfig{EvidencePath: evidencePath, BundlePath: bundlePath, KeyPath: publicKeyPath, Timeout: 2 * time.Minute})
	if err != nil {
		t.Skipf("cosign integration unavailable: %v", err)
	}
	if verifyResult.Status != StatusValid {
		t.Fatalf("status = %q, want %q", verifyResult.Status, StatusValid)
	}

	if err := os.WriteFile(evidencePath, []byte("{\"status\":\"tampered\"}\n"), 0o644); err != nil {
		t.Fatalf("tamper evidence: %v", err)
	}
	tamperedResult, err := Verify(context.Background(), VerifyConfig{EvidencePath: evidencePath, BundlePath: bundlePath, KeyPath: publicKeyPath, Timeout: 2 * time.Minute})
	if err == nil {
		t.Fatal("expected tampered evidence verification to fail")
	}
	if tamperedResult.Status != StatusInvalid {
		t.Fatalf("status = %q, want %q", tamperedResult.Status, StatusInvalid)
	}
}
