# Round 6: frozen checks against changes

**Protocol · 23 December 2026** · [Round 5 results](REPORT5.md)

## Question

If each tool's tests, models or proofs are written on clean code and then frozen, which later defects do they catch?

## Changes

- 38 defects: the round 3 candidates, each applied alone to Kit 97fa6a4.
- 10 harmless changes: behaviour-preserving edits written by an agent that does not see the defects.

## Check suites

| Arm | Suite | Written by |
|---|---|---|
| Kit's own tests | The upstream tests at 97fa6a4 | Kit's authors |
| Linters | Fails on a new Staticcheck or golangci-lint diagnostic, once with the default linters and once with all | A script |
| B, D | Go tests; fuzzing and Rapid | One agent each |
| E, F | TLA+; SPIN, each with an automatic link to the code | One agent each |
| H, I, J | Gobra; go2lean; Goose with Perennial, each reading the current source | One agent each |
| G | Gomela, run on each change | A script |

Code review has no artefact to freeze, so it has no arm. All agents use Claude Opus 5.6 with a 45 minute time box. Each sees only the clean code.

Each suite is one `check.sh` that exits 0 to pass, 1 when a check fails and 2 when it cannot run. It must pass three times on the clean code. It must test behaviour or properties, never compare source text or hashes. It has 180 seconds a change, or 300 for the proof tools.

## Scoring

- A catch is exit 1 on a defect, repeated in at least 2 of 3 runs, with a failure that concerns the planted defect. An independent agent judges the last point.
- A false alarm is exit 1 on a harmless change.
- Exit 2 and time-outs are reported as "could not run", not as catches.
- Catches are reported for each arm, beside false alarms and run time.

## Limits known beforehand

One suite per arm measures one agent's work as much as the tool. The defects and the suites come from one model family. Kit's tests were written by people who did not know these defects.
