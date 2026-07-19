package main

import (
	"bytes"
	"encoding/json"
	"runtime"
	"testing"
)

func TestVersionCommandDevelopmentDefaults(t *testing.T) {
	oldVersion, oldCommit, oldBuildDate := version, commit, buildDate
	version, commit, buildDate = "dev", "none", "unknown"
	t.Cleanup(func() { version, commit, buildDate = oldVersion, oldCommit, oldBuildDate })

	var stdout, stderr bytes.Buffer
	if err := run([]string{"version"}, &stdout, &stderr); err != nil {
		t.Fatalf("run version: %v (stderr: %s)", err, stderr.String())
	}

	var got versionInfo
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode output: %v (stdout: %s)", err, stdout.String())
	}

	want := versionInfo{
		Version:   "dev",
		Commit:    "none",
		BuildDate: "unknown",
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
	if got != want {
		t.Fatalf("version info = %#v, want %#v", got, want)
	}
}

func TestVersionCommandReportsInjectedBuildInfo(t *testing.T) {
	oldVersion, oldCommit, oldBuildDate := version, commit, buildDate
	version, commit, buildDate = "0.1.0", "abc1234", "2026-07-19T00:00:00Z"
	t.Cleanup(func() { version, commit, buildDate = oldVersion, oldCommit, oldBuildDate })

	var stdout, stderr bytes.Buffer
	if err := run([]string{"version"}, &stdout, &stderr); err != nil {
		t.Fatalf("run version: %v (stderr: %s)", err, stderr.String())
	}

	var got versionInfo
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode output: %v (stdout: %s)", err, stdout.String())
	}

	if got.Version != "0.1.0" {
		t.Errorf("Version = %q, want %q", got.Version, "0.1.0")
	}
	if got.Commit != "abc1234" {
		t.Errorf("Commit = %q, want %q", got.Commit, "abc1234")
	}
	if got.BuildDate != "2026-07-19T00:00:00Z" {
		t.Errorf("BuildDate = %q, want %q", got.BuildDate, "2026-07-19T00:00:00Z")
	}
	if got.GoVersion != runtime.Version() {
		t.Errorf("GoVersion = %q, want %q", got.GoVersion, runtime.Version())
	}
	if got.OS != runtime.GOOS {
		t.Errorf("OS = %q, want %q", got.OS, runtime.GOOS)
	}
	if got.Arch != runtime.GOARCH {
		t.Errorf("Arch = %q, want %q", got.Arch, runtime.GOARCH)
	}
}

func TestVersionCommandOutputIsStableJSONFormat(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"version"}, &stdout, &stderr); err != nil {
		t.Fatalf("run version: %v (stderr: %s)", err, stderr.String())
	}

	// The output must be a single JSON object with exactly the documented
	// fields, using the same indented-JSON convention as every other
	// PatchProof command (see encodeIndentedJSON).
	var raw map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	wantKeys := []string{"version", "commit", "build_date", "go_version", "os", "arch"}
	if len(raw) != len(wantKeys) {
		t.Fatalf("got %d top-level fields, want %d (%v)", len(raw), len(wantKeys), raw)
	}
	for _, key := range wantKeys {
		if _, ok := raw[key]; !ok {
			t.Errorf("missing expected field %q in output: %s", key, stdout.String())
		}
	}
}

func TestVersionCommandRejectsUnexpectedArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"version", "extra"}, &stdout, &stderr); err == nil {
		t.Fatal("expected an error for unexpected positional arguments")
	}
}

func TestExistingCommandsRemainRegisteredAlongsideVersion(t *testing.T) {
	// Guard against the new "version" command accidentally clobbering the
	// command dispatch table used by every pre-existing command.
	for _, name := range []string{"diff", "impact", "run", "verify", "replay", "sign", "verify-signature", "sarif", "benchmark", "dashboard"} {
		var stdout, stderr bytes.Buffer
		err := run([]string{name}, &stdout, &stderr)
		if err == nil {
			t.Errorf("command %q unexpectedly succeeded with no flags", name)
			continue
		}
		if err.Error() == "unknown command \""+name+"\"" {
			t.Errorf("command %q was not recognized as a known command", name)
		}
	}
}
