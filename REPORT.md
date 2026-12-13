# Do formal methods pay for AI-assisted Go audits?

**Interim report · 13 December 2026** · [Study tracker](https://github.com/alexec/golang-formal-methods-test/issues/1) · [Final review](https://github.com/alexec/golang-formal-methods-test/issues/8)

## Decision so far

There is no basis yet for recommending a technique on cost or defect yield. The pilot has 24 planned audits and no completed agent audits. Targeted local checks distinguished the affected versions from the controls for all five defects. These checks were written with knowledge of the bugs. They do not measure independent discovery.

## Calibration results

All four filtered snapshots compiled locally with Go 1.27.4 on macOS arm64. The same held-out test passed two malformed port strings to Port.Unstring.

| Snapshot | Commit | Empty component in :8080 | Overflow in 70000:80 |
|---|---|---|---|
| Core | 26497e7 | Accepted | Accepted |
| Core control | 83b0044 | Rejected | Rejected |
| Hooks | 1cc089e | Accepted | Accepted |
| Hooks control | 97fa6a4 | Rejected | Rejected |

The two failing rows represent one root cause, B4. The coordinator also ran [held-out scheduler checks](scheduler_checks.py) on fresh copies from a clean local clone. All 24 regenerated assignment digests matched the manifest. Public case history may contaminate discovery, so use these results only to calibrate the study.

| Target | Affected revision | Control | Evidence and scope |
|---|---|---|---|
| B1 duplicate dispatch | Two successes for one child | One success | Two parent goroutines wait for both successes. The child waits until the loop handles both events. A separate job delays shutdown. |
| B2 stall overwrite | Final phase stalled | Final phase succeeded | Replay the extracted callback with completion between the split operations or before the atomic update. This checks the overwrite, not the downstream hang. |
| B3 UI disabled | Goroutines blocked in the status send | Completed | Request 110 skipped tasks with UI off. Require a channel-send stack at the specific source line before cancellation. The number blocked varies with scheduling. |
| B5 hook cancellation | Marker absent after return | Marker present | A successful job runs a delayed hook. This tests completion on normal shutdown, not every cancellation path. |

Run `python3 scheduler_checks.py ~/kit` with Go dependencies cached. B1 and B2 use instrumentation in temporary copies. B3 and B5 exercise unmodified scheduler code. The committed pilot jobs contain none of these probes.

## Planned comparison

The approved ceiling for new model and compute charges is **$25 total** across 24 pilot jobs, including failures and retries. No paid audits have run. Reserve at most $1 per first attempt and hold $1 for contingencies. If a rate or metering limit is unknown, do not dispatch the job. Record human time separately. The ceiling is not a cost estimate.

Compare TLA+ against unaided review and Go testing separately. Each arm gets four blind and four guided assignments. At the caps the pilot allows up to 12 agent-hours and 2.4 million combined tokens, excluding retries. These are ceilings, not measured spend. The full 220-job design would allow up to 110 agent-hours and 22 million tokens before any new fixtures.

| Method | Blind reviewed | Guided reviewed | Unique targets by mode | Total cost | Cost per unique target |
|---|---:|---:|---|---|---|
| Code review | 0/4 | 0/4 | Pending | Unknown | Unknown |
| Go testing | 0/4 | 0/4 | Pending | Unknown | Unknown |
| TLA+ | 0/4 | 0/4 | Pending | Unknown | Unknown |

## Cost and benefit

For each four-job batch, add metered model and compute costs to operator and reviewer hours times a loaded hourly rate. Add one-time setup costs, including labor, divided by the number of comparable batches sharing setup. Include failures and retries. Keep common research overhead separate from adoption costs.

Compare equal coverage within a prompt mode. Count each confirmed target once across snapshots. Report novel defects separately after cross-run deduplication. List both gains and losses. If a method costs more and finds more, divide the extra cost by the net increase in unique targets. That is the break-even avoided loss per additional bug under an equal-value assumption. At equal yield, compare expense and severity directly. A cheap technique that misses a critical defect may be the worse choice.

Use measured rates where available. For sensitivity, vary labor at $50, $100 and $200 per hour and reuse over 1, 5 and 20 four-job batches. These illustrative rates do not estimate actual compensation. Price avoided incidents only with independent evidence. Track recurring maintenance and CI separately before projecting long-run value.

## Conditions for a final recommendation

Publish the final tables, per-defect evidence, false alarms, failures, uncertainty, maintenance observations and sensitivity analysis after adjudication. Document the decision on expansion, any missing measurements, the data commit and independent reproduction. No return on investment can yet be inferred.
