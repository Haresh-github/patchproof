package main

import (
	"flag"
	"fmt"
	"io"
	"runtime"
	"strings"
)

// version, commit, and buildDate are release build metadata. They default
// to "dev"/"none"/"unknown" for local development builds (for example,
// "go run ./cmd/patchproof" or a plain "go build"). Release builds inject
// real values at link time via -ldflags, for example:
//
//	go build -trimpath \
//	  -ldflags "-X main.version=0.1.0 -X main.commit=<sha> -X main.buildDate=<RFC3339>" \
//	  -o patchproof ./cmd/patchproof
//
// See the Makefile and .github/workflows/release.yml for the canonical
// invocations.
var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

// versionInfo is the JSON-serializable payload printed by the "version"
// command. It intentionally mirrors the JSON output conventions used by
// every other PatchProof command.
type versionInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	GoVersion string `json:"go_version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

// currentVersionInfo returns the build metadata for the running binary.
func currentVersionInfo() versionInfo {
	return versionInfo{
		Version:   version,
		Commit:    commit,
		BuildDate: buildDate,
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}

// runVersionCommand implements "patchproof version". It takes no flags and
// prints the build metadata as indented JSON, matching every other
// PatchProof command's output convention.
func runVersionCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("version", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	return encodeIndentedJSON(stdout, currentVersionInfo())
}
