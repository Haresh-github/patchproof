# Architecture decision records

This directory records significant, hard-to-reverse architectural
decisions and the reasoning behind them, using a lightweight ADR format
(Status / Context / Decision / Consequences / Alternatives considered).

- [0001 — Temporary detached Git worktrees](0001-temporary-detached-git-worktrees.md)
- [0002 — Docker as development-time isolation, not a hardened sandbox](0002-docker-as-development-isolation.md)
- [0003 — Deterministic, rule-based policies instead of LLM pass/fail decisions](0003-deterministic-policies-not-llm.md)
- [0004 — Sign evidence with detached Sigstore bundles](0004-evidence-signing-detached-sigstore-bundles.md)
- [0005 — Filesystem history instead of a database for the local dashboard](0005-filesystem-history-not-database.md)

New ADRs should be numbered sequentially and added to this index.
