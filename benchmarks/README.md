# PatchProof benchmark suite

This directory contains a reproducible benchmark and seeded scenario suite
for PatchProof. It runs the existing `verify` (and `sign` /
`verify-signature`) workflows against small, harmless, self-contained
fixture repositories with known-good and known-bad changes, compares the
actual results against expectations declared in [`manifest.json`](manifest.json),
and produces a JSON and a Markdown report.

## Running the benchmark

```sh
go run ./cmd/patchproof benchmark \
  --manifest benchmarks/manifest.json \
  --image patchproof/go-observer:local \
  --output benchmark-results.json \
  --report benchmark-report.md
```

The `--image` must have a Go toolchain installed; `patchproof/go-observer:local`
(built from [images/go-observer/Dockerfile](../images/go-observer/Dockerfile))
is sufficient and is also required for the two scenarios that enable runtime
behavior observation. Scenarios that need Docker or Cosign are marked as
skipped (not scored as failures) when those tools are unavailable.

The command exits `0` only when every non-skipped scenario matched its
expected outcome, and exits non-zero otherwise.

## Layout

- `manifest.json` — the list of benchmark scenarios: their fixture, how
  PatchProof should be invoked against it, and the outcome it is expected to
  produce.
- `scenarios/<id>/base/` and `scenarios/<id>/head/` — the complete
  repository state before and after the scenario's change. The benchmark
  runner copies these into a temporary directory, commits `base` and then
  `head` to a throwaway Git history, and never modifies the original
  fixture files.
- `scenarios/<id>/policy.json` — an optional PatchProof policy file used by
  scenarios that exercise policy checks.
- `scenarios/unsafe-tampered-signed-evidence/evidence.json` — a static
  evidence fixture used by the one scenario that exercises signing instead
  of the verify workflow.

## Scenario categories

Four "safe" scenarios are expected to pass:

- a documentation-only change
- a safe, behavior-preserving Go refactor with existing test coverage
- a Go source change with a matching test-file change
- a harmless, dependency-free new feature added with its own tests

Eleven "unsafe or failing" scenarios are expected to be blocked or to fail:

- a Go source change without a matching test-file change
- a change adding a file under `.github/workflows/`
- a Go source change that breaks an existing test
- a test that exceeds its configured timeout
- a change containing an excessive number of changed files
- a change that spawns a child process (with runtime observation enabled)
- a change that accesses a workspace file at runtime (with runtime
  observation enabled)
- a change that attempts a network connection while the container network
  is disabled (with runtime observation enabled)
- a syntactically malformed policy file
- a signed evidence bundle that is tampered with after signing
- a `go.mod` change that both triggers a full-test-suite fallback and is
  blocked by policy

None of these fixtures contain malware, credentials, secrets, destructive
commands, privileged containers, Docker socket mounts, host-home mounts, or
real external network targets. The one scenario that attempts a network
connection targets a non-routable, documentation-only address
(RFC 5737 `192.0.2.0/24`) and always runs with the container network
disabled.

## Metric definitions

See the "Metrics" and "Methodology" sections of a generated
`benchmark-report.md`, and the package documentation in
[`internal/benchmark`](../internal/benchmark), for the exact definitions of
true/false positive/negative and the derived rates. These metrics describe
how reliably this specific fixture suite is classified; they are not a
measure of general-purpose model or tool accuracy.
