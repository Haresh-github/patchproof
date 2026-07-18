package runtimeobs

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Parsed holds the aggregated events extracted from a directory of raw
// strace trace files, before final Observation status is assigned.
type Parsed struct {
	ProcessSummary ProcessSummary
	FileSummary    FileSummary
	NetworkSummary NetworkSummary
}

// processSyscalls identifies syscalls that start a new process image. Only
// the executable path is ever recorded; arguments and environment are
// never extracted.
var processSyscalls = map[string]bool{
	"execve":   true,
	"execveat": true,
}

// fileSyscalls identifies syscalls whose quoted string arguments are file
// paths.
var fileSyscalls = map[string]bool{
	"open": true, "openat": true, "openat2": true,
	"stat": true, "lstat": true, "fstatat64": true, "newfstatat": true, "statx": true,
	"access": true, "faccessat": true, "faccessat2": true,
	"unlink": true, "unlinkat": true,
	"mkdir": true, "mkdirat": true,
	"rename": true, "renameat": true, "renameat2": true,
	"readlink": true, "readlinkat": true,
	"chdir": true, "chmod": true, "fchmodat": true,
	"truncate": true, "creat": true,
}

// networkSyscalls identifies syscalls that represent an outbound network
// connection attempt.
var networkSyscalls = map[string]bool{
	"connect": true,
	"sendto":  true,
}

// syscallLineRe matches a single completed strace syscall line, for
// example: `openat(AT_FDCWD, "/workspace/go.mod", O_RDONLY) = 3`. Lines
// that do not match (signal deliveries, exit notices, unfinished/resumed
// syscalls, or genuinely malformed output) are counted as parse warnings
// rather than rejected outright.
var syscallLineRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\((.*)\)\s*=\s*(-?\d+|0x[0-9a-fA-F]+|\?)(.*)$`)

// quotedStringRe extracts double-quoted string arguments from a syscall
// argument list.
var quotedStringRe = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)

var (
	familyRe = regexp.MustCompile(`sa_family=(AF_[A-Z0-9_]+)`)
	portRe   = regexp.MustCompile(`sin6?_port=htons\((\d+)\)`)
	addrRe   = regexp.MustCompile(`sin6?_addr=[^"]*"([^"]+)"`)
	unixRe   = regexp.MustCompile(`sun_path="([^"]+)"`)
)

// benignNonSyscallLine matches strace status lines that are expected and
// should never be treated as parse warnings, such as
// `+++ exited with 0 +++` or `--- SIGCHLD {...} ---`.
var benignNonSyscallLine = regexp.MustCompile(`^(\+\+\+ .* \+\+\+|--- .* ---)$`)

// ParseTraceDir parses every raw trace file in dir (one file per traced
// process, produced by strace's -ff mode) into a deterministic, sanitized
// Parsed result. It returns the total number of lines that could not be
// interpreted as parse warnings. ParseTraceDir never returns raw trace
// text; only structured, aggregated counts.
func ParseTraceDir(dir string) (Parsed, int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Parsed{}, 0, err
	}

	execCounts := map[string]int{}
	workspaceCounts := map[string]int{}
	categoryCounts := map[string]int{}
	networkCounts := map[networkKey]int{}
	totalProcessEvents := 0
	totalFileEvents := 0
	totalNetworkEvents := 0
	warnings := 0
	tracedProcesses := 0

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		tracedProcesses++
		data, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if readErr != nil {
			warnings++
			continue
		}
		p, f, n, w := parseTraceFile(data, execCounts, workspaceCounts, categoryCounts, networkCounts)
		totalProcessEvents += p
		totalFileEvents += f
		totalNetworkEvents += n
		warnings += w
	}

	return Parsed{
		ProcessSummary: ProcessSummary{
			TotalTracedProcesses:  tracedProcesses,
			UniqueExecutablePaths: sortedExecutableCounts(execCounts),
			TotalProcessEvents:    totalProcessEvents,
		},
		FileSummary: FileSummary{
			WorkspaceFiles:       sortedWorkspaceCounts(workspaceCounts),
			SystemPathCategories: sortedCategoryCounts(categoryCounts),
			TotalFileEvents:      totalFileEvents,
		},
		NetworkSummary: NetworkSummary{
			ConnectionAttempts: sortedNetworkCounts(networkCounts),
			TotalNetworkEvents: totalNetworkEvents,
		},
	}, warnings, nil
}

// parseTraceFile parses the raw contents of a single per-process trace
// file, aggregating counts into the caller-owned maps, and returns the
// number of process, file, and network events found, plus the number of
// unrecognized lines (parse warnings).
func parseTraceFile(data []byte, execCounts, workspaceCounts, categoryCounts map[string]int, networkCounts map[networkKey]int) (processEvents, fileEvents, networkEvents, warnings int) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		match := syscallLineRe.FindStringSubmatch(line)
		if match == nil {
			if benignNonSyscallLine.MatchString(line) {
				continue
			}
			warnings++
			continue
		}
		name := match[1]
		args := match[2]
		resultCode := match[3]
		trailing := strings.TrimSpace(match[4])

		switch {
		case processSyscalls[name]:
			path := firstQuotedString(args)
			if path == "" {
				warnings++
				continue
			}
			execCounts[normalizeContainerPath(path)]++
			processEvents++
		case fileSyscalls[name]:
			paths := quotedStringRe.FindAllStringSubmatch(args, -1)
			if len(paths) == 0 {
				warnings++
				continue
			}
			for _, p := range paths {
				classifyFilePath(p[1], workspaceCounts, categoryCounts)
			}
			fileEvents++
		case networkSyscalls[name]:
			recordNetworkAttempt(args, resultCode, trailing, networkCounts)
			networkEvents++
		default:
			// Syscall categories outside files/processes/network (should not
			// normally appear given -e trace=%process,%file,%network, but
			// tolerate them without penalty).
		}
	}
	if err := scanner.Err(); err != nil {
		warnings++
	}
	return processEvents, fileEvents, networkEvents, warnings
}

func firstQuotedString(args string) string {
	match := quotedStringRe.FindStringSubmatch(args)
	if match == nil {
		return ""
	}
	return match[1]
}

func sortedExecutableCounts(counts map[string]int) []ExecutablePathCount {
	result := make([]ExecutablePathCount, 0, len(counts))
	for path, count := range counts {
		result = append(result, ExecutablePathCount{Path: path, Count: count})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result
}

func sortedWorkspaceCounts(counts map[string]int) []WorkspaceFileCount {
	result := make([]WorkspaceFileCount, 0, len(counts))
	for path, count := range counts {
		result = append(result, WorkspaceFileCount{Path: path, Count: count})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result
}

func sortedCategoryCounts(counts map[string]int) []SystemPathCategoryCount {
	result := make([]SystemPathCategoryCount, 0, len(counts))
	for category, count := range counts {
		result = append(result, SystemPathCategoryCount{Category: category, Count: count})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Category < result[j].Category })
	return result
}

type networkKey struct {
	family string
	port   int
	result string
	hash   string
}

func sortedNetworkCounts(counts map[networkKey]int) []NetworkAttempt {
	result := make([]NetworkAttempt, 0, len(counts))
	for key, count := range counts {
		result = append(result, NetworkAttempt{
			Family:          key.family,
			Port:            key.port,
			Result:          key.result,
			DestinationHash: key.hash,
			Count:           count,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Family != result[j].Family {
			return result[i].Family < result[j].Family
		}
		if result[i].Port != result[j].Port {
			return result[i].Port < result[j].Port
		}
		if result[i].Result != result[j].Result {
			return result[i].Result < result[j].Result
		}
		return result[i].DestinationHash < result[j].DestinationHash
	})
	return result
}

// recordNetworkAttempt extracts the address family, destination port, and
// syscall result from a connect/sendto argument list, hashes the
// destination address, and aggregates the attempt. The raw destination
// address is never retained.
func recordNetworkAttempt(args, resultCode, trailing string, counts map[networkKey]int) {
	family := "unknown"
	if m := familyRe.FindStringSubmatch(args); m != nil {
		family = m[1]
	}

	port := 0
	if m := portRe.FindStringSubmatch(args); m != nil {
		if parsed, err := strconv.Atoi(m[1]); err == nil {
			port = parsed
		}
	}

	destination := ""
	if m := addrRe.FindStringSubmatch(args); m != nil {
		destination = m[1]
	} else if m := unixRe.FindStringSubmatch(args); m != nil {
		destination = m[1]
	}

	result := syscallResult(resultCode, trailing)

	key := networkKey{family: family, port: port, result: result}
	if destination != "" {
		key.hash = HashDestination(destination)
	}
	counts[key]++
}

// syscallResult condenses a syscall's return code and trailing errno text
// into a short, safe result label such as "success", "ENETUNREACH", or
// "unknown".
func syscallResult(resultCode, trailing string) string {
	if resultCode == "0" {
		return "success"
	}
	fields := strings.Fields(trailing)
	if len(fields) > 0 && strings.ToUpper(fields[0]) == fields[0] && strings.HasPrefix(fields[0], "E") {
		return fields[0]
	}
	if resultCode != "" {
		return "error"
	}
	return "unknown"
}
