# Round 5, early results: every tool on one snapshot

**Report · 23 December 2026** · [Round 3 report](REPORT3.md) · [Evidence](results/round5)

## Result

One audit per tool on one snapshot of [Kit](https://github.com/kitproj/kit) with 5 planted defects found between 2 and 4 of them. In no case did the matching record a planted defect as first revealed by a tool. The auditors found them by reading the code.

| Arm | Planted found, of 5 | Minutes | New tokens | What the tool did with this code |
|---|---:|---:|---:|---|
| B: Go tests (round 3) | 4 | 11 | 168,000 | Confirmed by running it |
| D: Fuzzing and Rapid | 4 | 23 | 374,000 | Ran it |
| J: Goose with Perennial | 4 | 15 | 380,000 | Translated four packages; proofs mostly on hand copies |
| K: Any combination | 4 | 16 | 200,000 | Tests, fuzzing and SPIN |
| A: Code review (round 3) | 3 | 4 | 182,000 | No tool |
| E: TLA+ (round 3) | 3 | 10 | 174,000 | Checked hand-written models |
| F: SPIN | 3 | 14 | 249,000 | Checked hand-written models |
| G: Gomela | 3 | 6 | 149,000 | Built no models |
| H: Gobra | 3 | 12 | 180,000 | Could not load the scheduler; checked hand copies |
| C: Staticcheck and golangci-lint | 2 | 10 | 206,000 | Ran it |
| I: go2lean with Lean 4 | 2 | 12 | 222,000 | Could not translate the scheduler; checked hand copies |

**Do not read this as a ranking.** It is one audit per arm, and the arms differ by at most two defects. All 11 found the same two defects (C03 and C30) or better, and none found C32.

Gomela is a useful control. It produced nothing from the code, and its auditor still found 3.

## Linters without an agent

Staticcheck and golangci-lint also ran alone over all 8 round 3 snapshots, which hold 38 planted defects. Compared with the clean code, they added a diagnostic that clearly describes 1 planted defect, a server shutdown with no time limit. They flagged the line of one more with a generic warning about contexts.

## Every tool

| Tool | Status |
|---|---|
| Go tests, fuzzing, Rapid, Staticcheck, golangci-lint | Ran |
| TLC, SPIN | Ran on models written by the agent |
| Gomela | Ran at a 2023 commit with local fixes, because the current version produces models that SPIN rejects |
| Gobra, go2lean, Goose with Perennial | Ran, mostly on code copied out by hand |
| GCatch | Installed, but analyses only code that builds with Go 1.16. No audit used it |

Goose has moved from Coq to Lean 4, so arm J used the Lean version. Setup notes are in [TOOLS.md](results/round5/TOOLS.md).

## What this means

This design measures the agent's reading more than the tool. An agent that may read the code finds what it can, then uses the tool to confirm it. More snapshots would narrow the figures without changing that.

My recommendation is to test the tools on changes instead. Write each tool's tests, models or proofs on the clean code, freeze them, then apply the planted defects one at a time and record which ones the frozen work catches. No agent reads the changed code, so any catch comes from the tool. It also matches how a team would use these tools after the first audit. The 38 defects from round 3 are ready for it. Models in TLA+ or Promela do not change when the code does, so they need a stated way to be checked against it.

## Method and limits

- Snapshot G3, one audit per arm, Claude Opus 5.6, 30 minute time box. All finished within it.
- Round 3 audits for arms A, B and E were reused. They had the same code but an earlier task text, which did not ask how each defect was found.
- One independent sub-agent matched all 11 reports without being told the arm. Reports often name their tool, so it was not fully blind. No person has checked the matches.
- The matcher recorded how each match was made from the report's own labels, so the auditors judged this themselves.
- C32 was counted for nobody. Four reports describe a related stale display that its patch may also cause.
- C36 was counted when a report listed it as a finding, including ones marked as possibly intended.
- The candidates are published in this repository. The working tree hid them during the audits, and an automated check of tool calls flagged no access. It is not proof of isolation.
- The Goose audit built files in the shared tool directory. Some audits read their own saved command output outside their directory.
- Arm names follow `bench.py`.
