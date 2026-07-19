# ADR 0001: Use temporary, detached Git worktrees for verification

## Status

Accepted.

## Context

`verify` and `replay` need to run a command against the exact source
tree at a specific commit, without disturbing the user's actual checkout
(current branch, staged changes, or working-tree edits), and without
requiring the caller to `git checkout` anything themselves.

## Decision

Both commands create a temporary `git worktree` at the resolved head
commit, always in **detached HEAD** state (never checking out or moving
a named branch), run verification against that worktree's path, and
remove the worktree unconditionally once the run completes — including
on failure, timeout, or an unexpected error.

## Consequences

- Verification is hermetic: it always reflects the exact committed
  state at the resolved commit, never uncommitted working-tree changes.
- The user's active branch and working tree are never touched, so
  PatchProof can safely run inside an editor's working directory or CI
  checkout without side effects.
- Two runs against the same resolved commit see byte-identical source,
  which is what makes `replay` meaningful.
- Adds the (small, local) cost of an extra `git worktree add`/`remove`
  per run, and requires the repository to be a real Git repository with
  the requested revisions reachable.

## Alternatives considered

- **Checking out the head revision directly in the user's working
  copy:** rejected — mutates the user's repository state and risks
  losing uncommitted work.
- **Cloning the repository into a fresh temporary directory:** rejected
  as the default — more I/O and slower for large repositories than a
  worktree, which shares the existing object database.
