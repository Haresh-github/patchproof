# ADR 0004: Sign evidence with detached Sigstore bundles

## Status

Accepted.

## Context

Evidence JSON is the artifact other systems (CI gates, dashboards,
auditors) are expected to trust. Without a signature, anyone with write
access to wherever evidence is stored could alter it — change a failing
result to a passing one, for example — with no way to detect the change.

## Decision

Use [Cosign](https://github.com/sigstore/cosign) to produce a **detached**
Sigstore bundle for an evidence file (`sign`), and verify that bundle
against the evidence bytes (`verify-signature`). Support both local
key-based signing/verification and keyless signing using a CI workflow's
own OIDC identity, with verification able to pin the expected certificate
identity and OIDC issuer for the keyless case.

## Consequences

- Any modification to the evidence file after signing breaks signature
  verification, giving tamper-evidence for evidence that matters enough
  to sign.
- Keyless signing in CI ties the signature to the actual GitHub Actions
  workflow identity that produced it, without requiring PatchProof (or
  the repository) to manage a long-lived private key at all.
- Signing is a detached, additive artifact (a `.sigstore.json` bundle)
  rather than embedding a signature inside the evidence file itself, so
  the evidence JSON remains simple, unsigned-by-default JSON that any
  consumer can parse without cryptographic tooling.
- Signing is opt-in. Unsigned evidence has no tamper-evidence beyond
  ordinary filesystem permissions; a signature proves the bytes are
  unchanged and who/what signed them, not that the underlying result is
  itself correct or that the verified code is safe.
- Requires Cosign to be installed and on `PATH` wherever `sign`/
  `verify-signature` are used.

## Alternatives considered

- **A custom HMAC/signature scheme:** rejected — reinventing
  cryptographic signing is unnecessary risk when Sigstore/Cosign already
  solves this well, including keyless CI-identity-based signing.
- **Embedding the signature inside the evidence JSON:** rejected — would
  complicate evidence schema versioning and make it harder to reason
  about "these exact bytes were signed."
