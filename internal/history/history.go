// Package history implements optional, local, read-only archival of
// completed PatchProof evidence reports. Archival is never enabled unless a
// caller explicitly supplies a history directory: it never changes
// verification, policy, or replay outcomes, and it never modifies the
// evidence bytes it archives.
package history

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// ErrRunNotFound is returned by ReadRun when no archived evidence file
// exists for the requested run ID.
var ErrRunNotFound = errors.New("history: run not found")

// ErrRunIDMismatch is returned by Archive when a different evidence payload
// has already been archived under the same run ID. An existing archived
// file with byte-identical content is treated as already archived, not as
// a mismatch.
var ErrRunIDMismatch = errors.New("history: run already archived with different content")

// runIDPattern restricts run IDs to the lowercase hexadecimal identifiers
// produced by evidence.NewRunID (32 characters), while tolerating a
// reasonable range of lengths so the check is not brittle if the identifier
// format changes slightly in the future. It never permits path separators,
// "..", or any other character that could influence file system traversal.
var runIDPattern = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// ValidateRunID reports whether runID is a safe, filesystem-safe run
// identifier: a lowercase hexadecimal string with no path separators or
// traversal sequences.
func ValidateRunID(runID string) error {
	if !runIDPattern.MatchString(runID) {
		return fmt.Errorf("history: invalid run ID %q", runID)
	}
	return nil
}

// runFileName returns the deterministic, filesystem-safe archive file name
// for a validated run ID.
func runFileName(runID string) string {
	return "run-" + runID + ".json"
}

// runFilePath returns the archive path for runID within dir, and defends in
// depth against path traversal by verifying the resulting path's parent
// directory is exactly the cleaned history directory.
func runFilePath(dir, runID string) (string, error) {
	if err := ValidateRunID(runID); err != nil {
		return "", err
	}
	cleanDir := filepath.Clean(dir)
	path := filepath.Join(cleanDir, runFileName(runID))
	if filepath.Dir(path) != cleanDir {
		return "", fmt.Errorf("history: run ID %q resolves outside the history directory", runID)
	}
	return path, nil
}

// Archive writes an exact, unmodified copy of evidenceBytes into dir under a
// deterministic file name derived from runID. The write is atomic (a
// temporary file is written and renamed into place), so a reader can never
// observe a partially written archive.
//
// If an archive already exists for runID with byte-identical content, the
// run is treated as already archived and Archive returns nil without
// rewriting the file. If an archive already exists for runID with different
// content, Archive returns ErrRunIDMismatch and never overwrites the
// existing file.
func Archive(dir, runID string, evidenceBytes []byte) error {
	if err := ValidateRunID(runID); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("history: create history directory: %w", err)
	}
	targetPath, err := runFilePath(dir, runID)
	if err != nil {
		return err
	}

	if existing, readErr := os.ReadFile(targetPath); readErr == nil {
		if bytes.Equal(existing, evidenceBytes) {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrRunIDMismatch, runID)
	} else if !os.IsNotExist(readErr) {
		return fmt.Errorf("history: read existing archive: %w", readErr)
	}

	cleanDir := filepath.Clean(dir)
	tempFile, err := os.CreateTemp(cleanDir, "run-*.json.tmp")
	if err != nil {
		return fmt.Errorf("history: create temporary archive file: %w", err)
	}
	tempPath := tempFile.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()

	if _, err := tempFile.Write(evidenceBytes); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("history: write temporary archive file: %w", err)
	}
	if err := tempFile.Sync(); err != nil {
		_ = tempFile.Close()
		return fmt.Errorf("history: sync temporary archive file: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("history: close temporary archive file: %w", err)
	}
	if err := os.Rename(tempPath, targetPath); err != nil {
		return fmt.Errorf("history: finalize archive file: %w", err)
	}
	return nil
}

// ListRunIDs returns the run IDs of every archived evidence file directly
// inside dir. Any entry that is not a regular file matching the
// "run-<id>.json" naming convention (subdirectories, temporary files left
// behind by an interrupted archive, or unrelated files a user may have
// placed in the directory) is silently ignored.
func ListRunIDs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("history: read history directory: %w", err)
	}
	runIDs := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		const prefix = "run-"
		const suffix = ".json"
		if len(name) <= len(prefix)+len(suffix) || name[:len(prefix)] != prefix || name[len(name)-len(suffix):] != suffix {
			continue
		}
		candidate := name[len(prefix) : len(name)-len(suffix)]
		if ValidateRunID(candidate) != nil {
			continue
		}
		runIDs = append(runIDs, candidate)
	}
	return runIDs, nil
}

// ReadRun returns the exact archived evidence bytes for runID inside dir. It
// never accepts an arbitrary file system path: runID is validated before it
// is used to construct a path, and the resulting path is verified to remain
// directly inside dir.
func ReadRun(dir, runID string) ([]byte, error) {
	path, err := runFilePath(dir, runID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrRunNotFound
		}
		return nil, fmt.Errorf("history: read archived run: %w", err)
	}
	return data, nil
}
