# Round 3: too few defects survived the difficulty screen

**Report · 23 December 2026** · [Design and run log](ROUND3.md) · [Round 2 report](REPORT2.md) · [Evidence](results/round3)

## Result

Round 3 stopped after screening. The design needed 20 planted defects that at most 1 of 3 audits found. Only 7 of 38 candidates met that bar, so the 36 scored audits did not run.

Round 3 therefore does not say whether TLA+ or Go testing beats code review on hard defects.

It does show that hard defects are difficult to make for this model on this codebase. Of 38 candidates written to be hard, 26 were found by all three audits.

| Screening audits that found the candidate | Candidates |
|---|---:|
| 0 of 3 | 3 |
| 1 of 3 | 4 |
| 2 of 3 | 5 |
| 3 of 3 | 26 |
| Total | 38 |

The stop does not depend on close judgements. Even if all 5 candidates found twice were counted as found once, only 12 would pass.

## Method

Four author sub-agents wrote 40 candidate defects in [Kit](https://github.com/kitproj/kit) 97fa6a4, each with a trigger test. Every trigger passed 20 of 20 times on the base and failed 20 of 20 times on its mutant. Two candidates repeated other candidates and were dropped.

The 38 remaining candidates went into 8 snapshots of 4 or 5 defects. Each snapshot had one code review, one Go testing audit and one TLA+ audit, all using Claude Opus 5.6 with a 30 minute time box. One further sub-agent matched the 24 reports to the candidates. A match needed a finding marked as confirmed that stated the planted cause and effect.

## Candidates that passed

| ID | Defect | Found by |
|---|---|---|
| C02 | The run lock is released before the run's lifecycle hook | None |
| C17 | A probe failure is reported only after an earlier success | None |
| C32 | A dropped status event leaves a slow UI client with a stale phase | None |
| C23 | A service with an empty ports list never lets its children start | TLA+ |
| C28 | An envfile written by a dependency is rejected before the dependency runs | Code review |
| C36 | A wait limit cuts off background work of a script that exited normally | Go testing |
| C39 | The shared context for lifecycle hooks is already cancelled when the last hook runs | Go testing |

Several audits listed C23, C28, C36 or C39 only as hypotheses. For C36 and C39, the report that counted left open whether the behaviour was intended.

## Screening results by arm

These numbers describe the screen. They are not a comparison of the techniques: each candidate had one audit per arm, and the authors wrote candidates without a sampling plan.

| Arm | Candidates found, of 38 | Mean seconds | Mean new tokens | Mean cache-read tokens |
|---|---:|---:|---:|---:|
| Code review | 32 | 269 | 144,000 | 570,000 |
| Go testing | 31 | 775 | 212,000 | 1,230,000 |
| TLA+ | 29 | 532 | 184,000 | 1,320,000 |

The 24 audits used about 4.3 million new tokens and 25 million cache-read tokens. All finished within the time box. The author and matching sub-agents are not in these totals.

## What this means

No round so far has shown a yield advantage for TLA+ over code review on Kit. Rounds 2 and 3 were poorly placed to show one, because review alone found most of what was planted. Code review was also the cheapest arm in both.

My recommendation is to stop planting defects in Kit. A further study should use a larger codebase, where reading all of the relevant code within the time box is no longer possible. That is a new design, with a new question, and needs a decision before any run.

## Limits

- No person has checked any match. One sub-agent did all the matching, and there was no second reviewer.
- One model family wrote the defects, audited them and matched the reports.
- Each candidate had one audit per arm, so "found once" is a noisy measure of difficulty.
- Each snapshot held up to 5 planted defects together.
- Kit has about 4,800 lines of Go without tests, small enough for one audit to read.
- Sub-agents shared one container. The check of tool calls is automated and matches known paths and commands. It is not proof of isolation.

The deviations from the design are in the [run log](ROUND3.md#run-log). The candidates are now published in this repository, so they cannot be reused as unseen defects.
