package benchmark

import (
	"os"
	"regexp"
	"strings"
)

// maxSanitizedTextLength bounds the length of any sanitized text embedded in
// a benchmark report so that complete stdout/stderr output is never stored.
const maxSanitizedTextLength = 400

var (
	pemBlockPattern   = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]+-----.*?-----END [A-Z0-9 ]+-----`)
	straceLinePattern = regexp.MustCompile(`(?m)^\s*(?:\[pid\s+\d+\]\s*)?[A-Za-z_][A-Za-z0-9_]*\([^\n]*\)\s*=.*$`)
	envAssignmentLine = regexp.MustCompile(`(?m)^[A-Za-z_][A-Za-z0-9_]*=\S.*$`)
)

// SanitizeText removes information that must never appear in benchmark
// reports: the invoking user's home directory path, PEM-encoded key
// material, raw strace-style syscall trace lines, and shell-style
// environment-variable assignments. The result is bounded in length so that
// complete stdout/stderr content is never embedded in a report.
func SanitizeText(text string) string {
	sanitized := text
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		sanitized = strings.ReplaceAll(sanitized, home, "~")
	}
	sanitized = pemBlockPattern.ReplaceAllString(sanitized, "[REDACTED_KEY]")
	sanitized = straceLinePattern.ReplaceAllString(sanitized, "[REDACTED_TRACE_LINE]")
	sanitized = envAssignmentLine.ReplaceAllString(sanitized, "[REDACTED_ENV]")
	sanitized = strings.TrimSpace(sanitized)
	if len(sanitized) > maxSanitizedTextLength {
		sanitized = sanitized[:maxSanitizedTextLength] + "...(truncated)"
	}
	return sanitized
}

// SanitizeError returns a sanitized, bounded-length summary of err suitable
// for inclusion in a benchmark report. It returns an empty string for a nil
// error.
func SanitizeError(err error) string {
	if err == nil {
		return ""
	}
	return SanitizeText(err.Error())
}
