# Round 3 design: defects that are hard to find

**Design · 22 December 2026** · Run on 23 December and stopped after screening · [Round 3 report](REPORT3.md) · [Round 2 report](REPORT2.md)

## Question

For defects that one audit often misses, does TLA+ or Go testing find more than code review in the same time box?

Round 2 found 119 of 120 planted defect occurrences, so it could not answer this. Round 3 changes the defects, not the techniques.

## Changes from round 2

| Area | Round 2 | Round 3 |
|---|---|---|
| Defects | 10, all easy | 20, kept only after a difficulty screen |
| Snapshots | 2 | 4, with 5 defects each |
| Prompt modes | Blind and guided | Blind only. Guided made no difference in round 2 |
| Scored audits | 24 | 36 (3 arms × 4 snapshots × 3 repeats) |
| Unmatched claims | Not checked | A random sample is verified |

Each arm has 60 defect occurrences.

## Defects

The author sub-agent writes 40 candidates in 8 snapshots. A candidate must meet all of these rules:

- The failure needs at least three events in a particular order, or two parts of the code that each look correct alone.
- No single function shows the fault. No comment or name in the source contradicts it.
- A trigger test fails on the mutant and passes on the base, 20 times out of 20.
- The failure is visible to a user of Kit: a wrong result, a hang or a lost resource.

The lead checks each rule. Some rules are a matter of judgement, and the lead records each rejection.

## Difficulty screen

Each of the 8 candidate snapshots gets 3 screening audits, one from each arm. A candidate is kept if at most 1 of its 3 screening audits finds it.

This screen treats the arms equally. It replaces the idea of keeping defects that code review misses, which would favour the other arms. Screening audits are not scored.

The first 20 kept candidates go into 4 new snapshots. Each snapshot's defects must be independent, so each trigger test runs again with all 5 present. If fewer than 20 candidates pass, stop and report that. Do not lower the threshold after seeing results.

## Audits

- Arms: code review, Go tests and TLA+. All use Claude Opus 5.6 with a 30 minute time box.
- One task text per arm, predeclared and unchanged for the whole round. It includes the rule to keep all files in the job directory.
- The order is shuffled. At most 4 audits run at once, one for each CPU.
- TLA+ audits do not run Go.

## Isolation

Sub-agents share one container, so isolation is weaker than it should be.

- The author and screening files are encrypted and the plain copies deleted before scored audits start. This stops accidental reading only, because the key is in the lead's transcript in the same container.
- The shared scratchpad is checked and emptied before each batch.
- The lead checks every audit's tool calls. An audit that reads answer material is rerun, and both attempts are reported.

A stronger option is one cloud session per audit, each with only its snapshot. It needs a repository or branches to hold the snapshots.

## Adjudication

As in round 2: neutral claim rewrite, then two independent blind reviewers. A hit needs both.

In addition, a verifier takes 5 random unmatched claims marked confirmed from each audit, 180 in total. It tries to reproduce each one with a test. This gives an estimate of precision for each arm.

A person checks at least 20 random matches and every reviewer disagreement, and records the minutes.

## Analysis

The unit is the defect, not the occurrence. For each defect, compare the share of each arm's 3 audits that found it.

- Primary comparisons: TLA+ against code review, and Go tests against code review.
- Report the mean difference with a 95% bootstrap interval over the 20 defects.
- Claim a difference only if the interval excludes zero. With two comparisons, say so when one is marginal.
- Report time, tokens and verified precision beside the yield.

Twenty defects can show only a large difference. A sign test, for example, needs at least 6 defects that differ, all in the same direction. No difference found does not mean the arms are equal.

## Limits that remain

- One model family writes, audits and reviews.
- Kit is small, about 4,800 lines of Go without tests. A larger project is a different study.
- The screen selects for defects that are hard for this model at this budget. The results do not describe typical defects.

## Cost and time

These are estimates from round 2 averages of about 126,000 new tokens and 780,000 cache-read tokens per audit.

| Part | Agents | New tokens | Cache-read tokens |
|---|---:|---:|---:|
| Screening audits | 24 | 3.0 million | 19 million |
| Scored audits | 36 | 4.5 million | 28 million |
| Author, rewrite, review, verify | about 8 | 2 million or more | not estimated |

The total is about 10 million new tokens. It will probably take 2 to 4 hours.

## Fixed before the run

- The task texts and job generator are in [round3.py](round3.py).
- All candidates use one base, Kit 97fa6a4, so that kept defects can be combined.
- Four author sub-agents write 10 candidates each, one area per author: scheduling, task state and probes, configuration, and processes and shutdown.
- The 8 screening snapshots hold 5 candidates each, grouped so that their patches apply together.
- One sub-agent matches screening reports to candidates. Two reviewers are used for scored audits only.
- The task asks about all of `internal/`, not only the scheduler and port parsing.

## Candidate digests

SHA-256 of the digest list of all candidate patches, triggers, descriptions, grouping and job map, recorded before screening:

`73029b85aa57416157fab66eeb46c7663e19eb0ed43b265b0df18f984a27b198`

C20 and C33 repeat the defects in C10 and C07 and were dropped before screening, which leaves 38 candidates. The lead checked the trigger rules. The two rules that need judgement were left to the screen.

## Run log

### Screening, 23 December 2026

All 24 screening audits finished. The lead's automated check of their tool calls flagged no access to answer material.

Matching rule, fixed before matching: a report finds a candidate only if a finding it marks as confirmed states the planted cause and its effect. A hypothesis does not count.

Deviations:

- Five audits ran at once for a short period, against a limit of four.
- One audit cleared the shared Go build cache, outside its directory.
- One audit saw another audit's command line in a process list.
- One TLA+ audit ran `go env`. It compiled and ran no Go.
- Several audits had long command output saved by the tool outside their directories. They reported that they did not open it.
- The container restarted during the last audit, which repeated the test run that was cut off.

The screen kept 7 of 38 candidates, fewer than the 20 needed. No scored audit ran.
