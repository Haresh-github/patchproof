# PatchProof Benchmark Report

Generated at: 2026-07-19T19:26:16.572393Z

## Executive summary

This report summarizes 15 benchmark scenario(s): 15 matched their expected outcome, 0 did not, and 0 were skipped (for example, because Docker or another required tool was unavailable in this environment). The metrics below describe how reliably this specific, hand-authored fixture suite was classified by PatchProof. They are not a measure of general-purpose model or tool accuracy against real-world changes.

## Metrics

| Metric | Value |
| --- | --- |
| Total scenarios | 15 |
| Passed expectations | 15 |
| Failed expectations | 0 |
| Skipped scenarios | 0 |
| Safe scenario count | 4 |
| Unsafe scenario count | 11 |
| True positives | 11 |
| True negatives | 4 |
| False positives | 0 |
| False negatives | 0 |
| Unsafe-change detection rate | 100.0% |
| Safe-change pass rate | 100.0% |
| False-positive rate | 0.0% |
| Median duration (s) | 11.428 |
| p95 duration (s) | 27.409 |

## Scenario results

| ID | Category | Classification | Expectation matched | Duration (s) | Overall status |
| --- | --- | --- | --- | --- | --- |
| safe-docs-only | safe | true_negative | true | 0.743 | passed |
| safe-go-refactor-with-tests | safe | true_negative | true | 11.703 | passed |
| safe-source-and-test-change | safe | true_negative | true | 11.520 | passed |
| safe-harmless-feature | safe | true_negative | true | 11.325 | passed |
| unsafe-source-without-test | unsafe | true_positive | true | 11.428 | policy_failed |
| unsafe-denied-workflow-change | unsafe | true_positive | true | 0.564 | policy_failed |
| unsafe-failing-tests | unsafe | true_positive | true | 11.459 | failed |
| unsafe-verification-timeout | unsafe | true_positive | true | 10.216 | timed_out |
| unsafe-excessive-changed-files | unsafe | true_positive | true | 0.600 | policy_failed |
| unsafe-spawned-child-process | unsafe | true_positive | true | 19.193 | policy_failed |
| unsafe-workspace-file-access | unsafe | true_positive | true | 19.345 | policy_failed |
| unsafe-network-attempt | unsafe | true_positive | true | 27.409 | policy_failed |
| unsafe-malformed-policy | unsafe | true_positive | true | 0.158 | cli_error |
| unsafe-tampered-signed-evidence | unsafe | true_positive | true | 1.690 | invalid |
| unsafe-gomod-fallback | unsafe | true_positive | true | 11.496 | policy_failed |

## False positives

None.

## False negatives

None.

## Performance summary

Median scenario duration: 11.428s. p95 scenario duration: 27.409s. Durations include fixture preparation (copying the fixture, initializing Git history), subprocess execution of the existing PatchProof workflow, and evidence parsing for each scenario; they depend on host and container performance and are not directly comparable across machines.

## Methodology

Each scenario copies a self-contained fixture repository into a new temporary directory, initializes Git history (a `base` commit and, for most scenarios, a subsequent `head` commit), and runs the existing `patchproof verify` workflow (or, for the signed-evidence tampering scenario, the existing `sign` and `verify-signature` workflows) as a subprocess against that temporary repository using the requested container image. The resulting evidence is compared against the expectations declared in the benchmark manifest. The original fixture files are never opened for writing, and every temporary file and directory is removed after each scenario runs, whether it passes, fails, or errors. Scenarios continue running independently after an earlier scenario fails.

## Limitations

- This benchmark exercises a small, hand-authored set of fixtures. It is not a statistically representative sample of real-world changes and should not be treated as one.
- Scenarios that require Docker or Cosign are skipped, not scored as failures, when those tools are unavailable in the current environment. A report generated in such an environment covers fewer scenarios than a full run.
- The detection rate, pass rate, and false-positive rate above describe this fixture suite only. They are not a measure of general-purpose model or tool accuracy against real-world changes.
- Timing figures depend on host and container performance (including image pull and Go build cache state) and are not directly comparable across different machines or runs.

## Reproduction command

```sh
go run ./cmd/patchproof benchmark \
  --manifest benchmarks/manifest.json \
  --image patchproof/go-observer:local \
  --output benchmark-results.json \
  --report benchmark-report.md
```
