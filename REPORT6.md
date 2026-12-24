# Round 6: which frozen checks catch later defects

**Report · 24 December 2026** · [Protocol](ROUND6.md) · [Evidence](results/round6)

## Summary

Each tool's tests, models or proofs were written on clean code, frozen, and run against 38 planted defects and 10 harmless changes.

- No suite confirmed more than 9 of the 38 defects. All suites together confirmed 19.
- Fuzzing with Rapid did best: 9 defects, no false alarm.
- The best pair was fuzzing with Gobra: 14 defects.
- An exit code of 1 often did not mean that the defect had been found. An independent judge rejected 8 of 50 such results and was unsure of 4.

These are results for one codebase, one set of defects and one agent per tool. Treat small differences as ties.

## Results

A confirmed catch is a failure in at least 2 of 3 runs that the judge found to be about the planted defect.

| Suite | Confirmed | Unsure | False alarms (of 10) | Defects it could not run on | Median seconds a change |
|---|---:|---:|---:|---:|---:|
| Fuzzing and Rapid | 9 | 0 | 0 | 1 | 36 |
| Go tests | 7 | 0 | 0 | 0 | 28 |
| SPIN | 6 | 0 | 0 | 0 | 33 |
| Gobra | 6 | 1 | 1 | 12 | 42 |
| TLA+ | 4 | 0 | 0 | 0 | 26 |
| go2lean v0.35.0 | 3 | 2 | 0 | 11 | 89 |
| go2lean v0.9.0 | 2 | 1 | 0 | 8 | 68 |
| Kit's own tests | 1 | 0 | 0 | 0 | 12 |
| Goose with Perennial | 0 | 0 | 0 | 2 | 39 |
| Default linters | 0 | 0 | 0 | 0 | not timed |
| All linters | not usable: fails on every change | | 10 | | not timed |
| Gomela | 0 | 0 | none measurable | 38 | not timed |

Times are from the first run, on a machine that was also doing other work.

go2lean v0.35.0 was added after the first results, when it became clear that v0.9.0 was out of date. A different agent wrote its suite, so the difference between the two is not only the version.

## What each suite caught

| Suite | Confirmed | Unsure |
|---|---|---|
| Fuzzing and Rapid | C04 C06 C09 C17 C24 C25 C34 C35 C38 | |
| Go tests | C04 C17 C21 C22 C24 C27 C38 | |
| SPIN | C04 C17 C24 C25 C34 C38 | |
| Gobra | C01 C03 C11 C17 C18 C19 | C04 |
| TLA+ | C04 C06 C17 C24 | |
| go2lean v0.35.0 | C16 C19 C40 | C04 C34 |
| go2lean v0.9.0 | C16 C19 | C34 |
| Kit's own tests | C24 | |

The defects are described in [candidates.json](results/round3/candidates/candidates.json).

- **Only the proof tools** (Gobra, go2lean) caught C01, C03, C11, C16, C18, C19 and C40.
- **Only testing and model checking** caught C04, C06, C09, C21, C22, C24, C25, C27, C34, C35 and C38.
- **Both** caught C17.
- **Nothing confirmed** C02, C05, C07, C08, C10, C12, C13, C14, C15, C23, C26, C28, C29, C30, C31, C32, C36, C37 or C39.

## Pairs

| Pair | Confirmed |
|---|---:|
| Fuzzing and Gobra | 14 |
| Fuzzing and go2lean v0.35.0 | 12 |
| Go tests and Gobra | 12 |
| Fuzzing and Go tests | 12 |
| SPIN and Gobra | 11 |

## Results the judge rejected or doubted

The judge read each patch and failing check. For doubtful cases it repaired the defect, or made a correct change of the same shape, and reran the suite once. Verdicts are in [verdicts.json](results/round6/judge/verdicts.json).

| Result | Verdict | Why |
|---|---|---|
| Gobra N04 | False alarm | A harmless refactor made a proof fail, with no counterexample. |
| go2lean v0.9.0 C02 | No | The check needed the literal text of an unlock call. |
| Goose C09 | No | A changed data type broke the proof scripts. A correct change breaks them too. |
| TLA+ and SPIN C27 | No | They reported a harmless change of JSON shape, not the lost quoting. |
| TLA+ and Kit's tests C38 | No | They reported a slow cancel, a real effect of the patch but not the described defect. |
| go2lean v0.35.0 C13 | No | The extraction tool dropped a closure, and the reported violation was false. |
| go2lean, both versions, C34 | Unsure | The extractor dropped the background call. The claim made was false, but the call is half the defect. |
| Gobra and go2lean v0.35.0 C04 | Unsure | A corrected version gives the same violation. |

Counting any harm a patch does would add C38 to TLA+ and to Kit's tests.

False alarm rates are probably understated. The judge's own correct changes made the go2lean, Gobra, Goose, TLA+ and SPIN suites fail, and none of the 10 harmless changes was of those shapes.

## go2lean

go2lean could not read `run.go` or `probeLoop` as written, under either version. Each writer built a tool that cuts them into smaller functions, and that tool is trusted, not verified. It caused most of the "could not run" results and the errors behind C13 and C34. The missing language and library support is listed in [GO2LEAN-NEEDS.md](GO2LEAN-NEEDS.md).

Gobra's "could not run" rate was as high, and its catches are failed proofs with no counterexample. For C18 its message was the same as for its false alarm.

## Later run: go2lean v0.36.0

This run was added after the results above were seen. A new writer built a new suite from the clean code.

| | v0.35.0 | v0.36.0 |
|---|---:|---:|
| Confirmed catches | 3 | 5 |
| Unsure | 2 | 0 |
| False alarms (of 10) | 0 | 0 |
| Defects it could not run on | 11 | 17 |
| Harmless changes it could not run on | 3 | 5 |
| Median seconds a change | 89 | 44 |

v0.36.0 confirmed C03, C11, C16, C17 and C19. The judge rejected C14, where a check counted sleeps that the patch moved, and C34, where the extraction tool dropped the background call. All five confirmed defects were already caught by another suite, so the total over all suites stays at 19. Fuzzing with this suite confirms 13 defects. Verdicts are in [verdicts-I3.json](results/round6/judge/verdicts-I3.json).

go2lean still could not read `run.go` as written. The "could not run" results came from the writer's extraction tool, which did not recognise the changed code or wrote code that did not compile. The violations are checks on fixed scenarios. The contracts proved for all inputs held on every defect the judge examined.

A different agent wrote each suite, so the differences between versions are not only the versions.

## Flaky results

In the first run, one Go test failed on clean code, on C03, C10 and C30, and on three harmless changes. It passed on all of them in two reruns, so none is counted. D on C06 depends on scheduling and failed in 2 of 3 runs.

## Departures from the protocol

- The fuzzing writer took about 60 minutes and the Gobra writer about 56, against a box of 45.
- The Gobra writer listed other writers' directories, without reading their files. The go2lean v0.9.0 writer saw the names of two trial changes of another writer in the process list.
- Some suites ran on changed copies while other writers were still working. No writer was found to have read them.
- Several writers used the shared Go cache.
- Some expected values in the TLA+ suite were recorded from current code.
- The SPIN writer tuned its suite on its own trial changes.

## Limits

- One suite per tool measures one agent's work as much as the tool.
- The defects, suites and judge come from one model family.
- The judge saw suite names and defect descriptions, and ran no control for most of the catches it accepted.
- The rule of 2 in 3 removes flaky failures only. A proof or shape failure repeats every time.
- Code review has no frozen artefact, so it was not tested here.

## Recommendation

Adopt fuzzing and Rapid first. Add a proof tool second, for the defects that testing missed. Gobra added the most here. go2lean is worth retesting once it can read Kit's code without an extraction tool.

A retest after go2lean fixes should use a new suite writer. It should also add defects that the go2lean maintainer has not seen, because the fixes may otherwise be shaped by this test.

## Reproducing

[`run.py`](results/round6/run.py) applies each change to a clean copy and runs a suite's `check.sh`. Suites are in [results/round6/suites](results/round6/suites). Build caches, binaries, the bundled go2lean library and the copy of Kit's tests are left out, and paths in the scripts are those of the machine used, so the suites do not run as committed.
