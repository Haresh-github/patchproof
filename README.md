# PatchProof

PatchProof is an open-source project that will verify software changes before they are merged. The first milestone provides a small command-line tool that compares two Git revisions and reports changed files as JSON.

## Diff command

Run PatchProof with a repository path and two Git revisions:

```sh
go run ./cmd/patchproof diff --repo /path/to/repository --base main --head feature-branch
```

The JSON output identifies added, modified, deleted, and renamed files. Renamed files include both `old_path` and `path`.

PatchProof development has started.
