# PatchProof architecture

PatchProof is a single Go CLI (`cmd/patchproof`) that orchestrates a
pipeline of small, independently testable `internal/` packages. There is
no server, database, or long-running daemon except the optional, strictly
local `dashboard` command.

## Overview diagram

```mermaid
graph TD
    A[Git repository<br/>base + head revisions] -->|internal/gitdiff| B[Changed file list]
    B --> C{Go repo?}
    C -->|internal/impact| D[Package dependency graph<br/>+ selected test packages]
    B --> E[Temporary detached Git worktree<br/>at exact head revision]
    D --> E
    E --> F[internal/runner<br/>hardened Docker container]
    F -.->|optional --observe-runtime| G[internal/runtimeobs<br/>strace-based observation]
    F --> H[internal/policy<br/>deterministic policy evaluation]
    H --> I[internal/evidence<br/>evidence JSON report]
    G --> I
    D --> I
    I --> J[internal/signing<br/>detached Sigstore bundle]
    I --> K[internal/sarif<br/>SARIF 2.1.0 report]
    I --> L[internal/history<br/>local evidence archive]
    L --> M[internal/dashboard<br/>loopback-only read-only UI]
    I -.->|optional --otel-endpoint| N[internal/telemetry<br/>OpenTelemetry traces]
    I --> O[replay: re-run from evidence]
    O --> E
    P[internal/benchmark] -->|drives verify/sign/verify-signature| E
    P --> Q[JSON + Markdown reports]
```

Every stage below corresponds to one `internal/` package and, where
applicable, one CLI command.

## Git diff analysis (`internal/gitdiff`)

Given a repository path and two revisions, PatchProof shells out to `git`
to compute the changed files between them (added, modified, deleted,
renamed). This is the input to every other stage: it decides which Go
packages might be affected, which policy rules apply, and what evidence
records as `changed_files`. It never inspects uncommitted working-tree
state — only the two named revisions.

## Go impact analysis (`internal/impact`)

For Go repositories, PatchProof builds a repository-local package
dependency graph with `go list -json -e ./...` run inside a temporary
worktree at the exact head revision, then walks that graph to find every
package that is directly changed or that (transitively) imports a changed
package. The selected packages become the `go test` argument list for
`--auto-test-go`. When the graph can't be built safely (for example, a
`go.mod` change), PatchProof falls back to testing every repository-local
package and records the fallback reason in evidence. Impact analysis is
an optimization, not a proof that unrelated tests cannot fail.

## Temporary worktrees

Both `verify` and `replay` create a **temporary, detached** `git worktree`
checked out at the exact resolved head commit, run verification against
that worktree, and always remove it afterward (even on failure or
timeout). This keeps verification hermetic and reproducible: it never
touches the user's actual working tree or branch, and two runs against
the same commit see byte-identical source. See
[ADR 0001](adr/0001-temporary-detached-git-worktrees.md).

## Docker verification (`internal/runner`)

The verification command runs inside a Docker container with the
repository mounted **read-only** at `/workspace` and a hardened set of
flags: `--rm`, `--network none`, `--read-only`, `--cap-drop ALL`,
`--security-opt no-new-privileges`, a `pids`/`memory`/`cpu` limit, and a
writable `tmpfs` at `/tmp` only. No Docker socket, home directory, SSH
keys, or credentials are ever mounted. This is a development-time
isolation boundary, not a hardened security sandbox — see
[SECURITY.md](../SECURITY.md) and [ADR 0002](adr/0002-docker-as-development-isolation.md).

## Policy evaluation (`internal/policy`)

Policies are static, deterministic JSON documents (max changed-file
count, denied path regular expressions, "tests must change alongside
source" rules, and "verification must have passed") — evaluated by plain
Go code with no network calls, no LLM, and no non-determinism. The same
evidence and the same policy file always produce the same findings. See
[ADR 0003](adr/0003-deterministic-policies-not-llm.md).

## Evidence generation (`internal/evidence`)

Every `diff`, `verify`, and `replay` run can write a versioned JSON
"evidence" report: changed files, verification result, policy findings,
impact analysis, provenance, telemetry, and runtime observation, all
under a `schema_version` field so consumers (the dashboard, SARIF
converter, and replay) can detect and reject unsupported versions.
Evidence writes are atomic (temp file + rename).

## Provenance and replay

Evidence records both the *requested* base/head revisions/image and the
*resolved* commit SHAs and image reference (including a content digest
when Docker exposes one). `replay` re-runs a prior verification using
those resolved values — not the original human-readable ref, which may
have moved — and compares the observable results (verification status/exit
code, policy status, overall status) rather than exact timestamps or
output, since minor timing variation between runs is expected.

## Signing (`internal/signing`)

`sign` produces a detached Sigstore bundle for an evidence file using
Cosign, either with a local key pair or keylessly using a CI workload's
OIDC identity; `verify-signature` checks that bundle against the evidence
bytes (and, for keyless signatures, an expected certificate identity and
OIDC issuer). Signing proves the evidence bytes were not altered after
signing and that the signature came from the expected key/identity — it
does not certify that the verified code is safe. See
[ADR 0004](adr/0004-evidence-signing-detached-sigstore-bundles.md).

## OpenTelemetry tracing (`internal/telemetry`)

`verify`/`replay` can optionally emit an OTLP/gRPC trace (root span plus
child spans per stage: revision resolution, diff, worktree/impact, Docker
resolve/run, policy evaluation, evidence write, cleanup). Telemetry is
disabled by default, bounded by a short shutdown timeout so an
unreachable collector cannot hang the CLI, and only ever records
sanitized attributes (no paths, secrets, env vars, or command output).

## SARIF reporting (`internal/sarif`)

`sarif` converts an evidence file's deterministic policy findings into a
SARIF 2.1.0 report, suitable for `github/codeql-action/upload-sarif` and
GitHub's Code Scanning UI. It reads only `policy.findings` and a handful
of safe metadata fields from evidence — never stdout/stderr, the policy
file path, or the telemetry endpoint — and produces deterministic,
byte-identical output for the same input.

## Runtime observation (`internal/runtimeobs`)

An optional, `strace`-based observation layer (`--observe-runtime`) that
records a *sanitized summary* of what happened inside the verification
container: traced process count and distinct executable paths, files
accessed by workspace-relative path (with non-workspace paths only
bucketed by category), and network connection attempts (family/port/
result, with destination addresses SHA-256 hashed). It reuses the same
hardened Docker flags as an unobserved run, adding exactly one capability,
`--cap-add SYS_PTRACE`. See [SECURITY.md](../SECURITY.md).

## Benchmark suite (`internal/benchmark`)

A reproducible scenario runner that copies fixture "base" and "head"
repository snapshots into a throwaway Git history, invokes `verify` (and
for one scenario, `sign`/`verify-signature`) against them, compares the
actual outcome to the expectation declared in
[benchmarks/manifest.json](../benchmarks/manifest.json), and produces a
JSON and Markdown report. See [benchmarks/README.md](../benchmarks/README.md).

## Local history dashboard (`internal/history`, `internal/dashboard`)

`--history-dir` on `verify`/`replay` archives an exact copy of the
evidence file just written, keyed by run ID, to a local directory. The
`dashboard` command serves a small, stdlib-only (`net/http`, `go:embed`),
loopback-only, read-only web UI over that directory — no framework, no
CDN assets, no build step, and no data leaves the machine. See
[ADR 0005](adr/0005-filesystem-history-not-database.md).

## Design constraints that shape all of the above

- Standard library first; the only third-party dependency family is the
  official OpenTelemetry SDK, used solely for optional tracing.
- Every optional feature (telemetry, runtime observation, history
  archival, dashboard) is off by default and never changes the outcome
  of verification, policy evaluation, or replay when disabled.
- Nothing PatchProof writes to evidence, SARIF, traces, or the dashboard
  includes secrets, credentials, full host paths, or raw command
  output beyond what each command's own documentation says is safe.
