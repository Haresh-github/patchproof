# Security Policy

PatchProof v0.1.0 is an experimental developer tool. It is **not** a
production-hardened sandbox, and it must not be treated as a replacement
for human code review or a full, independent security audit. See
[docs/threat-model.md](docs/threat-model.md) and
[docs/limitations.md](docs/limitations.md) for what PatchProof does and
does not protect against.

## Reporting a vulnerability

Please report suspected security vulnerabilities **privately** — do not
open a public GitHub issue, pull request, or discussion for a
vulnerability report.

- Preferred: open a private report via
  [GitHub Security Advisories](https://github.com/Haresh-github/patchproof/security/advisories/new)
  for this repository ("Report a vulnerability" under the Security tab).
- If that is not available to you, contact the maintainers privately
  through the contact details on the maintainer's GitHub profile
  ([github.com/Haresh-github](https://github.com/Haresh-github)) and
  request a secure channel to share details.

When reporting, please include:

- A description of the vulnerability and its potential impact.
- Steps to reproduce, including the exact PatchProof command(s) and
  `patchproof version` output.
- Whether the issue depends on a specific Docker version, image, or host
  OS/architecture.

We will acknowledge reports as soon as practical and work with you on a
fix and coordinated disclosure timeline before any public write-up.

## Security posture and known boundaries

These points are intentionally explicit, because it is easy to
over-trust a tool that talks about "isolation," "signing," and
"verification":

- **Docker isolation is not a hardened security boundary.** PatchProof
  runs verification commands inside a Docker container with hardening
  flags (`--network none`, `--read-only`, `--cap-drop ALL`,
  `--security-opt no-new-privileges`, resource limits, no Docker socket
  or credential mounts — see [docs/architecture.md](docs/architecture.md)).
  This meaningfully reduces the blast radius of untrusted repository code
  but does **not** provide the isolation guarantees of a dedicated
  sandbox (for example, gVisor, Firecracker microVMs, or a real seccomp/
  AppArmor policy tuned per workload). Do not run PatchProof verification
  against code you do not have at least some baseline trust in, and do
  not rely on it as the only isolation layer for genuinely adversarial
  input.
- **Runtime observation adds `SYS_PTRACE` only when explicitly enabled.**
  The optional `--observe-runtime` flag (used by `run`/`verify`) adds
  exactly one Linux capability, `--cap-add SYS_PTRACE`, so `strace` can
  attach to the traced process inside the container. This capability is
  **never** added unless `--observe-runtime` is explicitly passed;
  ordinary `run`/`verify` invocations do not request it, and PatchProof
  never uses `--privileged` or relaxes the container's seccomp profile.
  Because `SYS_PTRACE` slightly widens what a compromised process inside
  the container could attempt against other processes in the same
  container's PID namespace, only enable `--observe-runtime` when you
  specifically need runtime behavior data and understand this trade-off.
- **PatchProof is not a replacement for human review or a security
  audit.** Deterministic policy checks, Docker verification, evidence
  signing, and SARIF/dashboard reporting reduce certain classes of risk
  and increase auditability, but they do not detect all malicious
  behavior, do not review code semantics, and do not replace a
  professional security review before merging untrusted or
  security-sensitive changes. See
  [docs/threat-model.md](docs/threat-model.md) for a threat-by-threat
  breakdown of what is and is not mitigated today.

## Supported versions

PatchProof is pre-1.0. Security fixes are made against the `main` branch
and released as a new tagged version; there is no long-term support
branch for older `0.x` releases at this time.

## Signing keys and secrets

- Never commit a Cosign private key, an OIDC token, or any other secret
  to this repository. `.gitignore` excludes `*.key` and `*.sigstore.json`
  by default.
- Keyless signing (`--keyless`) is intended for use only inside GitHub
  Actions using the workflow's own OIDC identity; it is not a mechanism
  for signing outside of CI.
