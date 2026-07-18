package runtimeobs

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTraceFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write trace file %s: %v", name, err)
	}
}

func TestParseTraceDirHandlesProcessEvents(t *testing.T) {
	dir := t.TempDir()
	writeTraceFile(t, dir, "trace.1", `
execve("/usr/local/go/bin/go", ["go", "test", "./..."], 0x7ffd) = 0
execve("/usr/local/go/bin/go", ["go", "test", "-run", "TestFoo"], 0x7ffd) = 0
execve("/bin/sh", ["/bin/sh", "-c", "echo hi"], 0x7ffd) = 0
`)

	parsed, warnings, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if warnings != 0 {
		t.Fatalf("warnings = %d, want 0", warnings)
	}
	if parsed.ProcessSummary.TotalProcessEvents != 3 {
		t.Fatalf("total process events = %d, want 3", parsed.ProcessSummary.TotalProcessEvents)
	}
	want := []ExecutablePathCount{
		{Path: "/bin/sh", Count: 1},
		{Path: "/usr/local/go/bin/go", Count: 2},
	}
	if len(parsed.ProcessSummary.UniqueExecutablePaths) != len(want) {
		t.Fatalf("unique executables = %#v, want %#v", parsed.ProcessSummary.UniqueExecutablePaths, want)
	}
	for i := range want {
		if parsed.ProcessSummary.UniqueExecutablePaths[i] != want[i] {
			t.Errorf("unique executables[%d] = %#v, want %#v", i, parsed.ProcessSummary.UniqueExecutablePaths[i], want[i])
		}
	}
}

func TestParseTraceDirNeverRecordsArgumentArrays(t *testing.T) {
	dir := t.TempDir()
	writeTraceFile(t, dir, "trace.1", `execve("/usr/local/go/bin/go", ["go", "test", "--secret-token=abc123"], 0x7ffd) = 0`+"\n")

	parsed, _, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if len(parsed.ProcessSummary.UniqueExecutablePaths) != 1 {
		t.Fatalf("unique executables = %#v, want exactly 1 entry", parsed.ProcessSummary.UniqueExecutablePaths)
	}
	if got := parsed.ProcessSummary.UniqueExecutablePaths[0].Path; got != "/usr/local/go/bin/go" {
		t.Fatalf("executable path = %q, want only the executable, not argv", got)
	}
}

func TestParseTraceDirHandlesFileEvents(t *testing.T) {
	dir := t.TempDir()
	writeTraceFile(t, dir, "trace.1", `
openat(AT_FDCWD, "/workspace/go.mod", O_RDONLY) = 3
openat(AT_FDCWD, "/workspace/go.mod", O_RDONLY) = 4
open("/etc/resolv.conf", O_RDONLY) = 5
stat("/usr/local/go/bin/go", {st_mode=S_IFREG|0755}) = 0
`)

	parsed, warnings, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if warnings != 0 {
		t.Fatalf("warnings = %d, want 0", warnings)
	}
	if parsed.FileSummary.TotalFileEvents != 4 {
		t.Fatalf("total file events = %d, want 4", parsed.FileSummary.TotalFileEvents)
	}
	if len(parsed.FileSummary.WorkspaceFiles) != 1 || parsed.FileSummary.WorkspaceFiles[0] != (WorkspaceFileCount{Path: "go.mod", Count: 2}) {
		t.Fatalf("workspace files = %#v, want [{go.mod 2}]", parsed.FileSummary.WorkspaceFiles)
	}
	wantCategories := []SystemPathCategoryCount{{Category: "/etc", Count: 1}, {Category: "/usr", Count: 1}}
	if len(parsed.FileSummary.SystemPathCategories) != len(wantCategories) {
		t.Fatalf("categories = %#v, want %#v", parsed.FileSummary.SystemPathCategories, wantCategories)
	}
	for i := range wantCategories {
		if parsed.FileSummary.SystemPathCategories[i] != wantCategories[i] {
			t.Errorf("categories[%d] = %#v, want %#v", i, parsed.FileSummary.SystemPathCategories[i], wantCategories[i])
		}
	}
}

func TestParseTraceDirHandlesNetworkAttempts(t *testing.T) {
	dir := t.TempDir()
	writeTraceFile(t, dir, "trace.1", `
connect(4, {sa_family=AF_INET, sin_port=htons(443), sin_addr=inet_addr("93.184.216.34")}, 16) = -1 ENETUNREACH (Network is unreachable)
connect(5, {sa_family=AF_INET, sin_port=htons(443), sin_addr=inet_addr("93.184.216.34")}, 16) = -1 ENETUNREACH (Network is unreachable)
connect(6, {sa_family=AF_INET6, sin6_port=htons(53), sin6_addr=inet_pton(AF_INET6, "::1")}, 28) = 0
`)

	parsed, _, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if parsed.NetworkSummary.TotalNetworkEvents != 3 {
		t.Fatalf("total network events = %d, want 3", parsed.NetworkSummary.TotalNetworkEvents)
	}
	if len(parsed.NetworkSummary.ConnectionAttempts) != 2 {
		t.Fatalf("connection attempts = %#v, want 2 distinct attempts", parsed.NetworkSummary.ConnectionAttempts)
	}
	for _, attempt := range parsed.NetworkSummary.ConnectionAttempts {
		if attempt.Family == "AF_INET" {
			if attempt.Count != 2 || attempt.Port != 443 || attempt.Result != "ENETUNREACH" {
				t.Errorf("AF_INET attempt = %#v, want count 2, port 443, result ENETUNREACH", attempt)
			}
			if attempt.DestinationHash != HashDestination("93.184.216.34") {
				t.Errorf("destination hash mismatch for AF_INET attempt")
			}
		}
		if attempt.Family == "AF_INET6" {
			if attempt.Count != 1 || attempt.Port != 53 || attempt.Result != "success" {
				t.Errorf("AF_INET6 attempt = %#v, want count 1, port 53, result success", attempt)
			}
			if attempt.DestinationHash != HashDestination("::1") {
				t.Errorf("destination hash mismatch for AF_INET6 attempt")
			}
		}
	}
}

func TestParseTraceDirNeverStoresRawDestinationAddress(t *testing.T) {
	dir := t.TempDir()
	writeTraceFile(t, dir, "trace.1", `connect(4, {sa_family=AF_INET, sin_port=htons(80), sin_addr=inet_addr("198.51.100.7")}, 16) = -1 ENETUNREACH (Network is unreachable)`+"\n")

	parsed, _, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if len(parsed.NetworkSummary.ConnectionAttempts) != 1 {
		t.Fatalf("connection attempts = %#v, want 1", parsed.NetworkSummary.ConnectionAttempts)
	}
	attempt := parsed.NetworkSummary.ConnectionAttempts[0]
	if attempt.DestinationHash == "198.51.100.7" {
		t.Fatal("raw destination address must never be stored")
	}
	if attempt.DestinationHash != HashDestination("198.51.100.7") {
		t.Fatalf("destination hash = %q, want sha256 of the address", attempt.DestinationHash)
	}
}

func TestParseTraceDirFollowsChildProcesses(t *testing.T) {
	dir := t.TempDir()
	writeTraceFile(t, dir, "trace.1", `execve("/bin/sh", ["/bin/sh", "-c", "go test ./..."], 0x7ffd) = 0`+"\n")
	writeTraceFile(t, dir, "trace.2", `execve("/usr/local/go/bin/go", ["go", "test", "./..."], 0x7ffd) = 0`+"\n")

	parsed, _, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if parsed.ProcessSummary.TotalTracedProcesses != 2 {
		t.Fatalf("total traced processes = %d, want 2 (parent + child)", parsed.ProcessSummary.TotalTracedProcesses)
	}
	if len(parsed.ProcessSummary.UniqueExecutablePaths) != 2 {
		t.Fatalf("unique executables = %#v, want 2", parsed.ProcessSummary.UniqueExecutablePaths)
	}
}

func TestParseTraceDirHandlesMalformedLines(t *testing.T) {
	dir := t.TempDir()
	writeTraceFile(t, dir, "trace.1", `
this is not a syscall line at all
execve("/bin/true", [], 0x0) = 0
<... execve resumed>) = 0
+++ exited with 0 +++
--- SIGCHLD {si_signo=SIGCHLD} ---
`)

	parsed, warnings, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if warnings != 2 {
		t.Fatalf("warnings = %d, want 2 (garbage line + unfinished/resumed line)", warnings)
	}
	if parsed.ProcessSummary.TotalProcessEvents != 1 {
		t.Fatalf("total process events = %d, want 1", parsed.ProcessSummary.TotalProcessEvents)
	}
}

func TestParseTraceDirPartialTraceStillProducesData(t *testing.T) {
	dir := t.TempDir()
	writeTraceFile(t, dir, "trace.1", `
execve("/usr/local/go/bin/go", ["go", "test"], 0x0) = 0
truncated garbage line without a matching form
openat(AT_FDCWD, "/workspace/main.go", O_RDONLY
`)

	parsed, warnings, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if warnings == 0 {
		t.Fatal("expected parse warnings for a truncated/partial trace")
	}
	if parsed.ProcessSummary.TotalProcessEvents != 1 {
		t.Fatalf("total process events = %d, want 1 (still usable despite partial trace)", parsed.ProcessSummary.TotalProcessEvents)
	}
}

func TestParseTraceDirEmptyDirectoryYieldsNoProcesses(t *testing.T) {
	dir := t.TempDir()
	parsed, warnings, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if warnings != 0 {
		t.Fatalf("warnings = %d, want 0", warnings)
	}
	if parsed.ProcessSummary.TotalTracedProcesses != 0 {
		t.Fatalf("total traced processes = %d, want 0", parsed.ProcessSummary.TotalTracedProcesses)
	}
}

func TestParseTraceDirDeterministicSorting(t *testing.T) {
	dir := t.TempDir()
	writeTraceFile(t, dir, "trace.1", `
execve("/usr/local/go/bin/zzz", [], 0x0) = 0
execve("/bin/aaa", [], 0x0) = 0
openat(AT_FDCWD, "/workspace/zzz.go", O_RDONLY) = 3
openat(AT_FDCWD, "/workspace/aaa.go", O_RDONLY) = 3
`)

	parsedA, _, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	parsedB, _, err := ParseTraceDir(dir)
	if err != nil {
		t.Fatalf("ParseTraceDir: %v", err)
	}
	if parsedA.ProcessSummary.UniqueExecutablePaths[0].Path != "/bin/aaa" {
		t.Fatalf("executables not sorted: %#v", parsedA.ProcessSummary.UniqueExecutablePaths)
	}
	if parsedA.FileSummary.WorkspaceFiles[0].Path != "aaa.go" {
		t.Fatalf("workspace files not sorted: %#v", parsedA.FileSummary.WorkspaceFiles)
	}
	if parsedA.ProcessSummary.UniqueExecutablePaths[0] != parsedB.ProcessSummary.UniqueExecutablePaths[0] {
		t.Fatal("parsing the same trace directory must be deterministic")
	}
}
