package runtimeobs

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"
)

// workspaceMountPath is the read-only mount point, inside the container,
// where the repository under verification is mounted (see
// runner.BaseDockerArgs).
const workspaceMountPath = "/workspace"

// systemPathCategories are the recognized non-workspace path buckets. Any
// path that does not fall under one of these is categorized as "other".
// Raw non-workspace paths are never stored; only the matching category
// name is retained.
var systemPathCategories = []string{"/etc", "/usr", "/lib", "/bin", "/proc", "/dev", "/tmp"}

// normalizeContainerPath cleans a container-internal path (as reported by
// strace) to a canonical, forward-slash form. It is used for executable
// paths, which are recorded verbatim (they are already container-internal,
// never host, paths).
func normalizeContainerPath(raw string) string {
	cleaned := path.Clean(strings.ReplaceAll(raw, "\\", "/"))
	if cleaned == "" {
		return raw
	}
	return cleaned
}

// classifyFilePath sanitizes a single file path observed via a file-access
// syscall and aggregates it into either workspaceCounts (as a repository-
// relative, forward-slash path) or categoryCounts (as one of the safe
// system path categories). Path traversal is rejected: any path that,
// after normalization, no longer resolves under /workspace is treated as a
// non-workspace path rather than a workspace file, so a traversal attempt
// can never produce a workspace-relative path that escapes the repository.
// Raw host absolute paths and the container's synthetic HOME
// (/tmp/home, bucketed under /tmp) are never stored verbatim.
func classifyFilePath(raw string, workspaceCounts, categoryCounts map[string]int) {
	cleaned := normalizeContainerPath(raw)
	if !path.IsAbs(cleaned) {
		// Relative paths (e.g. bare filenames from a syscall using an
		// open file descriptor as the base) carry no safe, stable
		// location information; bucket them as "other" rather than
		// guessing a workspace location.
		categoryCounts["other"]++
		return
	}

	if rel, ok := workspaceRelative(cleaned); ok {
		workspaceCounts[rel]++
		return
	}
	categoryCounts[categorize(cleaned)]++
}

// workspaceRelative returns the repository-relative, forward-slash form of
// cleaned if it resolves under /workspace, and false otherwise (including
// when a ".." traversal would otherwise escape /workspace).
func workspaceRelative(cleaned string) (string, bool) {
	if cleaned != workspaceMountPath && !strings.HasPrefix(cleaned, workspaceMountPath+"/") {
		return "", false
	}
	rel := strings.TrimPrefix(cleaned, workspaceMountPath)
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" {
		return "", false
	}
	if rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, "/../") {
		return "", false
	}
	return rel, true
}

// categorize buckets a non-workspace, absolute container path into one of
// the safe system path categories, or "other" when no category matches.
func categorize(cleaned string) string {
	for _, category := range systemPathCategories {
		if cleaned == category || strings.HasPrefix(cleaned, category+"/") {
			return category
		}
	}
	return "other"
}

// HashDestination returns the SHA-256 hex digest of a destination address
// (or Unix socket path). Raw destination addresses are never stored in
// evidence or telemetry; only this hash is retained.
func HashDestination(address string) string {
	sum := sha256.Sum256([]byte(address))
	return hex.EncodeToString(sum[:])
}
