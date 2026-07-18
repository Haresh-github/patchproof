# PatchProof

PatchProof is an open-source project that verifies software changes before they are merged. The tool now supports Git diff analysis, isolated Docker verification, a combined verify workflow that writes structured evidence, replayable provenance records for prior verification runs, and Cosign-backed signed evidence bundles.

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

When PatchProof finishes, the workflow always uploads the generated evidence file as an artifact named `patchproof-evidence-<pull-request-number>` and writes a concise summary to the GitHub Actions job summary. Policy failures are preserved in the evidence JSON and cause the workflow to fail after the artifact upload step so that the evidence remains available for inspection.

The workflow is initially configured for Go repositories and uses the repository's Go version from [go.mod](go.mod). It is intentionally minimal and avoids write permissions, secrets, and extra integrations.

A separate workflow at [.github/workflows/sign-evidence.yml](.github/workflows/sign-evidence.yml) runs on pushes to `main` and `workflow_dispatch`, installs Cosign, generates evidence for the latest main-branch change, keylessly signs the evidence, verifies the signature against the expected GitHub workflow identity, and uploads the signed artifacts with commit-SHA-specific names.

### Current security limitations

- The container is isolated with a read-only root filesystem, dropped capabilities, and network access disabled.
- Docker must be available on the host to run verification jobs.
- Signed evidence proves integrity and signer identity, not that the verified code is automatically safe.

PatchProof development continues.

GitHub Actions integration test.
