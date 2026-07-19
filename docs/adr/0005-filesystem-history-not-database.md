# ADR 0005: Filesystem history instead of a database for the local dashboard

## Status

Accepted.

## Context

The optional local dashboard needs to show a history of prior
`verify`/`replay` runs. That requires *some* form of persistence between
CLI invocations. PatchProof otherwise has no server process, no schema
migrations, and no external service dependencies, and the dashboard is
explicitly scoped as a local, single-user, loopback-only convenience
feature — not a shared team service.

## Decision

Archive each run's evidence JSON verbatim to a flat directory
(`--history-dir`), one file per run named `run-<run_id>.json`, using
atomic writes (temp file + rename). `internal/history` provides
`Archive`/read-back helpers; `internal/dashboard` loads and indexes that
directory's contents in memory on each request. No database, ORM, or
query engine is introduced.

## Consequences

- Zero additional operational dependency: no database to install,
  configure, back up, or migrate. `rm -rf` the history directory to
  clear history entirely.
- Naturally consistent with `.gitignore`-ing the history directory: it's
  just files on disk, easy to keep out of version control by convention.
- Scales fine for its intended purpose — a local, single-developer
  archive of verification runs — but would not scale to a shared,
  concurrent, multi-writer, queryable team-wide history store. That is
  explicitly out of scope for this project (see AGENTS.md: no databases,
  queues, or shared infrastructure for this feature).
- Run lookups are O(n) over the directory rather than indexed queries;
  acceptable for the expected scale (a local developer's own run
  history), not appropriate for a large, shared archive.

## Alternatives considered

- **SQLite:** would still avoid an external database service, but adds a
  schema/migration surface and a new dependency for a feature that is
  explicitly local-only and read-only. Rejected as unnecessary
  complexity for the current scale and scope.
- **A hosted/shared database:** rejected outright — conflicts with the
  dashboard's loopback-only, single-user, no-new-infrastructure design
  constraint (see AGENTS.md).
