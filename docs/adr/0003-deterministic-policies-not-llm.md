# ADR 0003: Deterministic, rule-based policies instead of LLM pass/fail decisions

## Status

Accepted.

## Context

PatchProof needs a way to say "this change is or isn't acceptable"
beyond "the tests passed." An increasingly common approach elsewhere is
to ask an LLM to review a diff and render a judgment. That approach is
non-deterministic, unauditable (the same input can produce a different
verdict on a different run or model version), and cannot be reproduced
byte-for-byte by `replay`.

## Decision

Policies are static JSON documents evaluated by plain, deterministic Go
code in `internal/policy`: maximum changed-file count, denied path
regular expressions, "tests must change alongside matching source
files," and "the Docker verification result must have passed." No
network call, model inference, or non-deterministic input is involved in
evaluating a policy.

## Consequences

- The same evidence and the same policy file always produce the same
  findings — a hard requirement for `replay` to be meaningful, and for
  policy results to be auditable after the fact.
- Policy authors can reason about exactly what a rule does by reading
  the rule, not by guessing at model behavior.
- Rules are necessarily limited to what can be expressed
  mechanically (file counts, path patterns, presence of matching test
  files, pass/fail). They cannot assess code semantics, intent, or
  subtle logic changes the way a human reviewer can.
- Policy is not a substitute for human review — see
  [docs/limitations.md](../limitations.md).

## Alternatives considered

- **LLM-based diff review as a pass/fail gate:** rejected for the
  reasons above — non-reproducible, unauditable, and incompatible with
  deterministic replay. An LLM-based *advisory* summary (non-gating)
  could be considered separately in the future but is out of scope for
  this milestone and is not planned as a replacement for deterministic
  policy checks.
