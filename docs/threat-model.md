# Threat model

PatchProof runs commands from a Git repository you point it at, inside a
Docker container, and produces evidence about the result. This document
describes the threats that design has to account for, what PatchProof
currently does about each one, and what residual risk remains.

**PatchProof does not claim to prevent all malicious behavior.** It
reduces specific, enumerated risks and improves auditability; it is not a
substitute for human code review or an independent security audit (see
[SECURITY.md](../SECURITY.md) and [docs/limitations.md](limitations.md)).

For each threat: **current mitigation**, **residual risk**, and whether
it is **fully** or **partially** addressed. Nothing in this document is
marked "fully addressed" without a mitigation that actually eliminates
the risk in normal operation; most rows are "partially addressed" by
design, because full elimination of these risks is not achievable for a
tool that must run arbitrary repository content.

## 1. Untrusted repository code

- **Current mitigation:** verification runs inside a Docker container
  with `--network none`, `--read-only` root filesystem, `--cap-drop ALL`,
  `--security-opt no-new-privileges`, and CPU/memory/pids limits. The
  repository is mounted read-only; only `/tmp` is writable (tmpfs). No
  host credentials, SSH keys, or the Docker socket are ever mounted.
- **Residual risk:** Docker container isolation is not equivalent to a
  hardened sandbox (see [SECURITY.md](../SECURITY.md)). A kernel or
  container-runtime vulnerability, or a misconfigured host Docker daemon,
  could allow container escape. PatchProof cannot detect or prevent this.
- **Status:** Partially addressed.

## 2. Malicious dependencies

- **Current mitigation:** `go test`/build commands run inside the same
  hardened, network-disabled container, so a malicious dependency's
  build/test-time code cannot reach the network from inside the
  container, and cannot read host secrets that are never mounted.
- **Residual risk:** PatchProof does not inspect dependency source,
  perform SCA/vulnerability scanning, or verify package provenance/
  checksums beyond whatever the repository's own `go.sum`/module
  verification already does. A dependency that behaves maliciously
  entirely within the container's own filesystem and CPU budget is not
  detected.
- **Status:** Partially addressed.

## 3. Unexpected process execution

- **Current mitigation:** the optional `--observe-runtime` flag records a
  sanitized summary of every traced process (`execve`/`execveat`) started
  inside the container, including the count and set of distinct
  executable paths, and surfaces that data in evidence, the SARIF-adjacent
  evidence file, and the dashboard.
- **Residual risk:** observation is **off by default**; without
  `--observe-runtime`, unexpected child processes run undetected (though
  still confined by the container's own restrictions). Even when
  enabled, `strace` only sees process activity inside the container's PID
  namespace, not the host, and a command that times out may yield only a
  partial trace.
- **Status:** Partially addressed.

## 4. Attempted network communication

- **Current mitigation:** containers run with `--network none` by
  default, so verification commands have no network path out. When
  `--observe-runtime` is enabled, connection attempts (`connect`/
  `sendto`) are recorded — family, port, and syscall result only, with
  the destination address SHA-256 hashed rather than stored in the
  clear — even though `--network none` causes them to fail.
- **Residual risk:** network attempt visibility depends on
  `--observe-runtime`, which is off by default. A determined process
  could still attempt non-IP-based exfiltration paths (for example, DNS
  over a Unix domain socket to a host-side resolver, if such a path
  existed) that this design has not been independently audited against.
- **Status:** Partially addressed.

## 5. Secret exposure

- **Current mitigation:** the runner never mounts the Docker socket, home
  directory, SSH keys, or credentials. Evidence, SARIF, telemetry spans,
  and the dashboard are deliberately constructed to exclude command
  stdout/stderr (beyond exit code/status), environment variables, full
  host filesystem paths, policy file paths, OTLP endpoint URLs (only
  sanitized host:port), and Cosign key paths. `.gitignore` excludes
  `*.key` and `*.sigstore.json` by default.
- **Residual risk:** if a command deliberately prints a secret to stdout
  and a caller chooses to capture and persist raw runner stdout/stderr
  themselves (outside of evidence/dashboard/SARIF, which already omit
  it), that exposure is outside PatchProof's control. PatchProof also
  cannot prevent a user from manually committing a secret file
  themselves; see the tracked-file check in the release checklist.
- **Status:** Partially addressed.

## 6. Evidence tampering

- **Current mitigation:** `sign`/`verify-signature` produce and check a
  detached Sigstore/Cosign bundle over the evidence file's exact bytes;
  any modification to the evidence file after signing breaks signature
  verification. Evidence writes themselves are atomic (temp file +
  rename) to avoid partial/corrupted files.
- **Residual risk:** signing is opt-in; unsigned evidence has no
  tamper-evidence beyond normal filesystem permissions. A signature
  proves the bytes are unchanged and who/what signed them — it does not
  independently re-verify that the recorded result is accurate.
- **Status:** Partially addressed.

## 7. Unsafe Docker configuration

- **Current mitigation:** all hardening flags are applied unconditionally
  by `internal/runner` and are not user-configurable via CLI flags (a
  caller cannot accidentally pass `--privileged` through PatchProof).
  Runtime observation adds exactly one additional capability
  (`SYS_PTRACE`) and nothing else, only when explicitly requested.
- **Residual risk:** PatchProof depends on the host's Docker daemon being
  itself reasonably configured (for example, not run with an
  attacker-controlled `DOCKER_HOST`, and rootless/rootful configuration
  is the operator's responsibility). PatchProof does not audit the host
  Docker installation.
- **Status:** Partially addressed.

## 8. Malicious file paths

- **Current mitigation:** the SARIF converter rejects absolute paths
  (including Windows drive letters), `~`-prefixed paths, and any `..`
  path-traversal segment before writing a path into a SARIF
  `artifactLocation.uri`, and percent-encodes path segments. The
  dashboard never accepts a client-supplied filesystem path — run
  detail lookups are resolved only through a validated run ID. The
  history archiver validates run IDs against a strict
  `^[0-9a-f]{8,64}$` pattern before using them to construct a filename.
- **Residual risk:** this covers the specific consumers above; a
  caller writing their own tooling around raw evidence JSON is
  responsible for applying similar validation to any path fields it
  reads from `changed_files`.
- **Status:** Fully addressed for PatchProof's own SARIF/dashboard/history
  consumers; out of scope for third-party tooling built on top of raw
  evidence JSON.

## 9. Compromised CI workflows

- **Current mitigation:** the PR-check workflow
  (`.github/workflows/patchproof.yml`) keeps `contents: read` on the job
  that checks out and executes pull-request code, and only the separate,
  no-checkout `sarif-upload` job (which never runs PR code) has
  `security-events: write`; that job is skipped entirely for fork pull
  requests. The keyless-signing workflow uses `id-token: write` scoped
  to that one job. The release workflow
  (`.github/workflows/release.yml`) has only `contents: write`, runs on
  tags or explicit `workflow_dispatch`, and does not publish a release
  from `workflow_dispatch` unless explicitly configured to do so on a
  tag ref.
- **Residual risk:** GitHub Actions' shared-runner model, third-party
  action supply chain (mitigated partially by pinning to specific major
  versions of official `actions/*` and `github/*` actions already used
  in this repository), and repository/organization-level secrets
  management are outside PatchProof's control. A compromised workflow
  file merged to `main` (for example, via a compromised maintainer
  account) could still misuse the permissions it's granted.
- **Status:** Partially addressed.

## Summary table

| Threat | Status |
| --- | --- |
| Untrusted repository code | Partially addressed |
| Malicious dependencies | Partially addressed |
| Unexpected process execution | Partially addressed |
| Attempted network communication | Partially addressed |
| Secret exposure | Partially addressed |
| Evidence tampering | Partially addressed |
| Unsafe Docker configuration | Partially addressed |
| Malicious file paths | Fully addressed (PatchProof's own consumers) |
| Compromised CI workflows | Partially addressed |
