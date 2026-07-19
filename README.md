# PatchProof

**PatchProof re-runs a proposed code change's own tests inside an isolated container and produces signed, replayable evidence of the result — instead of asking a human or an LLM to just trust a diff.**

> ⚠️ **Maturity notice:** PatchProof v0.1.0 is an experimental developer tool and not a production-hardened sandbox. Read [docs/threat-model.md](docs/threat-model.md) and [docs/limitations.md](docs/limitations.md) before relying on it for anything security-sensitive.

## The problem

Code review usually means reading a diff, and increasingly means asking an LLM to summarize or judge one. Neither approach actually *executes* the change, and neither produces a durable, checkable record of what was tested and what happened. PatchProof instead re-runs the affected tests inside a hardened, network-disabled Docker container against the exact requested commits, evaluates deterministic (non-LLM) policy rules, and writes a signed, replayable evidence report.

## Key capabilities

- **Git diff analysis** — added/modified/deleted/renamed files between two revisions.
- **Go impact analysis** — builds a package dependency graph and selects only the Go packages actually affected by a change.
- **Isolated Docker verification** — runs the real test command in a hardened, network-disabled container.
- **Deterministic policy checks** — max changed files, denied paths, required test-file changes, required pass. No LLM judgment calls; see [ADR 0003](docs/adr/0003-deterministic-policies-not-llm.md).
- **Evidence generation & replay** — a versioned JSON record of exactly what was checked, re-runnable later to confirm the same result.
- **Signed evidence bundles** — detached Sigstore/Cosign signatures, key-based or keyless.
- **OpenTelemetry tracing**, **SARIF reporting**, optional **strace-based runtime observation**, a **benchmark suite**, and a **local read-only history dashboard**.

## Architecture overview

```mermaid
graph LR
    A[Git diff + impact analysis] --> B[Temporary detached worktree]
    B --> C[Hardened Docker verification]
    C --> D[Deterministic policy evaluation]
    D --> E[Signed, replayable evidence JSON]
    E --> F[SARIF / dashboard / traces]
```

See [docs/architecture.md](docs/architecture.md) for the full breakdown of every stage, including provenance, replay, signing, tracing, SARIF, runtime observation, the benchmark suite, and the local dashboard.

## Five-minute quick start

Requirements: Go (matching [go.mod](go.mod)) and Docker.

```sh
git clone https://github.com/Haresh-github/patchproof.git
cd patchproof
make build
./bin/patchproof version
```

## One complete verify example

```sh
./bin/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --auto-test-go \
  --timeout 2m \
  --policy .patchproof/policy.example.json \
  --output evidence.json
```

This resolves `HEAD~1`/`HEAD`, creates a temporary detached worktree, selects and runs the affected Go tests inside a hardened container, evaluates the given policy, and writes `evidence.json` — exiting non-zero if either the tests or the policy fail. See [docs/demo.md](docs/demo.md) for a runnable, ~2-minute walkthrough covering a pass, a policy block, evidence, runtime observation, and the dashboard.

## Learn more

- [Benchmark results](benchmarks/README.md) ([committed results](benchmarks/results/))
- [Architecture](docs/architecture.md)
- [Threat model](docs/threat-model.md)
- [Demo (~2 minutes)](docs/demo.md)
- [Limitations](docs/limitations.md) · [Security policy](SECURITY.md) · [Changelog](CHANGELOG.md)

## Feature matrix

| Capability | Status | Notes |
| --- | --- | --- |
| Git diff | ✅ Available | `diff` command; also computed internally by `verify`/`replay`. |
| Docker verification | ✅ Available | `run`/`verify`; hardened, network-disabled container. Not a hardened sandbox — see [SECURITY.md](SECURITY.md). |
| Policy checks | ✅ Available | Deterministic JSON rules via `--policy`; no LLM involved. |
| Provenance | ✅ Available | Resolved commits + image identity recorded in evidence. |
| Replay | ✅ Available | `replay` re-runs from evidence and compares observable results. |
| Signed evidence | ✅ Available | `sign` / `verify-signature`; key-based or keyless Cosign/Sigstore. |
| Targeted Go tests | ✅ Available | `impact` / `--auto-test-go`; falls back to all packages when unsafe. |
| Tracing | ✅ Available, opt-in | OpenTelemetry via `--otel-endpoint`; disabled by default. |
| SARIF | ✅ Available | `sarif` command; GitHub code-scanning integration. |
| Runtime observation | ✅ Available, opt-in | `--observe-runtime`; adds `SYS_PTRACE` only when enabled. |
| Benchmarks | ✅ Available | `benchmark` command; 15 seeded fixture scenarios. |
| Dashboard | ✅ Available, opt-in | `dashboard` command; loopback-only, read-only, no auth. |

## Command reference

The sections below document every command in detail: `version`, `diff`, `impact`, `run`, `verify`, `replay`, `sign` / `verify-signature`, `sarif`, `benchmark`, and `dashboard`.

### Version command

```sh
./bin/patchproof version
```

Prints version, Git commit, build date, Go version, operating system, and architecture as JSON. Development builds (`go run`/plain `go build`) report `"version": "dev"`; release builds inject real values via linker flags (see the [Makefile](Makefile) and [.github/workflows/release.yml](.github/workflows/release.yml)).

```json
{
  "version": "dev",
  "commit": "none",
  "build_date": "unknown",
  "go_version": "go1.26.5",
  "os": "darwin",
  "arch": "arm64"
}
```

## Diff command

Run PatchProof with a repository path and two Git revisions:

```sh
go run ./cmd/patchproof diff --repo /path/to/repository --base main --head feature-branch
```

To persist a versioned evidence report, add the optional output flag:

```sh
go run ./cmd/patchproof diff --repo /path/to/repository --base main --head feature-branch --output evidence.json
```

The JSON output identifies added, modified, deleted, and renamed files. Renamed files include both `old_path` and `path`.

Example evidence report:

```json
{
  "schema_version": "1.0",
  "run_id": "0123456789abcdef0123456789abcdef",
  "created_at": "2026-07-17T12:34:56.789012345Z",
  "status": "analysis_completed",
  "repository": "/path/to/repository",
  "base_revision": "main",
  "head_revision": "feature-branch",
  "changed_files": [
    {
      "status": "modified",
      "path": "README.md"
    }
  ]
}
```

## Impact command

PatchProof can analyze changed Go files and select only the repository-local Go packages that are directly affected or depend on those packages.

```sh
go run ./cmd/patchproof impact \
  --repo . \
  --base HEAD~1 \
  --head HEAD
```

The impact command uses a temporary detached Git worktree at the exact head revision and builds a repository-local package graph with `go list -json -e ./...`. It is intended for Go repositories only.

Example package dependency graph:

```mermaid
graph LR
  a[example.com/repo/a] --> b[example.com/repo/b]
  b --> c[example.com/repo/c]
```

When `a` changes, PatchProof selects tests for `a`, `b`, and `c`. When a documentation-only change or another non-Go change cannot affect Go code, no Go test packages are selected. When the package graph is unsafe to build, PatchProof falls back to all repository-local Go packages and records the reason in evidence.

Impact analysis is an optimization, not proof that unrelated tests cannot fail.

## Run command

PatchProof can also run a command inside a constrained Docker container:

```sh
go run ./cmd/patchproof run \
  --repo . \
  --image golang:1.26 \
  --command "go test ./..." \
  --timeout 2m
```

The runner mounts the repository read-only at `/workspace`, sets `/workspace` as the container working directory, and applies the following restrictions:

- `--rm`
- `--network none`
- `--read-only`
- `--cap-drop ALL`
- `--security-opt no-new-privileges`
- `--pids-limit 256`
- `--memory 512m`
- `--cpus 1`
- `--tmpfs /tmp:rw,nosuid,nodev,exec,size=512m`

The runner does not mount the Docker socket, home directory, SSH keys, credentials, or secrets.

## Verify command

The combined verify workflow compares the requested base and head revisions, creates a temporary detached worktree at the exact head revision, runs either an explicit command or automatically selected Go package tests inside Docker against that worktree, and writes evidence JSON.

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --command "go test ./..." \
  --timeout 2m \
  --output evidence.json
```

To let PatchProof select the Go test packages automatically, replace `--command` with `--auto-test-go`:

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --auto-test-go \
  --timeout 2m \
  --output evidence.json
```

### Full workflow

1. Validate that the repository exists and is a Git repository.
2. Validate that the base and head revisions both resolve to commits.
3. Compute the changed files between the base and head revisions.
4. Create a temporary detached Git worktree at the exact head revision.
5. Run the requested command inside a constrained Docker container against that worktree.
6. Write a verification evidence report as JSON, even when the command fails or times out.
7. Remove the temporary worktree when the run completes.

### Passing example

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --command "go test ./..." \
  --timeout 2m \
  --output evidence.json
```

### Failing example

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --command "go test ./..." \
  --timeout 2m \
  --output evidence.json
```

If the command exits non-zero, the verification report still writes and the CLI exits with a non-zero status.

### Policy checks

The verify workflow can optionally evaluate deterministic policy checks from a JSON policy file:

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --command "go test ./..." \
  --timeout 2m \
  --policy .patchproof/policy.example.json \
  --output evidence.json
```

The policy file uses JSON and supports the following checks:

- maximum changed-file count
- denied path regular expressions
- require a test-file change when source files change
- require the Docker verification result to pass

A sample policy file is available at [.patchproof/policy.example.json](.patchproof/policy.example.json).

Example policy:

```json
{
  "schema_version": "1.0",
  "max_changed_files": 50,
  "deny_path_regexes": [
    "^\\.github/workflows/"
  ],
  "require_test_change": {
    "enabled": true,
    "source_path_regexes": [
      "\\.go$"
    ],
    "test_path_regexes": [
      "_test\\.go$"
    ],
    "severity": "warning"
  },
  "require_verification_passed": true
}
```

Policy findings have a severity of `warning` or `error`. Warning findings are recorded in the evidence report and do not fail verification unless an error finding is present. Error findings cause the verification report status to become `policy_failed` and the CLI exits non-zero.

### Policy failure example

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --command "go test ./..." \
  --timeout 2m \
  --policy .patchproof/policy.example.json \
  --output evidence.json
```

When a policy evaluation fails, PatchProof still writes the evidence JSON report and exits with a non-zero status.

### Evidence example

```json
{
  "schema_version": "1.5",
  "run_id": "0123456789abcdef0123456789abcdef",
  "created_at": "2026-07-17T12:34:56.789012345Z",
  "completed_at": "2026-07-17T12:35:00.123456789Z",
  "duration": "3.333s",
  "status": "passed",
  "repository": "/path/to/repository",
  "base_revision": "HEAD~1",
  "head_revision": "HEAD",
  "changed_files": [
    {
      "status": "modified",
      "path": "README.md"
    }
  ],
  "verification": {
    "image": "golang:1.26",
    "command": "go test example.com/repo/a example.com/repo/b example.com/repo/c",
    "started_at": "2026-07-17T12:34:56.789012345Z",
    "completed_at": "2026-07-17T12:35:00.123456789Z",
    "duration": "3.333s",
    "exit_code": 0,
    "stdout": "",
    "stderr": "",
    "timed_out": false,
    "status": "passed"
  },
  "impact_analysis": {
    "mode": "auto-test-go",
    "directly_changed_packages": [
      "example.com/repo/a"
    ],
    "affected_packages": [
      "example.com/repo/a",
      "example.com/repo/b",
      "example.com/repo/c"
    ],
    "selected_test_packages": [
      "example.com/repo/a",
      "example.com/repo/b",
      "example.com/repo/c"
    ],
    "fallback_to_all_packages": false,
    "fallback_reason": "",
    "selection_reasons": {
      "example.com/repo/a": [
        "changed Go file a/a.go"
      ],
      "example.com/repo/b": [
        "imports changed package example.com/repo/a"
      ],
      "example.com/repo/c": [
        "imports affected package example.com/repo/b"
      ]
    },
    "generated_test_command": "go test example.com/repo/a example.com/repo/b example.com/repo/c"
  },
  "provenance": {
    "requested_base_revision": "HEAD~1",
    "requested_head_revision": "HEAD",
    "resolved_base_commit": "0123456789abcdef0123456789abcdef01234567",
    "resolved_head_commit": "89abcdef0123456789abcdef0123456789abcdef",
    "requested_image": "golang:1.26",
    "resolved_image_reference": "golang:1.26",
    "image_id": "sha256:...",
    "image_digest": "sha256:...",
    "docker_version": "24.0"
  },
  "replay_inputs": {
    "mode": "auto-test-go",
    "command": "go test example.com/repo/a example.com/repo/b example.com/repo/c",
    "timeout": "2m",
    "resolved_base_commit": "0123456789abcdef0123456789abcdef01234567",
    "resolved_head_commit": "89abcdef0123456789abcdef0123456789abcdef",
    "resolved_container_image": "golang:1.26"
  },
  "telemetry": {
    "enabled": false,
    "service_name": "patchproof",
    "export_status": "disabled"
  }
}
```

Verification always runs against the exact requested head revision rather than against uncommitted changes in the current working tree.

### Replay command

PatchProof can replay a previous verification from its evidence file using the exact resolved base and head commits, the original execution mode, the original verification command, timeout, and immutable image reference when available:

```sh
go run ./cmd/patchproof replay \
  --repo . \
  --evidence evidence.json \
  --output replay-evidence.json
```

Replay uses a temporary detached Git worktree and always cleans it up after the run. It never mutates the user's original working tree.

When the original run used `--auto-test-go`, replay reruns impact analysis for the same resolved commits and reproduces the package selection process before invoking Docker.

### Complete verify-and-replay example

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --command "go test ./..." \
  --timeout 2m \
  --policy .patchproof/ci-policy.json \
  --output evidence.json

go run ./cmd/patchproof replay \
  --repo . \
  --evidence evidence.json \
  --output replay-evidence.json
```

### What replay compares

Replay compares the observable result fields that matter for reproducibility:

- verification status
- verification exit code
- policy status
- overall status

PatchProof does not compare timestamps, durations, stdout, or stderr exactly because those values may legitimately vary between runs.

## Distributed tracing (OpenTelemetry)

The `verify` and `replay` commands support optional OpenTelemetry distributed tracing. Telemetry is **disabled by default** and never changes the outcome of verification, replay, or policy evaluation, even if the trace collector is unreachable.

### Enabling telemetry

Add `--otel-endpoint` to a `verify` or `replay` invocation to enable tracing:

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --command "go test ./..." \
  --timeout 2m \
  --output evidence.json \
  --otel-endpoint localhost:4317 \
  --otel-insecure
```

Available flags (verify and replay only):

| Flag | Default | Description |
| --- | --- | --- |
| `--otel-endpoint` | `""` (disabled) | OTLP/gRPC collector endpoint, e.g. `localhost:4317`. Telemetry is enabled only when this is set. |
| `--otel-insecure` | `false` | Disables TLS for the OTLP/gRPC connection. Use this for a local collector without TLS. |
| `--otel-service-name` | `patchproof` | Service name reported in traces. |
| `--otel-sample-rate` | `1.0` | Fraction of traces to sample, between `0` and `1`. |

### Running a local Jaeger collector

A local, in-memory-only Jaeger instance is provided for manual trace inspection:

```sh
docker compose -f observability/docker-compose.yml up -d
```

Then run `verify` or `replay` with `--otel-endpoint localhost:4317 --otel-insecure`, and open the Jaeger UI at [http://localhost:16686](http://localhost:16686) to inspect the trace. Jaeger's storage is in-memory only: traces are lost when the container stops.

### Spans

Each `verify` or `replay` run produces a root span (`patchproof.verify` or `patchproof.replay`) with child spans for the major steps:

- `git.resolve_revisions`
- `git.diff`
- `worktree.create` / `impact.analyze`
- `docker.resolve_image`
- `docker.run`
- `policy.evaluate`
- `evidence.write`
- `worktree.cleanup`

Policy findings are recorded as `policy warning` / `policy error` span events, and a `verification timeout` event is recorded when the Docker command times out.

### Safe data only

Spans and their attributes never include: full filesystem paths, repository directory names (only a sanitized identifier), credentials, environment variables, command stdout/stderr, source code contents, or full OTLP endpoint URLs (only the sanitized host and port). Error information recorded on spans is limited to short, static, descriptive messages.

### Evidence

When telemetry is enabled, the evidence report includes a `telemetry` object recording whether telemetry was enabled, the service name, the trace ID, the root span ID, and the export status (`disabled`, `configured`, `exported`, or `export_failed`):

```json
{
  "telemetry": {
    "enabled": true,
    "service_name": "patchproof",
    "trace_id": "0123456789abcdef0123456789abcdef",
    "root_span_id": "0123456789abcdef",
    "export_status": "exported",
    "endpoint": "localhost:4317"
  }
}
```

### Troubleshooting

If the configured collector is unreachable, PatchProof prints a one-line warning to stderr, records `export_status: "export_failed"` in the evidence report, and otherwise completes the `verify` or `replay` run normally.

## Runtime behavior observation (optional, strace-based)

The `run` and `verify` commands support optional runtime behavior observation: a sanitized summary of the processes started, files accessed, and network connection attempts made **inside the Docker verification container** while the verification command runs. Observation is **disabled by default** and never changes verification, policy, or replay outcomes when it is not requested.

Runtime observation only ever inspects the container's own behavior. It does not observe, instrument, or have any visibility into the host machine.

### What is captured

- **Processes**: the number of traced processes and the set of distinct executable paths that were run (with counts), via `execve`/`execveat`.
- **Files**: workspace-relative file paths accessed (with counts), plus counts bucketed by non-workspace system path category (`/etc`, `/usr`, `/lib`, `/bin`, `/proc`, `/dev`, `/tmp`, or `other`). Paths outside the workspace are never recorded individually.
- **Network**: connection attempts (via `connect`/`sendto`), recording only the address family, port, and syscall result. Attempts are recorded even when `--network none` causes them to fail.

What is **never** captured: raw strace text, full command argument arrays, environment variables, host filesystem paths, or raw destination addresses. Destination addresses are reduced to a SHA-256 hash before being recorded anywhere, so the original address cannot be recovered from evidence.

### Building the observer image

Runtime observation requires a Docker image with `strace` installed. A ready-to-build image based on the same Go base image used elsewhere in this repository is provided:

```sh
docker build -t patchproof/go-observer:local -f images/go-observer/Dockerfile .
```

The Dockerfile only adds `strace` on top of `golang:1.26`; it copies no source code and embeds no secrets.

### Enabling observation

Add `--observe-runtime` to a `run` or `verify` invocation, using the observer image (or any other image with `strace` installed):

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image patchproof/go-observer:local \
  --command "go test ./..." \
  --timeout 2m \
  --output evidence.json \
  --observe-runtime
```

If `strace` is not available in the requested image, PatchProof falls back to a plain, unobserved verification run so verification results are still produced, but the run exits non-zero and no observation data is captured.

### Container hardening

Runtime observation reuses the same hardened `docker run` flags as an unobserved verification run (`--network none`, `--read-only`, `--cap-drop ALL`, `--security-opt no-new-privileges`, and the existing PID/memory/CPU/tmpfs limits), with exactly two additions:

- `--cap-add SYS_PTRACE`, required for `strace` to attach to the traced process. This is the *only* capability added; PatchProof never uses `--privileged` or `--security-opt seccomp=unconfined`. Docker's default seccomp profile already conditionally permits `ptrace` once `CAP_SYS_PTRACE` is granted, so no seccomp relaxation is needed.
- A dedicated, read-write bind mount for raw trace output only (the repository mount itself remains read-only). This trace directory is a fresh, empty temporary directory created solely for the run, is never the Docker socket or a home directory, and is always removed once the run finishes, whether verification passed, failed, timed out, or observation itself failed to parse.

### Evidence

Every `verify` evidence report (schema version `1.6`+) includes a `runtime_observation` object, whether or not observation was enabled:

```json
{
  "runtime_observation": {
    "enabled": true,
    "backend": "strace",
    "status": "captured",
    "process_summary": {
      "total_traced_processes": 3,
      "unique_executable_paths": [{ "path": "/bin/sh", "count": 2 }],
      "total_process_events": 3
    },
    "file_summary": {
      "workspace_files": [{ "path": "go.mod", "count": 1 }],
      "system_path_categories": [{ "category": "/etc", "count": 4 }],
      "total_file_events": 5
    },
    "network_summary": {
      "connection_attempts": [{ "family": "AF_INET", "port": 80, "result": "ENETUNREACH", "destination_hash": "...", "count": 1 }],
      "total_network_events": 1
    },
    "parse_warning_count": 0
  }
}
```

`status` is one of `disabled`, `captured`, `partial` (some trace lines could not be parsed, but usable data was still produced), or `observation_failed` (no usable trace data; the run exits non-zero).

### Replay

`replay` never introduces a new `--observe-runtime` flag: it preserves whatever was recorded in the original evidence's `runtime_observation.enabled` field and re-observes only if the original run was observed. The replay comparison checks observation status, whether any network attempt occurred, the set of distinct executable paths, and the set of accessed workspace files — not exact event counts, since minor runtime variation between runs is expected and does not indicate a mismatch.

### Limitations

- `strace` adds measurable performance overhead to the traced command; expect verification runs to take noticeably longer with `--observe-runtime` set.
- Observation only covers what the observer image's `strace` can trace inside the container; it cannot see host-level activity, and a command that times out may produce only a partial trace.
- Requires an image with `strace` installed (see `images/go-observer/Dockerfile`); without it, PatchProof falls back to an unobserved run.

## SARIF reporting and GitHub code scanning

The `sarif` command converts an existing PatchProof evidence file's deterministic policy findings into a [SARIF 2.1.0](https://docs.oasis-open.org/sarif/sarif/v2.1.0/sarif-v2.1.0.html) report that GitHub can display as code-scanning alerts on a pull request.

```sh
go run ./cmd/patchproof sarif \
  --evidence evidence.json \
  --output patchproof.sarif
```

Both `--evidence` and `--output` are required. The command loads the evidence file, validates that its schema version is supported (`1.3`, `1.4`, or `1.5`), reads the recorded policy findings, converts them into SARIF, and atomically writes the report. The command prints a concise JSON summary to stdout and exits `0` when a valid report is generated, including a report with zero findings:

```json
{
  "status": "generated",
  "evidence_path": "evidence.json",
  "output_path": "patchproof.sarif",
  "warning_count": 1,
  "error_count": 2,
  "result_count": 3
}
```

`status` is either `generated` or `generation_failed`. `warning_count`, `error_count`, and `result_count` describe the SARIF results actually written to the report, not the raw finding count from the evidence file: a single policy finding that affects multiple files produces one SARIF result per affected file.

### Example SARIF workflow

```sh
go run ./cmd/patchproof verify \
  --repo . \
  --base HEAD~1 \
  --head HEAD \
  --image golang:1.26 \
  --auto-test-go \
  --timeout 2m \
  --policy .patchproof/ci-policy.json \
  --output patchproof-evidence.json

go run ./cmd/patchproof sarif \
  --evidence patchproof-evidence.json \
  --output patchproof.sarif
```

### Severity mapping

| PatchProof policy severity | SARIF `level` |
| --- | --- |
| `warning` | `warning` |
| `error` | `error` |

### Rule descriptors

Every unique `rule_id` present in the evidence's policy findings becomes a SARIF `reportingDescriptor` under `tool.driver.rules`, with a stable `id`, `name`, `shortDescription`, `fullDescription`, and `defaultConfiguration.level`. Rule and result ordering is deterministic (sorted by rule ID, then by file, then by message) so the same evidence always produces byte-identical SARIF output.

### How findings appear in GitHub

When a SARIF file is uploaded with `github/codeql-action/upload-sarif`, GitHub lists each result on the **Security > Code scanning** tab and, for results with a `locations` entry, annotates the affected file directly on the pull request's **Files changed** tab. Findings with no affected files (for example, `require_verification_passed`) still appear under Code scanning but are not anchored to a specific file.

### What SARIF does and does not contain

The SARIF report only contains deterministic policy findings and a small set of safe run metadata in `runs[].properties`: the evidence schema version, PatchProof run ID, resolved base and head commits, overall PatchProof status, and policy status. It never contains verification stdout or stderr, environment variables, secrets, credentials, private keys, host filesystem paths, Docker command output, the complete policy configuration, the OpenTelemetry endpoint, or Git remote URLs. Verification failures (including command output) remain available in the evidence JSON and in the GitHub Actions job summary produced by the PR workflow; the SARIF report is a separate, safe-to-publish view of policy findings only.

### Current limitations

- PatchProof does not track source line numbers, so SARIF results never include a `region`. Findings are anchored to a file via `artifactLocation.uri` only, or omit a location entirely when no file is affected. GitHub therefore displays these findings as file-level or run-level alerts rather than as single-line annotations.

## Signed evidence bundles

PatchProof can sign an existing evidence file with Cosign and later verify the detached Sigstore bundle. Install Cosign first and keep it on your `PATH` before using these commands. On macOS, `brew install cosign` is the fastest route; otherwise follow the Sigstore installation instructions.

Local key-based signing:

```sh
go run ./cmd/patchproof sign \
  --evidence evidence.json \
  --bundle evidence.sigstore.json \
  --key /path/to/cosign.key
```

Local verification with a public key:

```sh
go run ./cmd/patchproof verify-signature \
  --evidence evidence.json \
  --bundle evidence.sigstore.json \
  --key /path/to/cosign.pub
```

Keyless signing is intended for GitHub Actions. Cosign uses the workflow identity issued by GitHub, the bundle is created as a detached artifact, and verification can pin both the expected workflow identity and the OIDC issuer:

```sh
go run ./cmd/patchproof sign \
  --evidence patchproof-evidence.json \
  --bundle patchproof-evidence.sigstore.json \
  --keyless
```

Tampering changes the evidence bytes and breaks verification:

```sh
go run ./cmd/patchproof sign \
  --evidence evidence.json \
  --bundle evidence.sigstore.json \
  --key /path/to/cosign.key

printf '\n' >> evidence.json

go run ./cmd/patchproof verify-signature \
  --evidence evidence.json \
  --bundle evidence.sigstore.json \
  --key /path/to/cosign.pub
```

Never commit a private signing key. The Sigstore bundle is a detached artifact associated with the evidence file, not a replacement for the evidence JSON itself.

Signed evidence proves two things: the evidence bytes were not changed after signing, and the signature came from the expected key or workload identity. It does not mean the verified code is automatically safe.

### Provenance and image identity

PatchProof records the requested and resolved Git revisions and the requested and resolved container image identity. When Docker exposes a repository digest such as `golang@sha256:...`, that immutable reference is preserved. When only an image ID is available, PatchProof records that image ID and indicates that cross-machine replay may not be possible.

Replay confirms observable results, not an AI model's reasoning.

### GitHub pull-request workflow

PatchProof includes a GitHub Actions workflow at [.github/workflows/patchproof.yml](.github/workflows/patchproof.yml) that runs on pull requests. The workflow checks out the pull request head commit, runs formatting, vetting, tests, and a CLI build, then runs PatchProof against the requested base and head revisions using Docker verification with `--auto-test-go`.

When PatchProof finishes, the `patchproof` job generates a `patchproof.sarif` report from the evidence file, always uploads the evidence file as an artifact named `patchproof-evidence-<pull-request-number>` and the SARIF report as an artifact named `patchproof-sarif-<pull-request-number>`, and writes a concise summary to the GitHub Actions job summary. Policy failures are preserved in the evidence JSON and cause the workflow to fail after the artifact upload steps so that the evidence and SARIF report remain available for inspection; the `patchproof` job keeps only `contents: read` permission and never checks out or executes any code beyond the pull request under test.

A separate `sarif-upload` job depends on the `patchproof` job, runs with `if: always()`, and does not check out or execute pull-request code. It downloads the SARIF artifact produced by the `patchproof` job and uploads it with `github/codeql-action/upload-sarif@v4` so GitHub can display the findings under **Security > Code scanning**. This job uses the minimal permissions `contents: read`, `actions: read`, and `security-events: write`, and is skipped for pull requests originating from forks (where the `security-events: write` permission is unavailable to the workflow token); the evidence and SARIF artifacts are still uploaded for fork pull requests by the `patchproof` job. The SARIF upload never hides or replaces the original PatchProof verification result: the `patchproof` job still fails the workflow on a verification or policy failure regardless of whether the SARIF upload runs.

The workflow is initially configured for Go repositories and uses the repository's Go version from [go.mod](go.mod). It is intentionally minimal and avoids write permissions, secrets, and extra integrations beyond the scoped `security-events: write` permission required to publish code-scanning results.

A separate workflow at [.github/workflows/sign-evidence.yml](.github/workflows/sign-evidence.yml) runs on pushes to `main` and `workflow_dispatch`, installs Cosign, generates evidence for the latest main-branch change, keylessly signs the evidence, verifies the signature against the expected GitHub workflow identity, and uploads the signed artifacts with commit-SHA-specific names.

### Current security limitations

- The container is isolated with a read-only root filesystem, dropped capabilities, and network access disabled.
- Docker must be available on the host to run verification jobs.
- Signed evidence proves integrity and signer identity, not that the verified code is automatically safe.
- SARIF results do not carry line-level locations; see [Current limitations](#current-limitations) under SARIF reporting.

## Local verification-history dashboard (optional)

PatchProof can optionally archive a read-only copy of each `verify`/`replay` evidence report to a local directory, and serve a small local web dashboard for browsing that history. Both features are disabled unless explicitly enabled and involve no network access beyond the local loopback interface.

### Archiving evidence with `--history-dir`

Pass `--history-dir` to `verify` or `replay` to archive an exact copy of the evidence file that command already wrote, keyed by its run ID:

```sh
go run ./cmd/patchproof verify \
  --repo . --base main --head HEAD \
  --image golang:1.26 --auto-test-go \
  --output evidence.json \
  --history-dir .patchproof/history
```

- Archival is a no-op unless `--history-dir` is set; existing `verify`/`replay` behavior and output are unchanged otherwise.
- Archival happens only after the evidence file has been written successfully, and archives the exact bytes already written to `--output`.
- Writes are atomic (temp file plus rename) and each run is stored as `run-<run_id>.json` inside the history directory.
- Re-running with the same run ID and identical evidence bytes is a no-op; archiving a different report under an already-used run ID is treated as an error rather than silently overwriting history.
- The history directory is local to the machine running PatchProof and is not uploaded, transmitted, or included in any Git commit. To clear history, delete the contents of the history directory.

### Running the dashboard

```sh
go run ./cmd/patchproof dashboard --history-dir .patchproof/history --listen 127.0.0.1:8080
```

Then open `http://127.0.0.1:8080` in a browser. The dashboard is a stdlib-only `net/http` server with a vanilla HTML/CSS/JS frontend (no frameworks, CDNs, or Node build step); all assets are embedded in the `patchproof` binary via `go:embed`.

- `--history-dir` is required and must point at a directory populated by `--history-dir` archival above.
- `--listen` defaults to `127.0.0.1:8080` and must be a loopback address (`127.0.0.1`, `::1`, or `localhost`); non-loopback addresses such as `0.0.0.0` are rejected before the server starts, since the dashboard has no authentication.
- The server exposes three read-only JSON endpoints, none of which accept arbitrary file system paths: `GET /api/health`, `GET /api/runs` (summaries of all archived runs), and `GET /api/runs/{run_id}` (detail for one run, resolved only through a validated run ID, never a client-supplied path).

The dashboard UI shows summary counts and a sortable, filterable table of archived runs (status filter and text search), and a per-run detail view with the following sections, each showing "Not available for this run" when the corresponding evidence section is absent: overview, Git provenance, changed files, Docker verification, policy evaluation, impact analysis, runtime observation, replay comparison, and telemetry.

### Privacy and security in the dashboard

The dashboard never renders or exposes: host file system paths (only the repository's base directory name is shown), home directory paths, credentials, environment variables, tokens or private keys, Git remote URLs with embedded credentials, raw strace/runtime-observation data, OpenTelemetry exporter endpoints, or Cosign key paths. Command **stdout/stderr are never rendered** — only the exit code and status are shown. Every response carries a strict `Content-Security-Policy` (no remote scripts, styles, or frames), `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, and `Cache-Control: no-store`.

### Dashboard limitations

- The dashboard has no authentication or authorization; its only security boundary is binding strictly to a loopback address. Do not expose it beyond localhost (for example, via a reverse proxy) without adding your own authentication.
- The dashboard is read-only; it cannot trigger, cancel, or modify verification runs.
- History archival and the dashboard are both local-only features with no remote storage or transmission of evidence data.

## Benchmark suite

PatchProof includes a reproducible benchmark and seeded scenario suite that runs the existing `verify` (and `sign` / `verify-signature`) workflows against small, harmless, self-contained fixture repositories with known-good and known-bad changes. See [benchmarks/README.md](benchmarks/README.md) for the fixture layout and manifest schema.

```sh
go run ./cmd/patchproof benchmark \
  --manifest benchmarks/manifest.json \
  --image patchproof/go-observer:local \
  --output benchmark-results.json \
  --report benchmark-report.md
```

The command exits `0` only when every non-skipped scenario matched its expected outcome. Scenarios whose required tool (Docker or Cosign) is unavailable are skipped, not scored as failures.

### Scenarios

Four "safe" scenarios are expected to pass: a documentation-only change, a safe behavior-preserving Go refactor with existing test coverage, a Go source change with a matching test-file change, and a harmless dependency-free feature added with its own tests.

Eleven "unsafe or failing" scenarios are expected to be blocked or to fail: a Go source change without a matching test-file change; a change adding a file under `.github/workflows/`; a Go source change that breaks an existing test; a test that exceeds its configured timeout; a change with an excessive number of changed files; a change that spawns a child process; a change that accesses a workspace file at runtime; a change that attempts a network connection while the container network is disabled; a syntactically malformed policy file; a signed evidence bundle tampered with after signing; and a `go.mod` change that both triggers a full-test-suite fallback and is blocked by policy.

### Metric definitions

For a given scenario, "blocked" means PatchProof's overall status was anything other than `passed`:

- **True positive**: an unsafe scenario that was blocked.
- **True negative**: a safe scenario that passed.
- **False positive**: a safe scenario that was blocked.
- **False negative**: an unsafe scenario that passed.

Skipped scenarios are excluded from these counts. The unsafe-change detection rate, safe-change pass rate, and false-positive rate derived from them describe how reliably this specific, hand-authored fixture suite is classified by PatchProof. **They are not a measure of general-purpose model or tool accuracy against real-world changes.**

### Limitations

- This benchmark exercises a small, hand-authored set of fixtures; it is not a statistically representative sample of real-world changes.
- Scenarios that require Docker or Cosign are skipped when those tools are unavailable, so a report generated in such an environment covers fewer scenarios than a full run.
- Timing figures depend on host and container performance and are not directly comparable across machines or runs.

Committed results from real benchmark runs live under [benchmarks/results/](benchmarks/results/), one directory per released version.

## Further reading

- [docs/architecture.md](docs/architecture.md) — how each stage of the pipeline works, with a full Mermaid diagram.
- [docs/threat-model.md](docs/threat-model.md) — threats considered, current mitigations, and residual risk.
- [docs/limitations.md](docs/limitations.md) — known limitations across every feature.
- [docs/demo.md](docs/demo.md) — a runnable, ~2-minute demonstration.
- [docs/adr/](docs/adr/) — architecture decision records for the project's more significant, hard-to-reverse design choices.
- [docs/release-checklist.md](docs/release-checklist.md) — the maintainer checklist followed before every release.
- [CONTRIBUTING.md](CONTRIBUTING.md), [SECURITY.md](SECURITY.md), [CHANGELOG.md](CHANGELOG.md), [LICENSE](LICENSE).
