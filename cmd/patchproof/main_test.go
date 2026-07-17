package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDiffCommandReportsChangedFiles(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init")
	git(t, repo, "config", "user.name", "PatchProof Test")
	git(t, repo, "config", "user.email", "patchproof@example.com")

	writeFile(t, repo, "modified.txt", "before\n")
	writeFile(t, repo, "deleted.txt", "delete me\n")
	writeFile(t, repo, "old-name.txt", "rename me\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "base")
	base := git(t, repo, "rev-parse", "HEAD")

	writeFile(t, repo, "modified.txt", "after\n")
	writeFile(t, repo, "added.txt", "new\n")
	if err := os.Remove(filepath.Join(repo, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "mv", "old-name.txt", "new-name.txt")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "head")
	head := git(t, repo, "rev-parse", "HEAD")

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"diff", "--repo", repo, "--base", base, "--head", head}, &stdout, &stderr); err != nil {
		t.Fatalf("run diff: %v (stderr: %s)", err, stderr.String())
	}

	var result diffResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	want := []changedFile{
		{Status: "added", Path: "added.txt"},
		{Status: "deleted", Path: "deleted.txt"},
		{Status: "modified", Path: "modified.txt"},
		{Status: "renamed", Path: "new-name.txt", OldPath: "old-name.txt"},
	}
	if len(result.Files) != len(want) {
		t.Fatalf("files = %#v, want %#v", result.Files, want)
	}
	for index := range want {
		if result.Files[index] != want[index] {
			t.Errorf("files[%d] = %#v, want %#v", index, result.Files[index], want[index])
		}
	}
}

func TestDiffCommandRequiresRevisions(t *testing.T) {
	err := run([]string{"diff", "--repo", t.TempDir()}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("expected missing revision error")
	}
}

func git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	commandArgs := append([]string{"-C", repo}, args...)
	output, err := exec.Command("git", commandArgs...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return string(bytes.TrimSpace(output))
}

func writeFile(t *testing.T, repo, name, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}
