package benchmark

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestSanitizeTextRedactsHomeDirectory(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		t.Skip("no home directory available in this environment")
	}
	got := SanitizeText("error reading " + home + "/secret.txt")
	if strings.Contains(got, home) {
		t.Fatalf("SanitizeText result still contains the home directory: %q", got)
	}
	if !strings.Contains(got, "~/secret.txt") {
		t.Fatalf("SanitizeText result = %q, want it to contain \"~/secret.txt\"", got)
	}
}

func TestSanitizeTextRedactsPEMBlock(t *testing.T) {
	input := "before\n-----BEGIN PRIVATE KEY-----\nMIIBVQIBADANBgkqhkiG\n-----END PRIVATE KEY-----\nafter"
	got := SanitizeText(input)
	if strings.Contains(got, "MIIBVQIBADANBgkqhkiG") {
		t.Fatalf("SanitizeText result still contains key material: %q", got)
	}
	if !strings.Contains(got, "[REDACTED_KEY]") {
		t.Fatalf("SanitizeText result = %q, want it to contain [REDACTED_KEY]", got)
	}
}

func TestSanitizeTextRedactsEnvAssignments(t *testing.T) {
	input := "AWS_SECRET_ACCESS_KEY=abcd1234\nsome other text"
	got := SanitizeText(input)
	if strings.Contains(got, "abcd1234") {
		t.Fatalf("SanitizeText result still contains the secret value: %q", got)
	}
	if !strings.Contains(got, "[REDACTED_ENV]") {
		t.Fatalf("SanitizeText result = %q, want it to contain [REDACTED_ENV]", got)
	}
}

func TestSanitizeTextTruncatesLongText(t *testing.T) {
	got := SanitizeText(strings.Repeat("a", maxSanitizedTextLength*2))
	if len(got) > maxSanitizedTextLength+len("...(truncated)") {
		t.Fatalf("SanitizeText result length = %d, want it bounded", len(got))
	}
	if !strings.HasSuffix(got, "...(truncated)") {
		t.Fatalf("SanitizeText result = %q, want it to end with the truncation marker", got)
	}
}

func TestSanitizeErrorNil(t *testing.T) {
	if got := SanitizeError(nil); got != "" {
		t.Fatalf("SanitizeError(nil) = %q, want an empty string", got)
	}
}

func TestSanitizeErrorAppliesSameRedactions(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		t.Skip("no home directory available in this environment")
	}
	got := SanitizeError(errors.New("failed to open " + home + "/id_ed25519"))
	if strings.Contains(got, home) {
		t.Fatalf("SanitizeError result still contains the home directory: %q", got)
	}
}
