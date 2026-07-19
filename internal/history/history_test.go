package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testRunID = "0123456789abcdef0123456789abcdef"

func TestValidateRunIDAcceptsWellFormedID(t *testing.T) {
	if err := ValidateRunID(testRunID); err != nil {
		t.Fatalf("ValidateRunID(%q) = %v, want nil", testRunID, err)
	}
}

func TestValidateRunIDRejectsUnsafeValues(t *testing.T) {
	unsafe := []string{
		"",
		"../etc/passwd",
		"a/b",
		`a\b`,
		"..",
		"UPPERCASE0123456789abcdef012345",
		"short",
		"has spaces 0123456789abcdef01",
		"run-0123456789abcdef0123456789ab",
	}
	for _, runID := range unsafe {
		if err := ValidateRunID(runID); err == nil {
			t.Errorf("ValidateRunID(%q) = nil, want error", runID)
		}
	}
}

func TestArchiveCreatesHistoryDirectoryAndFile(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "does", "not", "exist", "yet")

	data := []byte(`{"run_id":"` + testRunID + `"}`)
	if err := Archive(dir, testRunID, data); err != nil {
		t.Fatalf("Archive() = %v, want nil", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "run-"+testRunID+".json"))
	if err != nil {
		t.Fatalf("read archived file: %v", err)
	}
	if string(got) != string(data) {
		t.Fatalf("archived bytes = %q, want %q", got, data)
	}
}

func TestArchiveNeverAlterEvidenceBytes(t *testing.T) {
	dir := t.TempDir()
	data := []byte("{\n  \"run_id\": \"" + testRunID + "\",\n  \"note\": \"exact bytes\"\n}\n")
	if err := Archive(dir, testRunID, data); err != nil {
		t.Fatalf("Archive() = %v", err)
	}
	got, err := ReadRun(dir, testRunID)
	if err != nil {
		t.Fatalf("ReadRun() = %v", err)
	}
	if string(got) != string(data) {
		t.Fatalf("archived bytes mutated: got %q, want %q", got, data)
	}
}

func TestArchiveIsAtomicNoPartialFileVisible(t *testing.T) {
	dir := t.TempDir()
	data := []byte(strings.Repeat("x", 4096))
	if err := Archive(dir, testRunID, data); err != nil {
		t.Fatalf("Archive() = %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() = %v", err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp") {
			t.Fatalf("temporary archive file left behind: %s", entry.Name())
		}
	}
	got, err := ReadRun(dir, testRunID)
	if err != nil {
		t.Fatalf("ReadRun() = %v", err)
	}
	if len(got) != len(data) {
		t.Fatalf("archived file incomplete: got %d bytes, want %d", len(got), len(data))
	}
}

func TestArchiveTreatsIdenticalRunAsAlreadyArchived(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"run_id":"` + testRunID + `"}`)
	if err := Archive(dir, testRunID, data); err != nil {
		t.Fatalf("first Archive() = %v", err)
	}
	if err := Archive(dir, testRunID, data); err != nil {
		t.Fatalf("second Archive() with identical content = %v, want nil", err)
	}
}

func TestArchiveRejectsOverwritingDifferentRun(t *testing.T) {
	dir := t.TempDir()
	if err := Archive(dir, testRunID, []byte(`{"a":1}`)); err != nil {
		t.Fatalf("first Archive() = %v", err)
	}
	err := Archive(dir, testRunID, []byte(`{"a":2}`))
	if err == nil {
		t.Fatal("Archive() with different content = nil, want error")
	}
	got, readErr := ReadRun(dir, testRunID)
	if readErr != nil {
		t.Fatalf("ReadRun() = %v", readErr)
	}
	if string(got) != `{"a":1}` {
		t.Fatalf("archived content was overwritten: %s", got)
	}
}

func TestArchiveRejectsInvalidRunID(t *testing.T) {
	dir := t.TempDir()
	if err := Archive(dir, "../escape", []byte("{}")); err == nil {
		t.Fatal("Archive() with traversal run ID = nil, want error")
	}
	entries, _ := os.ReadDir(filepath.Dir(dir))
	for _, entry := range entries {
		if entry.Name() == "escape" {
			t.Fatal("traversal run ID escaped the history directory")
		}
	}
}

func TestListRunIDsIgnoresUnrelatedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := Archive(dir, testRunID, []byte("{}")); err != nil {
		t.Fatalf("Archive() = %v", err)
	}
	secondID := "abcdef0123456789abcdef0123456789"
	if err := Archive(dir, secondID, []byte("{}")); err != nil {
		t.Fatalf("Archive() = %v", err)
	}
	unrelated := []string{".DS_Store", "notes.txt", "run-invalid.json", "run-" + testRunID + ".json.tmp"}
	for _, name := range unrelated {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("ignore me"), 0o644); err != nil {
			t.Fatalf("write unrelated file: %v", err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}

	runIDs, err := ListRunIDs(dir)
	if err != nil {
		t.Fatalf("ListRunIDs() = %v", err)
	}
	found := map[string]bool{}
	for _, id := range runIDs {
		found[id] = true
	}
	if len(runIDs) != 2 || !found[testRunID] || !found[secondID] {
		t.Fatalf("ListRunIDs() = %v, want exactly [%s %s]", runIDs, testRunID, secondID)
	}
}

func TestListRunIDsOnMissingDirectoryReturnsEmpty(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	runIDs, err := ListRunIDs(dir)
	if err != nil {
		t.Fatalf("ListRunIDs() = %v, want nil error", err)
	}
	if len(runIDs) != 0 {
		t.Fatalf("ListRunIDs() = %v, want empty", runIDs)
	}
}

func TestReadRunRejectsTraversalRunID(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadRun(dir, "../../../../etc/passwd"); err == nil {
		t.Fatal("ReadRun() with traversal run ID = nil, want error")
	}
}

func TestReadRunUnknownRunID(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadRun(dir, testRunID); err != ErrRunNotFound {
		t.Fatalf("ReadRun() error = %v, want ErrRunNotFound", err)
	}
}

func TestArchiveHandlesRepositoryPathsContainingSpaces(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "my patchproof history", "sub dir")
	data := []byte(`{"run_id":"` + testRunID + `"}`)
	if err := Archive(dir, testRunID, data); err != nil {
		t.Fatalf("Archive() with spaces in path = %v", err)
	}
	got, err := ReadRun(dir, testRunID)
	if err != nil {
		t.Fatalf("ReadRun() = %v", err)
	}
	if string(got) != string(data) {
		t.Fatalf("archived bytes = %q, want %q", got, data)
	}
}
