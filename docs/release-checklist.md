# Release checklist

Follow this checklist before tagging and publishing a new PatchProof
release. Nothing here should be automated away without careful thought —
several steps exist specifically to catch mistakes that automation
would otherwise silently miss (accidentally tracked secrets, fabricated
benchmark numbers, an unclean working tree).

## 1. Tests

```sh
make check
```

Confirms formatting, `go vet`, the full test suite, and a release build
all succeed. Do not release if any of these fail.

## 2. Benchmark

Run the real benchmark suite — never hand-edit or fabricate results:

```sh
docker build -t patchproof/go-observer:local -f images/go-observer/Dockerfile .
make benchmark
```

Then copy the generated reports into a versioned, committed results
directory (see [benchmarks/results/README.md](../benchmarks/results/README.md)):

```sh
mkdir -p benchmarks/results/vX.Y.Z
cp benchmark-results.json benchmark-report.md benchmarks/results/vX.Y.Z/
```

Review `benchmark-report.md` yourself before committing it — confirm the
scenario count, pass/fail counts, and detection rates look correct for
this run, in this environment.

## 3. Security review

- Re-read [SECURITY.md](../SECURITY.md) and [docs/threat-model.md](threat-model.md)
  and update them if this release changes any mitigation, capability, or
  boundary described there.
- Confirm no new command mounts additional host paths, adds Docker
  capabilities, or widens network access beyond what is already
  documented.

## 4. Local demo

Walk through [docs/demo.md](demo.md) end to end on the release branch.
Confirm every step still matches the documented commands and output.

## 5. Private-key check

Confirm no private key material is staged or tracked:

```sh
git status --short
git ls-files | grep -iE '\.key$|cosign|\.pem$|id_rsa|id_ed25519'
```

This should print nothing beyond expected non-secret matches (for
example, documentation that mentions `--key` by name). Never print the
contents of a suspected key file — if one shows up, treat it as a
leaked secret and rotate it, then remove it with `git rm --cached` and a
history-rewrite plan appropriate to your hosting provider.

## 6. Git status

```sh
git status --short
```

The working tree should be clean except for the intentional release
changes (version bump references in `CHANGELOG.md`, the new
`benchmarks/results/vX.Y.Z/` directory, and any documentation updates
from this checklist). Also re-check for accidentally tracked files that
don't belong in version control:

```sh
git ls-files | grep -iE 'evidence\.json$|\.sigstore\.json$|\.env$|\.trace$'
```

Investigate and remove (`git rm --cached`) anything unexpected before
proceeding.

## 7. Pull request

Open a pull request with the release-prep changes (documentation,
`CHANGELOG.md`, versioned benchmark results, any fixes found above).
Get it reviewed and merged through the normal process — this checklist
does not replace code review.

## 8. Version tag

After the release-prep PR is merged to `main`, create an **annotated**
tag matching `vX.Y.Z` (for example, `v0.1.0`) and push it:

```sh
git tag -a vX.Y.Z -m "PatchProof vX.Y.Z"
git push origin vX.Y.Z
```

Pushing the tag triggers `.github/workflows/release.yml`.

## 9. Release workflow

Watch the `release.yml` run in GitHub Actions. Confirm:

- Formatting, `go vet`, and tests all passed before any binaries were built.
- All four target binaries were built (`darwin/arm64`, `darwin/amd64`,
  `linux/amd64`, `linux/arm64`).
- `SHA256SUMS` was generated and uploaded alongside the archives.
- A GitHub release was created for the tag with the expected artifacts
  attached.

## 10. Artifact checksum verification

Download at least one release artifact and confirm its checksum matches
`SHA256SUMS` before announcing the release:

```sh
curl -LO https://github.com/Haresh-github/patchproof/releases/download/vX.Y.Z/patchproof_X.Y.Z_darwin_arm64.tar.gz
curl -LO https://github.com/Haresh-github/patchproof/releases/download/vX.Y.Z/SHA256SUMS
shasum -a 256 -c SHA256SUMS --ignore-missing
```
