# Round 2 protocol

Written before any round 2 audit ran. It follows the [expansion decision](REPORT.md#expansion-decision). The lead coordinates, and a fresh Claude Opus sub-agent does each task.

## Question

With the same instructions and time box, does TLA+ find more unpublished defects than code review or Go testing?

## Material

- Two mutant snapshots. M1 is Kit 83b0044 and M2 is Kit 97fa6a4, each with 5 planted defects.
- An Opus sub-agent writes the defects. Each has a trigger test that fails on the mutant and passes on the base.
- The defect list and patches stay outside this repository until the last audit ends. Their SHA-256 digests are committed before the first audit.

## Audits

24 audits: 3 arms (code review, Go tests, TLA+) × 2 prompt modes (blind, guided) × 2 snapshots × 2 repeats. Each arm and mode has 20 defect occurrences.

- Each audit gets one fresh sub-agent and one directory with a random name, holding only the source and the task.
- The order is shuffled. The time box is 30 minutes.
- A guided task lists the 5 requirements that the planted defects violate, without locations.
- The TLA+ task states that the agent must not run Go.

## Adjudication

Two Opus reviewers work independently. They get shuffled claims with no arm, mode or run ID. A hit needs both reviewers to match the claim to a planted defect. The lead reports every disagreement. A person checks the matches and records the minutes.

## Limits

- The sandbox is not enforced. Sub-agents share the container's filesystem and network. Each task forbids access outside its directory, and the lead checks what each agent ran where a record exists. Unverified runs are reported as such.
- The token limit cannot be enforced, so token use is recorded and not capped. Results are not directly comparable with the pilot.
- The same model family writes the defects, audits and reviews. This can favour defects that the auditors recognise.
- The 5 occurrences in one audit are not independent, and there are only 10 distinct defects.

## Sealed material

SHA-256 digests recorded before the first audit. `key2.json` maps jobs to arm, mode and snapshot.

```
7c2235bd2e0081df41dd15cb6e211bb976b5c4a768030d72ddf3c294c19df0f6  M1/defects.json
2b73a9c3b9ada45d33a63c7aa0add785aa3b018badf904432ffb3071b59c53ed  M1/mutant.patch
97c2355109acbe2a03ddc395c09e7ec9105dd2dcf80e84a0da1d1dbdc6e1d81a  M2/defects.json
8305cf79dd8c2f1cab2185bdc080a57628a9ef0fce6f3c06a64b0f33738d1bdc  M2/mutant.patch
67d43727802d139cf45291c3f1a1e36468877475f19f5612539e8f09a502b696  key2.json
```
