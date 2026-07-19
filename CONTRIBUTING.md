# Contributing to PatchProof

Thanks for your interest in PatchProof. This project is primarily written
in Go and intentionally stays small: standard-library-first, no databases,
queues, or cloud dependencies, and no unrelated frameworks.

## Before you start

- PatchProof is an experimental developer tool (see the maturity notice in
  [README.md](README.md) and [docs/limitations.md](docs/limitations.md)).
  Please keep that framing in mind in issues, PRs, and docs changes.
- Prefer the Go standard library over new third-party dependencies.
  OpenTelemetry is the one existing exception, already vendored for
  tracing; avoid adding further external dependencies without discussion.
- Land one focused change per pull request. Avoid bundling unrelated
  refactors, formatting-only changes, and behavior changes together.

## Development setup

Requirements:

- Go, matching the version in [go.mod](go.mod).
- Docker, for the `run`/`verify`/`benchmark` commands and their integration
  tests (most unit tests do not require Docker).
- [Cosign](https://github.com/sigstore/cosign), only if you're working on
  `sign`/`verify-signature` or the signed-evidence workflow.

Clone the repository and build:

```sh
go build -o bin/patchproof ./cmd/patchproof
# or
make build
```

## Making a change

1. Create a branch off `main`.
2. Make your change, adding or updating tests for any behavior change.
3. Run the full local check before opening a pull request:

   ```sh
   make check
   ```

   `make check` runs formatting validation (`gofmt -l .`), `go vet ./...`,
   `go test ./...`, and a release build. It intentionally does not hide
   failing commands — a failing `make check` must fail your shell.

4. If your change affects the benchmark suite, also run:

   ```sh
   make benchmark
   ```

   See [benchmarks/README.md](benchmarks/README.md) for prerequisites
   (Docker and the `patchproof/go-observer:local` image).

5. Update relevant documentation in the same pull request: `README.md`,
   `docs/architecture.md`, `docs/threat-model.md`, or `CHANGELOG.md`, as
   applicable. Do not fabricate benchmark numbers — only commit results
   you actually generated locally (see
   [docs/release-checklist.md](docs/release-checklist.md)).

## Code style

- Run `gofmt -w .` before committing; CI rejects unformatted code.
- Follow the existing package layout: CLI wiring lives in
  `cmd/patchproof/`, and each subsystem lives in its own `internal/<name>`
  package with unit tests alongside it.
- Keep evidence, telemetry, and dashboard output free of secrets, host
  paths, and raw command output beyond what is already documented as
  safe to record (see [docs/threat-model.md](docs/threat-model.md)).

## Reporting bugs and requesting features

Open a GitHub issue with a clear description, the PatchProof `version`
command output, and steps to reproduce, if applicable. For security
vulnerabilities, do **not** open a public issue — see
[SECURITY.md](SECURITY.md) instead.

## Pull request checklist

- [ ] `make check` passes locally.
- [ ] Tests were added or updated for the change.
- [ ] Documentation was updated if behavior, flags, or evidence schema changed.
- [ ] No secrets, private keys, host-specific paths, or generated evidence/trace files were added to the diff.
