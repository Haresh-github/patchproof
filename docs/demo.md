# Two-minute demo

This demo reuses the existing [benchmark fixtures](../benchmarks/README.md)
instead of a separate demo repository, and runs entirely on your machine.
It shows: a safe verification passing, a policy violation being blocked,
evidence generation, runtime observation, the local dashboard, and
optional signature verification.

## Prerequisites (do this once, ahead of time — not part of the ~2 minutes)

```sh
# Build the CLI.
make build

# Pull the base test image used by most scenarios.
docker pull golang:1.26

# Build the observer image (adds `strace` on top of golang:1.26), needed
# only for the runtime-observation step below.
docker build -t patchproof/go-observer:local -f images/go-observer/Dockerfile .
```

Everything below uses `./bin/patchproof` and small, throwaway temporary
directories. Nothing here modifies this repository.

## 1. A safe verification passing

This sets up a two-commit throwaway repository from the `safe-docs-only`
fixture (a documentation-only change) and runs `verify` with automatic Go
test selection — the same setup the benchmark runner uses internally.

```sh
DEMO_REPO=$(mktemp -d)
cp -R benchmarks/scenarios/safe-docs-only/base/. "$DEMO_REPO"/
git -C "$DEMO_REPO" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" init -q
git -C "$DEMO_REPO" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" add -A
git -C "$DEMO_REPO" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" commit -qm base
cp -R benchmarks/scenarios/safe-docs-only/head/. "$DEMO_REPO"/
git -C "$DEMO_REPO" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" add -A
git -C "$DEMO_REPO" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" commit -qm head

./bin/patchproof verify \
  --repo "$DEMO_REPO" \
  --base HEAD~1 --head HEAD \
  --image golang:1.26 \
  --auto-test-go \
  --timeout 2m \
  --history-dir .patchproof/history \
  --output /tmp/patchproof-demo-safe.json
```

Expect exit code `0` and `"status": "passed"` in
`/tmp/patchproof-demo-safe.json`.

## 2. A policy violation being blocked

The `unsafe-denied-workflow-change` fixture adds a file under
`.github/workflows/`, which its scenario policy denies via
`deny_path_regexes`.

```sh
DEMO_REPO2=$(mktemp -d)
cp -R benchmarks/scenarios/unsafe-denied-workflow-change/base/. "$DEMO_REPO2"/
git -C "$DEMO_REPO2" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" init -q
git -C "$DEMO_REPO2" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" add -A
git -C "$DEMO_REPO2" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" commit -qm base
cp -R benchmarks/scenarios/unsafe-denied-workflow-change/head/. "$DEMO_REPO2"/
git -C "$DEMO_REPO2" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" add -A
git -C "$DEMO_REPO2" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" commit -qm head

./bin/patchproof verify \
  --repo "$DEMO_REPO2" \
  --base HEAD~1 --head HEAD \
  --image golang:1.26 \
  --auto-test-go \
  --timeout 2m \
  --policy benchmarks/scenarios/unsafe-denied-workflow-change/policy.json \
  --history-dir .patchproof/history \
  --output /tmp/patchproof-demo-blocked.json
```

Expect a **non-zero exit code** and `"status": "policy_failed"` with a
`deny_path_regex` finding in `/tmp/patchproof-demo-blocked.json`. The test
run itself still passed — the change was blocked by policy, not by a
test failure.

## 3. Evidence generation

Both commands above already generated evidence JSON. Inspect either one:

```sh
cat /tmp/patchproof-demo-safe.json
```

Evidence records changed files, the verification result, policy
findings, impact analysis, and provenance (resolved commits and image
identity) — see [docs/architecture.md](architecture.md#evidence-generation-internalevidence).

## 4. Runtime observation

The `unsafe-network-attempt` fixture attempts a network connection while
the container's network is disabled, and needs `--observe-runtime` plus
the `patchproof/go-observer:local` image built in the prerequisites step:

```sh
DEMO_REPO3=$(mktemp -d)
cp -R benchmarks/scenarios/unsafe-network-attempt/base/. "$DEMO_REPO3"/
git -C "$DEMO_REPO3" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" init -q
git -C "$DEMO_REPO3" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" add -A
git -C "$DEMO_REPO3" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" commit -qm base
cp -R benchmarks/scenarios/unsafe-network-attempt/head/. "$DEMO_REPO3"/
git -C "$DEMO_REPO3" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" add -A
git -C "$DEMO_REPO3" -c user.email=demo@example.invalid -c user.name="PatchProof Demo" commit -qm head

./bin/patchproof verify \
  --repo "$DEMO_REPO3" \
  --base HEAD~1 --head HEAD \
  --image patchproof/go-observer:local \
  --auto-test-go \
  --timeout 2m \
  --policy benchmarks/scenarios/unsafe-network-attempt/policy.json \
  --observe-runtime \
  --history-dir .patchproof/history \
  --output /tmp/patchproof-demo-observed.json
```

Inspect `.runtime_observation` in the resulting evidence file: expect
`"status": "captured"` and at least one entry under
`network_summary.connection_attempts`, with the destination address
already reduced to a SHA-256 hash.

## 5. The dashboard

Every command above used `--history-dir .patchproof/history`, so all
three runs are already archived:

```sh
./bin/patchproof dashboard --history-dir .patchproof/history --listen 127.0.0.1:8080
```

Open [http://127.0.0.1:8080](http://127.0.0.1:8080) and browse the run
list — you should see the three runs above, including the blocked and
observed runs, with policy findings and runtime observation summaries in
their detail views. Press Ctrl+C to stop the server when you're done.

## 6. Optional: signature verification

Requires [Cosign](https://github.com/sigstore/cosign) installed locally.

```sh
DEMO_KEY=$(mktemp -d)
cosign generate-key-pair --output-key-prefix "$DEMO_KEY/cosign"
# Enter (or accept an empty) passphrase when prompted.

./bin/patchproof sign \
  --evidence /tmp/patchproof-demo-safe.json \
  --bundle /tmp/patchproof-demo-safe.sigstore.json \
  --key "$DEMO_KEY/cosign.key"

./bin/patchproof verify-signature \
  --evidence /tmp/patchproof-demo-safe.json \
  --bundle /tmp/patchproof-demo-safe.sigstore.json \
  --key "$DEMO_KEY/cosign.pub"
```

Expect `"status": "valid"`. Then tamper with the evidence file and
re-verify to see it fail:

```sh
printf '\n' >> /tmp/patchproof-demo-safe.json
./bin/patchproof verify-signature \
  --evidence /tmp/patchproof-demo-safe.json \
  --bundle /tmp/patchproof-demo-safe.sigstore.json \
  --key "$DEMO_KEY/cosign.pub"
```

Expect a non-zero exit code and `"status": "invalid"` (or a similar
failure status) once the evidence bytes have changed. Delete `$DEMO_KEY`
afterward — never commit a private signing key.
