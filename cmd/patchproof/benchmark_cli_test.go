package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestBenchmarkCommandRequiresManifestFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run([]string{"benchmark", "--image", "img", "--output", "out.json", "--report", "out.md"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "--manifest") {
		t.Fatalf("run benchmark without --manifest: err = %v, want an error mentioning --manifest", err)
	}
}

func TestBenchmarkCommandRequiresImageFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run([]string{"benchmark", "--manifest", "m.json", "--output", "out.json", "--report", "out.md"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "--image") {
		t.Fatalf("run benchmark without --image: err = %v, want an error mentioning --image", err)
	}
}

func TestBenchmarkCommandRequiresOutputFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run([]string{"benchmark", "--manifest", "m.json", "--image", "img", "--report", "out.md"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "--output") {
		t.Fatalf("run benchmark without --output: err = %v, want an error mentioning --output", err)
	}
}

func TestBenchmarkCommandRequiresReportFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run([]string{"benchmark", "--manifest", "m.json", "--image", "img", "--output", "out.json"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "--report") {
		t.Fatalf("run benchmark without --report: err = %v, want an error mentioning --report", err)
	}
}

func TestBenchmarkCommandRejectsNonPositiveTimeout(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run([]string{
		"benchmark",
		"--manifest", "m.json",
		"--image", "img",
		"--output", "out.json",
		"--report", "out.md",
		"--timeout", "0s",
	}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "--timeout") {
		t.Fatalf("run benchmark with --timeout 0s: err = %v, want an error mentioning --timeout", err)
	}
}

func TestBenchmarkCommandRejectsUnexpectedArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run([]string{
		"benchmark",
		"--manifest", "m.json",
		"--image", "img",
		"--output", "out.json",
		"--report", "out.md",
		"unexpected",
	}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "unexpected arguments") {
		t.Fatalf("run benchmark with a stray argument: err = %v, want an unexpected-arguments error", err)
	}
}

func TestBenchmarkCommandReturnsManifestLoadError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	dir := t.TempDir()
	err := run([]string{
		"benchmark",
		"--manifest", filepath.Join(dir, "does-not-exist.json"),
		"--image", "img",
		"--output", filepath.Join(dir, "out.json"),
		"--report", filepath.Join(dir, "out.md"),
	}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected an error for a missing manifest file")
	}
}

func TestUsageErrorMentionsBenchmarkCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(nil, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "benchmark") {
		t.Fatalf("run with no command: err = %v, want it to mention \"benchmark\"", err)
	}
}
