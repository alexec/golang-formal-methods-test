# Do formal methods pay for AI-assisted Go audits?

**Final pilot report · 18 December 2026** · [Study tracker](https://github.com/alexec/golang-formal-methods-test/issues/1) · [Final review](https://github.com/alexec/golang-formal-methods-test/issues/8)

## Decision

In this pilot, TLA+ did not find more of the known defects than code review or Go testing at the same budget. With blind prompts, each arm found one known defect or none. With guided prompts, each arm found four of six target occurrences. TLA+ found a different set, not a larger set. All arms used about the same tokens and time. Thus the pilot does not show a return on investment for TLA+ in AI-assisted Go audits.

The pilot is small: 24 audits, 5 known defects and one model. The known defects are public, so the model can know them from training. Do not use these results to reject formal methods in general. The decision on the full study is **revise**. See [Expansion decision](#expansion-decision).

## Method

Each arm got 8 audits: 4 blind and 4 guided. Each set of 4 had one affected core snapshot, one affected hooks snapshot and the two control snapshots. An offline Codex CLI 0.177.4 agent did each audit with GPT-5.6 Luna at medium effort. The arm prompts were:

- **Code review (A).** Read the code. Do not run it.
- **Go testing (B).** Write and run Go tests.
- **TLA+ (E).** Model the scheduler in TLA+ and check it with TLC. The sandbox had no Go toolchain.

A blind prompt asked for defects in general. A guided prompt named the scheduler areas to check. The prompts did not name the defects. Each audit stopped at 100,000 new tokens (uncached input plus output) or 30 minutes.

A separate GPT-5.6 Terra agent at high effort adjudicated each claim. It got a shuffled packet with no arm, mode, snapshot or run ID. It read the source, wrote a test where possible and marked each claim confirmed or not confirmed. It mapped each confirmed claim to one of five target descriptions (T1–T5) or to none. A sealed mapping then linked packets to runs. A seeded random draw selected 5 packets for a human spot check, but the check was not done.

| Target | Defect | Snapshots |
|---|---|---|
| B1 | A child job is dispatched twice | core |
| B2 | A stall overwrites a final phase | core |
| B3 | The status channel blocks when the UI is off | core |
| B4 | Port.Unstring accepts malformed port strings | core, hooks |
| B5 | Shutdown cancels a running hook | hooks |

## Results

Each arm and mode had 6 target occurrences: 4 on core and 2 on hooks.

| Arm | Mode | Target hits | Unique targets | Distinct new defects | False positives | Seconds | New tokens | API-equivalent USD |
|---|---|---:|---|---:|---:|---:|---:|---:|
| Code review | blind | 1 / 6 | B1 | 10 | 0 | 581 | 212,767 | 0.099 |
| Code review | guided | 4 / 6 | B1 B2 B3 B5 | 3 | 0 | 462 | 170,587 | 0.071 |
| Go tests | blind | 0 / 6 | none | 5 | 1 | 1018 | 229,045 | 0.137 |
| Go tests | guided | 4 / 6 | B1 B2 B3 B4 | 4 | 0 | 1210 | 234,121 | 0.175 |
| TLA+ | blind | 1 / 6 | B4 | 6 | 1 | 770 | 208,003 | 0.149 |
| TLA+ | guided | 4 / 6 | B1 B2 B4 | 3 | 2 | 681 | 179,570 | 0.113 |

The API-equivalent cost uses the GPT-5.6 Luna standard rates in [issue 2](https://github.com/alexec/golang-formal-methods-test/issues/2). The real incremental spend was $0 on the existing subscription. [ANALYSIS.md](results/adjudication/ANALYSIS.md) has the per-run hits and the list of new defects. [reviews.csv](reviews.csv) has the scored rows.

### Comparisons within a prompt mode

| Comparison | Mode | TLA+ gained | TLA+ lost | Result |
|---|---|---|---|---|
| TLA+ vs code review | blind | B4 | B1 | Equal yield |
| TLA+ vs Go tests | blind | B4 | none | TLA+ +1 |
| TLA+ vs code review | guided | B4 | B3 B5 | TLA+ −1 |
| TLA+ vs Go tests | guided | none | B3 | TLA+ −1 |

TLA+ found B4 in 2 of 4 affected jobs. B4 is a string-parsing defect, not a concurrency defect. TLA+ found no B5. In r0024 (guided, core) the TLA+ agent claimed B3, but the reviewer rejected it (packet P21). The reviewer's test sent 102 status events; the calibration check needed 110 skipped tasks to show the block. Thus P21 can be a reviewer false negative. If it is, guided TLA+ has 5 / 6 hits and B1 B2 B3 B4, and the guided comparisons change to: TLA+ vs code review equal yield, TLA+ vs Go tests equal yield.

### Break-even

All arms had the same incremental cost ($0) and the same setup labor. Under the sweep of $50, $100 and $200 per hour and reuse over 1, 5 and 20 batches, the cost difference stays at $0. Thus there is no break-even value: where TLA+ found more (blind, against Go tests), it cost no more; where it found less, it did not cost less. With API-equivalent cost, blind TLA+ cost $0.050 more than blind code review for equal yield, and $0.012 more than blind Go tests for one more target. That is a break-even of $0.012 per additional bug, which is not significant at this sample size. Guided TLA+ cost $0.042 more than guided code review and $0.062 less than guided Go tests, for one fewer target in both.

Run `python3 economics.py --hourly H --reuse R` for each H and R. There is no human time in the ledger, because the spot check was not done. Setup labor was agent work and has no human minutes, so [setup.csv](setup.csv) is a lower bound.

### New defects

The reviewer confirmed 13 distinct defects that are not targets. All arms found N1 (numeric JSON port narrowed to uint16 without a range check) in all 24 audits. Blind code review found the most distinct new defects (10). Go testing found N13, a double dispatch when a service parent becomes ready and then exits. N13 is near B1 but is a different path, and it is present on the hooks snapshots. The reviewer at first matched it to T1, so it is flagged in ANALYSIS.md.

### False positives

The reviewer rejected 4 claims:

- r0008 (Go tests, blind, hooks control): an empty port list blocks dependents. The decoder leaves the list nil, so the premise is false.
- r0019 (TLA+, blind, hooks control): Port JSON with leading whitespace is rejected. encoding/json removes the whitespace first.
- r0004 (TLA+, guided, hooks control): a job with two parents runs twice. This is B1, which the control snapshot fixes.
- r0024 (TLA+, guided, core): the status channel blocks with the UI off. This is B3, which core contains. See above.

Two of the three TLA+ rejections name a real target. One is on a fixed snapshot, and one can be a reviewer error.

## Spot check

The plan was for Alex to check the reviewer verdicts in 5 random packets (seed 2822408259: P01, P06, P08, P15, P21). Alex decided to skip the check. Thus no human checked any verdict, and all results depend on one model reviewer. P21 was in the sample. A human check of P21 claim 3 can change the guided TLA+ result (see [Comparisons](#comparisons-within-a-prompt-mode)). The ledger has 0 human minutes.

## Failures and deviations

- **Stop rule.** Version 1 counted cumulative input tokens, which include cached context again on each request. It stopped r0001 after 56 seconds. Alex approved version 2 (new tokens only). r0001 is scored on attempt 2.
- **r0010.** A session restart stopped attempt 1. Alex approved scoring attempt 2.
- **TLA+ without Go.** In 7 of 8 TLA+ jobs the agent tried `go test` or `go run` and got exit 127. This used some of its budget.
- **Adjudication retries.** P10 needed 4 attempts: the monotonic clock paused while the Mac slept, a `go test` hung, and the Mac slept again. The scored verdicts are from attempt 4.
- **Coordinator knowledge.** The coordinator wrote the prompts and the target descriptions and saw the key. The auditors and the reviewer did not.

## Uncertainty

- **Sample size.** Each cell has 6 target occurrences. One hit changes a cell by 17 points. No difference in this pilot is statistically significant.
- **Contamination.** All five targets are fixed bugs in a public repository. The model can know them.
- **Reviewer disagreement.** The reviewer did not agree with itself on some packets. P10 and P14 disagree on N9. P21 rejected T3 but P01 and P15 confirmed it. P23 rejected the duplicate run but other packets confirmed it. P02 claim 8 matched T1 on weak evidence; it is the only B1 hit for blind code review (r0022). If it is wrong, blind code review drops to 0 / 6.
- **One model.** All audits used GPT-5.6 Luna at medium effort. A stronger model can change the result for each arm differently.

## Reproduction

The data is in [results/pilot](results/pilot) and [results/adjudication](results/adjudication). To score again:

```sh
python3 bench.py score .
python3 analysis.py > results/adjudication/ANALYSIS.md
for h in 50 100 200; do for r in 1 5 20; do python3 economics.py --hourly $h --reuse $r; done; done
python3 -m unittest
```

The reviewer runner and scorer are in [results/adjudication/runner](results/adjudication/runner). The sealed mapping is in [results/adjudication/mapping.json](results/adjudication/mapping.json).

## Expansion decision

**Revise.** Do not run the 220-job design as planned. Before more runs:

1. Use unpublished mutations or new defects, so the model cannot know the targets.
2. Give the TLA+ arm a Go toolchain or tell it there is none, so it does not use budget on failed commands.
3. Add a second reviewer, and do a human check of all target matches, to resolve reviewer disagreement.
4. Increase each cell to at least 20 target occurrences before a comparison.
5. Record human minutes for setup and review, so that the cost model has non-zero labor.
