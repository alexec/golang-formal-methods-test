# VerifyBench

Do coding agents find more real Go defects with formal methods than with the same time and token budget spent on review or testing?

VerifyBench prepares isolated audit assignments from four pinned revisions of [Kit](https://github.com/kitproj/kit) and scores independently adjudicated findings. The five public bugs from [Alex Collins’s case study](https://www.alexecollins.com/formal-verification-of-go-using-tla-and-lean-4/) are calibration cases. They may already be in training data.

## Start or resume from GitHub

[Pilot report](REPORT.md) · [Round 2 report](REPORT2.md) · [Round 3 report](REPORT3.md) · [Round 4 design](ROUND4.md) · [Round 5 early results](REPORT5.md) · [Round 6: checks against changes](REPORT6.md) · [Pilot analysis](results/adjudication/ANALYSIS.md) · [Pilot manifest](key.json) · [Review ledger](reviews.csv)

## Status and records

Round 6, which ran frozen checks against planted defects, is complete: see [REPORT6.md](REPORT6.md).

Round 2, with unpublished defects, is complete: see [REPORT2.md](REPORT2.md). Round 3 stopped after its difficulty screen, with too few hard defects to score: see [REPORT3.md](REPORT3.md). The 24-job pilot is complete. The decision on the full study is **revise**: see the [expansion decision](REPORT.md#expansion-decision) before starting more runs.

This repository holds the authoritative record. GitHub Issues is disabled for it, so older records that cite "issue N" refer to the former study tracker, which is not available.

| Record | Location |
|---|---|
| Audit reports, traces and usage | [results/pilot](results/pilot) |
| Adjudication packets, mapping and verdicts | [results/adjudication](results/adjudication) |
| Scored ledger and setup costs | [reviews.csv](reviews.csv), [setup.csv](setup.csv) |
| Original runtime and spending plan | [PILOT.md](PILOT.md) |

For new runs, claim the next pending job by run ID before starting, and commit the evidence before handing off. Local directories under runs/ are disposable.

After preparing the pilot, compare the generated key with the committed one using `diff -u key.json runs/pilot/key.json`. Stop on a mismatch. Use the root reviews.csv for adjudicated results. Place sanitized reports, traces, usage records and dated rate sources in results/pilot/RUN_ID/attempt-N/. Never upload credentials, private session transcripts or unreleased holdouts. Preserve interrupted attempts and add their costs to the same job. Score the predeclared first attempt. Report retries separately.

Use cost_usd for measured variable model and compute expense, human_minutes for operation and review. Record one-time nonlabor setup dollars, setup minutes and source in setup.csv. Keep incomplete measurements pending and explain missing data in a README.md under results/pilot/RUN_ID/. Run `python3 bench.py score .` for progress and `python3 economics.py --hourly 100 --reuse 5` for an illustrative loaded-cost comparison. Each mode is a separate scenario. The latter command withholds comparisons until both arms have all four reviews and documented setup.

## Run a pilot

Use Python 3.9+, Git, a full local Kit checkout containing the commits below, and Go 1.26+ with Kit dependencies cached for offline builds. The coordinator reads Git objects and leaves the checkout untouched.

```sh
python3 -m unittest -v
python3 calibrate.py ~/kit
python3 scheduler_checks.py ~/kit
python3 bench.py prepare ~/kit runs/pilot --arms ABE --seed 42
python3 bench.py score runs/pilot
```

The calibration builds all four snapshots and checks two malformed inputs against the actual Go port parser. The scheduler checks replay B1, B2, B3 and B5 on the affected and control snapshots. The three-arm pilot prepares 24 jobs for review, Go testing and TLA+. Scoring initially shows pending jobs. To generate the full 220-job plan use `python3 bench.py prepare ~/kit runs/full --repeats 5`.

**Keep the coordinator outside the agent sandbox.** Copy exactly one directory under `runs/pilot/jobs/` into a fresh offline environment and give the agent its TASK.md. Never mount the parent, the Kit checkout, prior reports, or this repository. The coordinator generates prompts and scores reviews. The operator supplies the agent runtime, isolation, installed tools and budget enforcement. No model API calls are made by these scripts.

## Design

Each repetition pairs blind and requirements-guided prompts across four independent sessions per technique. The blind prompt names the scope. Guided prompts add the same applicable properties on both sides of each pair. Never let an agent compare revisions. Production Go files and the embedded UI are retained. Upstream tests, Git history, proof files, tool references and contract annotations are excluded to avoid leaking regression checks.

| Snapshot | Kit commit | Expected targets |
|---|---|---|
| Core | 26497e7 | B1 duplicate run, B2 stale stall update, B3 blocked status channel, B4 invalid port |
| Core control | 83b0044 | None of B1–B4 |
| Hooks | 1cc089e | B4 invalid port, B5 premature hook cancellation |
| Hooks control | 97fa6a4 | None of B1–B5 |

Controls may still contain unrelated defects. The hooks pair requires the original lifecycle branch history. The full commit IDs, shuffled assignment order and content digests are recorded in key.json. Use the same Python version and seed to reproduce the order.

| Arm | Allowed technique |
|---|---|
| A | Review only, no execution |
| B | Go tests, race detector, synctest |
| C | Staticcheck, golangci-lint, GCatch |
| D | Go fuzzing, Rapid |
| E | TLA+ and TLC |
| F | Promela and SPIN |
| G | Gomela |
| H | Gobra |
| I | go2lean and Lean 4 |
| J | Goose and Perennial |
| K | Unrestricted combination within the same budget |

## Conduct and score

1. Pin the agent model, reasoning effort, tool versions and hardware before starting. Use fresh sessions in job order. Enforce 30 minutes and 100,000 total model tokens per job. Record actual tokens, elapsed time, cost, tool failures and time to first finding alongside the run ID. Keep setup cost separate.
2. Preserve original reports and artifacts outside the audit environment. Have a reviewer assess findings before revealing the expected targets. Confirm a concrete trigger against the actual source. A failed proof alone is insufficient. Document bounds, assumptions, missing behaviour and translation differences. Count each distinct root cause once per job.
3. Complete reviews.csv. Leave untouched rows pending. Set status to complete, failed or timeout. Enter space-separated target IDs in hits, or leave blank. Enter integer counts for independently confirmed novel bugs and false positives. Fill in cost_usd, seconds and human_minutes including zeroes. Retain partial findings and costs on interrupted jobs.
4. Run the score command again. Recall is hits divided by available target occurrences across reviewed jobs. Precision includes confirmed novel defects. Cost per detection counts repeated discoveries across sessions. Undefined ratios print NA. Compare results only at equal coverage. B4 occurs twice per repetition, so report per-bug results separately before drawing conclusions.

## Next experiments

- Add independently authored, unpublished mutations and negative controls before making general claims.
- Have an independent reviewer check the held-out reproductions in calibrate.py and scheduler_checks.py.
- For maintenance, freeze artifacts from corrected snapshots, then test unseen benign changes and regressions. Measure automatic detection, false alarms, repair time and CI cost separately from discovery.
