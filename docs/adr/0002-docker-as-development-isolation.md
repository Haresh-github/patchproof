# ADR 0002: Docker as development-time isolation, not a hardened sandbox

## Status

Accepted.

## Context

PatchProof needs to run test/build commands from an arbitrary Git
repository. That code should not be trusted with unrestricted access to
the host: the network, secrets, other processes, or the filesystem
beyond the repository itself.

## Decision

Run verification commands inside a Docker container, mounting the
repository **read-only**, with `--network none`, `--read-only` root
filesystem, `--cap-drop ALL`, `--security-opt no-new-privileges`,
`--pids-limit`, `--memory`, `--cpus` limits, and a writable `tmpfs` only
at `/tmp`. Never mount the Docker socket, home directory, SSH keys, or
credentials. Runtime observation adds exactly one additional capability
(`SYS_PTRACE`) and nothing else, and only when explicitly requested.

Explicitly document Docker isolation as a **development-time isolation
boundary**, not a hardened security sandbox equivalent to a dedicated
microVM or gVisor-style runtime (see [SECURITY.md](../../SECURITY.md)).

## Consequences

- Widely available (most developers and CI runners already have
  Docker), low operational overhead compared to standing up a dedicated
  sandbox runtime, and sufficient isolation for the intended use case:
  running a pull request's own test suite against itself.
- Does **not** protect against a kernel or container-runtime
  vulnerability, a misconfigured host Docker daemon, or a determined
  attacker who already controls the container and finds an escape path.
  PatchProof does not claim otherwise anywhere in its documentation.
- Requires Docker to be installed and reachable on the host; PatchProof
  has no fallback "run directly on the host" mode, by design, since that
  would remove the isolation entirely.

## Alternatives considered

- **A dedicated microVM/gVisor-based sandbox:** provides stronger
  isolation guarantees but adds a much larger dependency and setup
  burden, which conflicts with keeping PatchProof a small,
  standard-library-first CLI. May be revisited in a future milestone if
  stronger isolation becomes a hard requirement.
- **Running commands directly on the host:** rejected outright — no
  meaningful isolation against untrusted repository code.
