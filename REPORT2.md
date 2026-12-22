# Round 2: TLA+, tests and review all found the planted defects

**Report · 22 December 2026** · [Protocol](ROUND2.md) · [Pilot report](REPORT.md) · [Evidence](results/round2)

## Decision

Round 2 cannot tell the three techniques apart by yield. Every arm and mode found 19 or 20 of 20 planted defect occurrences. The defects were too easy for this auditor on a code base of this size, so there was no room for one technique to do better.

At equal yield, code review was the cheapest. It took about 169 seconds per audit, against 322 for TLA+ and 589 for Go testing. This result applies to these defects only. Do not use it to reject TLA+ or testing for harder defects.

## Method

The lead was Claude Sonnet. Claude Opus 5.6 sub-agents wrote the defects, did the 24 audits, rewrote the claims and reviewed them.

- **Material.** Two snapshots of Kit, each with 5 new defects. M1 is about 3,200 lines of Go. Each defect has a trigger test that passes on the base and fails on the mutant. The lead ran each test 3 times on both.
- **Audits.** 3 arms × 2 prompt modes × 2 snapshots × 2 repeats. A guided task listed the 5 requirements that the defects violate.
- **Adjudication.** Two sub-agents rewrote 24 reports into 629 claims without naming the technique. Two reviewers then matched the claims to the defects independently. A hit needed both.

## Results

| Arm | Mode | Defect hits | Claims marked confirmed | Seconds | New tokens | Cache-read tokens |
|---|---|---:|---:|---:|---:|---:|
| Code review | blind | 20 / 20 | 102 | 792 | 467,322 | 2,295,302 |
| Code review | guided | 20 / 20 | 75 | 559 | 394,174 | 1,936,741 |
| Go tests | blind | 19 / 20 | 90 | 2,201 | 532,317 | 3,840,869 |
| Go tests | guided | 20 / 20 | 71 | 2,511 | 526,899 | 3,023,352 |
| TLA+ | blind | 20 / 20 | 68 | 1,496 | 596,812 | 4,871,994 |
| TLA+ | guided | 20 / 20 | 55 | 1,076 | 504,526 | 2,800,935 |

Each row is the total of 4 audits. New tokens are uncached input, cache writes and output. Run `python3 round2_score.py` to reproduce the table.

The only miss was M1-D1 in s01 (Go tests, blind). The reviewers matched the same 121 claims to defects, with no disagreement.

"Claims marked confirmed" is what each audit asserted. Nobody checked the claims that do not match a planted defect. Thus this report gives no precision, false positive or new defect counts.

## Deviations

- **Answer files were exposed.** The defect author left copies of the mutants in a scratchpad that all sub-agents share. They were there while s01 to s09 ran. The lead moved them after s05 finished. No audit's tool calls read them.
- **Prompt changed mid-study.** From s10, each task prompt also told the agent to keep its files in its own directory.
- **Shared scratchpad again.** s05 wrote a helper script there. Both reviewers wrote a script to the same path. Each wrote and ran it in one command, and neither opened it separately.
- **Small boundary slips.** s14 listed its parent directory and discarded the output. s22 listed a manual page.
- **Rewriting step.** The protocol did not name the two agents that rewrote the claims.
- **No human check.** The protocol asked for one. It is not done, so human minutes are zero.
- **Token limit.** The pilot's 100,000 new token limit was not enforced. The average audit used about 126,000.
- **Concurrency.** Up to 5 audits ran at once on 4 CPUs, which can change the times.

## Uncertainty

- **Ceiling.** At 119 of 120 hits, a real difference between techniques cannot show.
- **One model family.** Opus wrote the defects and Opus found them. It may write defects that it recognises easily.
- **Small code base.** An auditor can read all of the relevant code in one pass. Review may do worse on a large code base.
- **Isolation.** The sandbox was not enforced. The check covers recorded tool calls only.
- **Blinding.** A concrete input in a claim can still hint at the technique.

## Next step

Do not add more audits on these defects. Make the task harder first:

1. Plant defects that need a specific interleaving of three or more events, and spread them over a larger code base.
2. Before the full run, try each new defect with a few review audits. Keep the set only if review finds fewer than about half. State that this selection favours the other arms.
3. Run the arms again with the same instructions, in isolated containers.
4. Have a person check the matches, and check a sample of the other claims.
