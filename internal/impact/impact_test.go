package impact

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"patchproof/internal/gitdiff"
)

func TestAnalyzeSelectionDirectPackage(t *testing.T) {
	report, command := analyzeSelection("base", "head", "base-commit", "head-commit", []gitdiff.ChangedFile{{Status: "modified", Path: "a/file.go"}}, testGraph())

	assertStrings(t, report.ChangedGoFiles, []string{"a/file.go"})
	assertStrings(t, report.DirectlyChangedPackages, []string{"example.com/repo/a"})
	assertStrings(t, report.AffectedPackages, []string{"example.com/repo/a", "example.com/repo/b", "example.com/repo/c"})
	assertStrings(t, report.SelectedTestPackages, []string{"example.com/repo/a", "example.com/repo/b", "example.com/repo/c"})
	if report.FallbackToAllPackages {
		t.Fatal("did not expect fallback")
	}
	if command != "go test example.com/repo/a example.com/repo/b example.com/repo/c" {
		t.Fatalf("command = %q", command)
	}
	if got := report.SelectionReasons["example.com/repo/a"]; !containsAll(got, "changed Go file a/file.go") {
		t.Fatalf("selection reasons = %#v", got)
	}
}

func TestAnalyzeSelectionReverseDependencies(t *testing.T) {
	graph := PackageGraph{
		Packages: []Package{
			{ImportPath: "example.com/repo/a", Dir: "a", Imports: nil},
			{ImportPath: "example.com/repo/b", Dir: "b", Imports: []string{"example.com/repo/a"}},
		},
	}
	report, _ := analyzeSelection("base", "head", "base-commit", "head-commit", []gitdiff.ChangedFile{{Status: "modified", Path: "a/file.go"}}, graph)

	assertStrings(t, report.SelectedTestPackages, []string{"example.com/repo/a", "example.com/repo/b"})
	if got := report.SelectionReasons["example.com/repo/b"]; !containsAll(got, "imports changed package example.com/repo/a") {
		t.Fatalf("selection reasons = %#v", got)
	}
}

func TestAnalyzeSelectionTransitiveReverseDependencies(t *testing.T) {
	graph := PackageGraph{
		Packages: []Package{
			{ImportPath: "example.com/repo/a", Dir: "a", Imports: nil},
			{ImportPath: "example.com/repo/b", Dir: "b", Imports: []string{"example.com/repo/a"}},
			{ImportPath: "example.com/repo/c", Dir: "c", Imports: []string{"example.com/repo/b"}},
		},
	}
	report, _ := analyzeSelection("base", "head", "base-commit", "head-commit", []gitdiff.ChangedFile{{Status: "modified", Path: "a/file.go"}}, graph)

	assertStrings(t, report.SelectedTestPackages, []string{"example.com/repo/a", "example.com/repo/b", "example.com/repo/c"})
	if got := report.SelectionReasons["example.com/repo/c"]; !containsAll(got, "imports affected package example.com/repo/b") {
		t.Fatalf("selection reasons = %#v", got)
	}
}

func TestAnalyzeSelectionTestFile(t *testing.T) {
	report, _ := analyzeSelection("base", "head", "base-commit", "head-commit", []gitdiff.ChangedFile{{Status: "modified", Path: "a/file_test.go"}}, testGraph())

	assertStrings(t, report.ChangedTestFiles, []string{"a/file_test.go"})
	assertStrings(t, report.DirectlyChangedPackages, []string{"example.com/repo/a"})
	if got := report.SelectionReasons["example.com/repo/a"]; !containsAll(got, "changed test file a/file_test.go") {
		t.Fatalf("selection reasons = %#v", got)
	}
}

func TestAnalyzeSelectionDocumentationOnlyChange(t *testing.T) {
	report, command := analyzeSelection("base", "head", "base-commit", "head-commit", []gitdiff.ChangedFile{{Status: "modified", Path: "README.md"}}, testGraph())

	assertStrings(t, report.ChangedGoFiles, nil)
	assertStrings(t, report.ChangedTestFiles, nil)
	assertStrings(t, report.DirectlyChangedPackages, nil)
	assertStrings(t, report.SelectedTestPackages, nil)
	if report.FallbackToAllPackages {
		t.Fatal("did not expect fallback")
	}
	if command != NoAffectedPackagesCommand {
		t.Fatalf("command = %q", command)
	}
}

func TestAnalyzeSelectionManifestFallback(t *testing.T) {
	graph := testGraph()
	report, command := analyzeSelection("base", "head", "base-commit", "head-commit", []gitdiff.ChangedFile{{Status: "modified", Path: "go.mod"}}, graph)

	if !report.FallbackToAllPackages {
		t.Fatal("expected fallback")
	}
	assertStrings(t, report.SelectedTestPackages, []string{"example.com/repo/a", "example.com/repo/b", "example.com/repo/c"})
	if !strings.Contains(report.FallbackReason, "go.mod changed") {
		t.Fatalf("fallback reason = %q", report.FallbackReason)
	}
	if command != "go test example.com/repo/a example.com/repo/b example.com/repo/c" {
		t.Fatalf("command = %q", command)
	}
}

func TestAnalyzeSelectionDeletedGoFileFallsBackConservatively(t *testing.T) {
	graph := testGraph()
	graph.Packages = graph.Packages[:2]
	report, _ := analyzeSelection("base", "head", "base-commit", "head-commit", []gitdiff.ChangedFile{{Status: "deleted", Path: "missing/file.go"}}, graph)

	if !report.FallbackToAllPackages {
		t.Fatal("expected fallback")
	}
	if !strings.Contains(report.FallbackReason, "changed Go file directories were not present") {
		t.Fatalf("fallback reason = %q", report.FallbackReason)
	}
}

func TestAnalyzeSelectionRenamedGoFile(t *testing.T) {
	graph := testGraph()
	report, _ := analyzeSelection("base", "head", "base-commit", "head-commit", []gitdiff.ChangedFile{{Status: "renamed", Path: "a/new.go", OldPath: "a/old.go"}}, graph)

	assertStrings(t, report.ChangedGoFiles, []string{"a/new.go", "a/old.go"})
	assertStrings(t, report.DirectlyChangedPackages, []string{"example.com/repo/a"})
}

func TestAnalyzeSelectionDeterministicOrdering(t *testing.T) {
	graph := PackageGraph{
		Packages: []Package{
			{ImportPath: "example.com/repo/c", Dir: "c", Imports: []string{"example.com/repo/b"}},
			{ImportPath: "example.com/repo/a", Dir: "a", Imports: nil},
			{ImportPath: "example.com/repo/b", Dir: "b", Imports: []string{"example.com/repo/a"}},
		},
	}
	report, command := analyzeSelection("base", "head", "base-commit", "head-commit", []gitdiff.ChangedFile{{Status: "modified", Path: "a/file.go"}, {Status: "modified", Path: "a/zzz_test.go"}}, graph)

	assertStrings(t, report.SelectedTestPackages, []string{"example.com/repo/a", "example.com/repo/b", "example.com/repo/c"})
	assertStrings(t, report.ChangedGoFiles, []string{"a/file.go"})
	assertStrings(t, report.ChangedTestFiles, []string{"a/zzz_test.go"})
	if command != "go test example.com/repo/a example.com/repo/b example.com/repo/c" {
		t.Fatalf("command = %q", command)
	}
}

func TestAnalyzeFallbackOnGoListError(t *testing.T) {
	analyzer := Analyzer{
		CreateDetachedWorktree: func(ctx context.Context, repo, head string) (string, func() error, error) {
			return t.TempDir(), func() error { return nil }, nil
		},
		ChangedFiles: func(repo, base, head string) ([]gitdiff.ChangedFile, error) {
			return []gitdiff.ChangedFile{{Status: "modified", Path: "go.mod"}}, nil
		},
		ListPackages: func(ctx context.Context, dir string) (PackageGraph, error) {
			return PackageGraph{Packages: testGraph().Packages}, errors.New("go list failed")
		},
		ResolveRevision: func(repo, revision string) (string, error) {
			return revision + "-commit", nil
		},
	}

	result, cleanup, err := analyzer.Analyze(context.Background(), Config{Repo: "/repo", BaseRevision: "base", HeadRevision: "head"})
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}
	if cleanup == nil {
		t.Fatal("expected cleanup function")
	}
	if !result.Report.FallbackToAllPackages {
		t.Fatal("expected fallback")
	}
	if result.GeneratedTestCommand == "" {
		t.Fatal("expected generated command")
	}
}

func TestAnalyzeCleansTemporaryWorktree(t *testing.T) {
	removed := false
	analyzer := Analyzer{
		CreateDetachedWorktree: func(ctx context.Context, repo, head string) (string, func() error, error) {
			path := t.TempDir()
			return path, func() error {
				removed = true
				return os.RemoveAll(path)
			}, nil
		},
		ChangedFiles: func(repo, base, head string) ([]gitdiff.ChangedFile, error) {
			return nil, nil
		},
		ListPackages: func(ctx context.Context, dir string) (PackageGraph, error) {
			return testGraph(), nil
		},
		ResolveRevision: func(repo, revision string) (string, error) {
			return revision + "-commit", nil
		},
	}

	result, cleanup, err := analyzer.Analyze(context.Background(), Config{Repo: "/repo", BaseRevision: "base", HeadRevision: "head"})
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}
	if result.WorktreePath == "" {
		t.Fatal("expected worktree path")
	}
	if err := cleanup(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if !removed {
		t.Fatal("expected cleanup to be invoked")
	}
}

func TestAnalyzeSupportsRepoPathsWithSpaces(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "patch proof repo")
	capturedRepo := ""
	analyzer := Analyzer{
		CreateDetachedWorktree: func(ctx context.Context, repoPath, head string) (string, func() error, error) {
			capturedRepo = repoPath
			return t.TempDir(), func() error { return nil }, nil
		},
		ChangedFiles: func(repoPath, base, head string) ([]gitdiff.ChangedFile, error) {
			return nil, nil
		},
		ListPackages: func(ctx context.Context, dir string) (PackageGraph, error) {
			return testGraph(), nil
		},
		ResolveRevision: func(repoPath, revision string) (string, error) {
			return revision + "-commit", nil
		},
	}

	_, cleanup, err := analyzer.Analyze(context.Background(), Config{Repo: repo, BaseRevision: "base", HeadRevision: "head"})
	if err != nil {
		t.Fatalf("Analyze returned error: %v", err)
	}
	if capturedRepo != repo {
		t.Fatalf("captured repo = %q, want %q", capturedRepo, repo)
	}
	if cleanup != nil {
		if err := cleanup(); err != nil {
			t.Fatalf("cleanup: %v", err)
		}
	}
}

func TestBuildTestCommandReturnsHarmlessCommandWhenNoPackagesSelected(t *testing.T) {
	if got := BuildTestCommand(nil); got != NoAffectedPackagesCommand {
		t.Fatalf("BuildTestCommand() = %q", got)
	}
}

func testGraph() PackageGraph {
	return PackageGraph{
		Packages: []Package{
			{ImportPath: "example.com/repo/c", Dir: "c", Imports: []string{"example.com/repo/b"}},
			{ImportPath: "example.com/repo/a", Dir: "a", Imports: nil},
			{ImportPath: "example.com/repo/b", Dir: "b", Imports: []string{"example.com/repo/a"}},
		},
	}
}

func assertStrings(t *testing.T, got, want []string) {
	t.Helper()
	if got == nil {
		got = []string{}
	}
	if want == nil {
		want = []string{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func containsAll(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
