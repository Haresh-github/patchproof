# Changelog

All notable changes to PatchProof are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project uses [Semantic Versioning](https://semver.org/) once a
public tag is cut. Before `1.0.0`, minor versions may include breaking
changes to CLI flags, evidence schema, or on-disk formats.

## [Unreleased]

- Nothing yet.

## [0.1.0] - 2026-07-19

Initial public release. PatchProof is an experimental developer tool for
verifying that a proposed code change actually does what it claims,
producing signed, replayable evidence instead of relying on a diff review
alone.

### Added

- `diff`: Git diff analysis between two revisions (added/modified/deleted/renamed files).
- `impact`: Go package dependency graph analysis to select only the packages affected by a change.
- `run`: isolated, hardened Docker command execution (`--network none`, read-only root filesystem, dropped capabilities, resource limits).
- `verify`: the combined workflow — diff, temporary detached Git worktree, Docker verification (explicit command or `--auto-test-go`), deterministic policy evaluation, and evidence JSON generation.
- `replay`: re-runs a prior verification from its evidence file against the same resolved commits and image, and compares observable results.
- Deterministic JSON policy checks: maximum changed-file count, denied path patterns, required test-file changes, required verification pass.
- `sign` / `verify-signature`: detached Sigstore/Cosign evidence signing, key-based and keyless.
- OpenTelemetry distributed tracing for `verify`/`replay` (`--otel-endpoint`), disabled by default.
- `sarif`: converts evidence policy findings into a SARIF 2.1.0 report for GitHub code scanning.
- Optional strace-based runtime behavior observation (`--observe-runtime`) for `run`/`verify`, capturing sanitized process, file, and network summaries.
- `benchmark`: a reproducible, seeded scenario suite (15 fixtures) with JSON and Markdown reports.
- Optional local verification-history archive (`--history-dir`) and a stdlib-only, loopback-only, read-only `dashboard` command.
- `version`: reports version, Git commit, build date, Go version, OS, and architecture; injectable via linker flags at release build time.
- A GitHub Actions PR-check workflow (`.github/workflows/patchproof.yml`) and a signed-evidence workflow (`.github/workflows/sign-evidence.yml`).
- A `Makefile` (`fmt`, `vet`, `test`, `build`, `check`, `benchmark`, `clean`) and a tagged-release workflow (`.github/workflows/release.yml`) that builds `darwin/arm64`, `darwin/amd64`, `linux/amd64`, and `linux/arm64` binaries with SHA-256 checksums.
- Public project documentation: architecture, threat model, limitations, a two-minute demo, a release checklist, and architecture decision records under `docs/adr/`.

[Unreleased]: https://github.com/Haresh-github/patchproof/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/Haresh-github/patchproof/releases/tag/v0.1.0
