# Round 4 design: a codebase too large to read in one audit

**Design · 23 December 2026** · Not approved to run · [Round 3 report](REPORT3.md)

## Question

When an audit cannot read all the code, does it find more real defects with TLA+ or Go testing than with code review, in the same time box?

## Why change the codebase and the measure

Kit has about 4,800 lines of Go without tests. In rounds 2 and 3, code review found most of what was planted, which left little room for another technique to do better.

Planting defects also failed to produce enough hard ones. This round plants nothing. It counts the real defects each audit reports, after an independent agent reproduces a sample of them.

## Codebase

The study uses the `workflow/` directory of [Argo Workflows](https://github.com/argoproj/argo-workflows) at commit `ee5218481179003d230976c7e8af76791818a132`.

It has 273 Go files and about 55,600 lines without tests and generated code, or 2.1 million characters. That is about 12 times the size of Kit. The audits in round 3 used about 180,000 new tokens each, so none could read all of it at that budget.

It suits the three arms. It has concurrent controllers, locks and retry logic to model, and Kubernetes clients that can be faked in tests. The repository holds no TLA+ specifications.

| Alternative | Lines counted | Why not chosen |
|---|---:|---|
| NATS server, `server/` | 150,900 | So large that two audits might rarely look at the same code |
| Nomad, `nomad/` | 107,600 | The same problem |
| Nomad, `scheduler/` | 13,700 | Still small enough to read most of it |
| HashiCorp Raft | 12,500 | Small, and Raft is widely specified in TLA+ |

The main drawback is that Argo Workflows is popular. The model has probably seen its code and some of its bug reports. This affects all three arms, and the study makes no claim that a defect is new.

## Audits

- Arms: code review, Go tests and TLA+, as before. All use Claude Opus 5.6.
- Each audit gets the whole of `workflow/` and chooses where to look.
- Production code only. Upstream tests, Git history and documentation are removed.
- Time box of 30 minutes. The task asks the auditor to keep looking until it ends.
- TLA+ audits do not run Go. No audit searches the web.
- 8 audits per arm, 24 in total, in shuffled order, at most 4 at once.

Each finding must give the file and line, the events that trigger it and the effect a user would see. Claims about style or missing features do not count.

## Verification

From each audit, take 12 confirmed findings at random, or all of them if fewer. That is up to 288 claims.

1. A rewriter puts each claim in the same neutral form, so that the arm does not show.
2. A verifier tries to reproduce it with a test against the unchanged production code. A copy of the logic does not count.
3. A second agent checks each passing test: does it fail for the reason claimed, and could a real Argo setup reach that state?
4. A claim counts only if both agree.

One further agent groups the verified claims that describe the same defect.

A person checks at least 20 random verdicts, half passed and half failed, and records the minutes.

## Measures

**Primary:** estimated verified defects per audit. This is the number of confirmed findings the audit reported, multiplied by the share of its sample that was verified.

Compare TLA+ with code review, and Go tests with code review. Report each mean difference with a 95% bootstrap interval over audits, and claim a difference only if the interval excludes zero.

**Secondary:**

- Precision: the share of sampled claims verified.
- Severity of verified defects, on three levels fixed in the verifier's task.
- Verified defects that only one arm found.
- Yield per million tokens, because a time box does not give equal token use.
- Share of the files in scope that each audit opened.

With 8 audits per arm, the study should detect a difference in yield of about a fifth, if audits vary as much as they did on Kit. This is a rough figure, and the pilot cannot confirm it.

## Pilot

Run one audit per arm first, and verify 12 claims from each. Go on to the full study only if all of these hold:

- At least half of the sampled claims can be given a test, pass or fail, in one attempt.
- No audit opens more than half of the files in scope.
- The TLA+ audit produces models that TLC can check.
- Tokens per audit and per claim are within twice the estimates below.

The pilot audits are not scored. If the design changes after the pilot, record the change before the first scored audit.

## Defects in a public project

These findings may be real, unreported defects in software that people run, and this repository is public.

- Any claim with a security effect stays out of this repository. The lead reports it to the study owner, who decides whether to tell the Argo maintainers privately.
- No issue or pull request is opened on Argo Workflows without the owner's approval.
- The evidence is committed only after it has been checked for such claims.

## Limits

- The primary measure counts defects and cannot say what share of all defects an arm found.
- Extrapolating from 12 claims adds noise to each audit's figure.
- One model family writes, audits and verifies.
- The result applies to one codebase and one model at this budget.
- Sub-agents share one container, so the check of tool calls is the main guard against one audit reading another's work.

## Cost and time

These are estimates. Only the audit figures rest on earlier rounds.

| Part | New tokens |
|---|---:|
| Pilot | 2 million |
| 24 scored audits | 6 million |
| Verification of 288 claims, both steps | 6 million |
| Rewrite and grouping | 0.5 million |
| Total | About 15 million |

Cache-read tokens will probably be several times the new tokens. I expect the pilot to take about an hour and the full study about five more.
