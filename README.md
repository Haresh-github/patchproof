# PatchProof

PatchProof is an open-source project that will verify software changes before they are merged. The first milestone provides a small command-line tool that compares two Git revisions and reports changed files as JSON. The second milestone adds optional evidence JSON generation for that Git analysis.

## Diff command

Run PatchProof with a repository path and two Git revisions:

```sh
go run ./cmd/patchproof diff --repo /path/to/repository --base main --head feature-branch
```

To persist a versioned evidence report, add the optional output flag:

```sh
go run ./cmd/patchproof diff --repo /path/to/repository --base main --head feature-branch --output evidence.json
```

The JSON output identifies added, modified, deleted, and renamed files. Renamed files include both `old_path` and `path`.

Example evidence report:

```json
{
  "schema_version": "1.0",
  "run_id": "0123456789abcdef0123456789abcdef",
  "created_at": "2026-07-17T12:34:56.789012345Z",
  "status": "analysis_completed",
  "repository": "/path/to/repository",
  "base_revision": "main",
  "head_revision": "feature-branch",
  "changed_files": [
    {
      "status": "modified",
      "path": "README.md"
    }
  ]
}
```

This milestone records Git analysis only and does not execute untrusted code yet.

## Run command

PatchProof can also run a command inside a constrained Docker container:

```sh
go run ./cmd/patchproof run \
  --repo . \
  --image golang:1.26 \
  --command "go test ./..." \
  --timeout 2m
```

The runner mounts the repository read-only at /workspace, sets /workspace as the container working directory, and applies the following restrictions:

- --rm
- --network none
- --read-only
- --cap-drop ALL
- --security-opt no-new-privileges
- --pids-limit 256
- --memory 512m
- --cpus 1
- --tmpfs /tmp:rw,noexec,nosuid,size=256m

The runner does not mount the Docker socket, home directory, SSH keys, credentials, or secrets. The writable /tmp mount permits execution because compilers and test frameworks create executable temporary files there.

PatchProof development has started.
