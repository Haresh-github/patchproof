package runtimeobs

import "testing"

func TestClassifyFilePathWorkspaceRelative(t *testing.T) {
	workspace := map[string]int{}
	categories := map[string]int{}

	classifyFilePath("/workspace/go.mod", workspace, categories)
	classifyFilePath("/workspace/internal/pkg/file.go", workspace, categories)

	if workspace["go.mod"] != 1 {
		t.Fatalf("workspace[go.mod] = %d, want 1", workspace["go.mod"])
	}
	if workspace["internal/pkg/file.go"] != 1 {
		t.Fatalf("workspace[internal/pkg/file.go] = %d, want 1", workspace["internal/pkg/file.go"])
	}
	if len(categories) != 0 {
		t.Fatalf("categories = %#v, want empty", categories)
	}
}

func TestClassifyFilePathUsesForwardSlashes(t *testing.T) {
	workspace := map[string]int{}
	categories := map[string]int{}

	classifyFilePath(`/workspace\subdir\file.go`, workspace, categories)

	if _, ok := workspace["subdir/file.go"]; !ok {
		t.Fatalf("workspace = %#v, want forward-slash normalized subdir/file.go", workspace)
	}
}

func TestClassifyFilePathRejectsTraversal(t *testing.T) {
	workspace := map[string]int{}
	categories := map[string]int{}

	classifyFilePath("/workspace/../etc/passwd", workspace, categories)

	if len(workspace) != 0 {
		t.Fatalf("workspace = %#v, want no workspace-relative entries for a traversal attempt", workspace)
	}
	if categories["/etc"] != 1 {
		t.Fatalf("categories = %#v, want the resolved path bucketed under /etc", categories)
	}
}

func TestClassifyFilePathRejectsEmbeddedTraversal(t *testing.T) {
	workspace := map[string]int{}
	categories := map[string]int{}

	// path.Clean collapses "a/../b" to "b", so this exercises the explicit
	// ".." guard for any input that could still contain a literal "..".
	classifyFilePath("/workspace/a/..", workspace, categories)

	for path := range workspace {
		if path == ".." || path == "" {
			t.Fatalf("workspace must never contain a traversal path, got %q", path)
		}
	}
}

func TestClassifyFilePathCategorizesSystemPaths(t *testing.T) {
	cases := map[string]string{
		"/etc/resolv.conf":     "/etc",
		"/usr/local/go/bin/go": "/usr",
		"/lib/x86_64/libc.so":  "/lib",
		"/bin/sh":              "/bin",
		"/proc/self/status":    "/proc",
		"/dev/null":            "/dev",
		"/tmp/go-cache/x":      "/tmp",
		"/opt/something/else":  "other",
	}
	for input, want := range cases {
		workspace := map[string]int{}
		categories := map[string]int{}
		classifyFilePath(input, workspace, categories)
		if categories[want] != 1 {
			t.Errorf("classifyFilePath(%q) categories = %#v, want %q", input, categories, want)
		}
	}
}

func TestClassifyFilePathNeverLeaksHostOrHomePaths(t *testing.T) {
	workspace := map[string]int{}
	categories := map[string]int{}

	// A path that looks like a host home directory (not reachable from
	// inside the container, but defensively handled anyway) must never
	// produce a workspace-relative entry and must never be stored
	// verbatim - only its category count.
	classifyFilePath("/Users/example/.ssh/id_rsa", workspace, categories)

	if len(workspace) != 0 {
		t.Fatalf("workspace = %#v, want no entries for a non-workspace path", workspace)
	}
	if categories["other"] != 1 {
		t.Fatalf("categories = %#v, want it bucketed as other", categories)
	}
	// The category map keys are fixed bucket names; the raw path is not a
	// key anywhere and therefore cannot leak.
	if _, ok := categories["/Users/example/.ssh/id_rsa"]; ok {
		t.Fatal("raw host path must never be stored as a map key")
	}
}

func TestClassifyFilePathDuplicateAggregation(t *testing.T) {
	workspace := map[string]int{}
	categories := map[string]int{}

	for i := 0; i < 3; i++ {
		classifyFilePath("/workspace/main.go", workspace, categories)
	}
	if workspace["main.go"] != 3 {
		t.Fatalf("workspace[main.go] = %d, want 3", workspace["main.go"])
	}
	if len(workspace) != 1 {
		t.Fatalf("workspace = %#v, want a single deduplicated entry", workspace)
	}
}

func TestHashDestinationIsDeterministicAndDistinct(t *testing.T) {
	a := HashDestination("93.184.216.34")
	b := HashDestination("93.184.216.34")
	c := HashDestination("198.51.100.7")

	if a != b {
		t.Fatal("HashDestination must be deterministic for the same input")
	}
	if a == c {
		t.Fatal("HashDestination must differ for different inputs")
	}
	if a == "93.184.216.34" {
		t.Fatal("HashDestination must not return the raw address")
	}
	if len(a) != 64 {
		t.Fatalf("hash length = %d, want 64 (sha256 hex)", len(a))
	}
}
