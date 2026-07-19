# Limitations

PatchProof v0.1.0 is an experimental developer tool, not a
production-hardened sandbox, and not a replacement for human code review
or an independent security audit. This page consolidates known
limitations that are otherwise scattered across the README and threat
model, so they're easy to find in one place.

## Isolation and security

- Docker container isolation is a development-time boundary, not a
  hardened security sandbox. See [SECURITY.md](../SECURITY.md) and
  [docs/threat-model.md](threat-model.md).
- `--observe-runtime` adds the `SYS_PTRACE` Linux capability and only
  observes activity inside the container's own PID namespace; it cannot
  see host-level activity, and a timed-out command may yield only a
  partial trace.
- Requires a working Docker installation on the host to run `run`,
  `verify`, or `benchmark`; PatchProof does not manage or configure
  Docker itself.

## Impact analysis

- Go impact analysis is an optimization, not a proof that unrelated
  tests cannot fail. When the package graph can't be built safely
  (for example, a `go.mod` change), PatchProof falls back to running
  every repository-local Go package's tests.
- Impact analysis only understands repository-local Go packages; it is
  not intended for non-Go repositories or for detecting behavior changes
  in external dependencies.

## Policy evaluation

- Policy checks are deterministic and rule-based (max changed files,
  denied paths, required test changes, required pass). They cannot
  assess code semantics, intent, or subtle logic changes the way a human
  reviewer or a static analysis tool designed for that purpose can.

## Evidence, signing, and replay

- Signed evidence proves the evidence bytes were not altered after
  signing and that the signature came from the expected key or CI
  identity — it does not certify that the verified code itself is safe.
- Replay compares observable results (status, exit code, policy status)
  rather than exact timestamps, durations, or raw output, since minor
  variation between runs is expected and does not indicate tampering.
- Replay requires Docker access to the same (or an equivalent) image
  reference; if an image tag has moved and no digest was recorded,
  cross-machine replay may not reproduce byte-identical results.

## Telemetry

- OpenTelemetry tracing is disabled by default and, when enabled, only
  records sanitized attributes (no paths, secrets, environment
  variables, or command output). An unreachable collector produces a
  warning and an `export_failed` status in evidence, but never fails
  verification.

## SARIF reporting

- PatchProof does not track source line numbers, so SARIF results never
  include a `region`; findings are anchored to a file (or omit a
  location entirely) rather than a specific line.

## Benchmark suite

- The benchmark suite exercises a small, hand-authored set of 15
  fixtures. It is not a statistically representative sample of
  real-world changes, and its detection-rate metrics describe only how
  reliably this specific suite is classified — not general-purpose
  accuracy against arbitrary real-world code changes.
- Scenarios requiring Docker or Cosign are skipped (not scored as
  failures) when those tools are unavailable, so a report generated in a
  constrained environment covers fewer scenarios than a full run.
- Timing figures depend on host and container performance and are not
  comparable across machines or runs.

## Local history dashboard

- The dashboard has no authentication or authorization. Its only
  security boundary is binding strictly to a loopback address. Do not
  expose it beyond localhost without adding your own authentication.
- The dashboard is read-only: it cannot trigger, cancel, or modify
  verification runs.
- History archival and the dashboard are both local-only; there is no
  remote storage or transmission of evidence data.

## General

- PatchProof does not prevent all malicious behavior, and no individual
  feature (Docker isolation, policy checks, signing, runtime observation)
  should be relied on as a sole safeguard. Use PatchProof as one input to
  a broader review process, not a replacement for one.
