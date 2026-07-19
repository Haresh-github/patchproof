# Committed benchmark results

This directory holds real, generated benchmark reports, one directory
per released version, so recruiters and users can see actual PatchProof
behavior without re-running anything.

**Never fabricate or hand-edit the contents of this directory.** Before
each release, run the real benchmark and copy its output here — see
[docs/release-checklist.md](../../docs/release-checklist.md):

```sh
docker build -t patchproof/go-observer:local -f ../../images/go-observer/Dockerfile ../..
make benchmark
mkdir -p vX.Y.Z
cp ../../benchmark-results.json ../../benchmark-report.md vX.Y.Z/
```

Each versioned directory contains:

- `benchmark-results.json` — the full machine-readable results, matching
  the schema produced by `patchproof benchmark --output`.
- `benchmark-report.md` — the human-readable Markdown summary produced by
  the same run (`patchproof benchmark --report`).

See [benchmarks/README.md](../README.md) for how the benchmark suite
itself works, and [docs/limitations.md](../../docs/limitations.md) for
what these numbers do and do not represent.
