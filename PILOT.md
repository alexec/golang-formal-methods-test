# Pilot runtime and spending plan

**Status (historical)** — This is the plan written before the pilot. The pilot is complete and the plan was not followed as written: see the [final report](REPORT.md). The audits used GPT-5.6 Luna at medium effort through Codex CLI on an existing subscription, with $0 incremental spend. Each audit stopped at 100,000 new tokens (uncached input plus output) or 30 minutes. Do not reuse the model, rates or limits below without revising them.

No audit may be scored from a session that has seen the answer key.

## Fixed inputs and originally proposed runtime

Use the seed-42 ABE manifest (SHA-256 `45ba5fb360672f376c1bbe1814254e84854739b60776b9b05e2bf63f2c9fd579`). The first job is r0001. Run one job at a time. Limit each first attempt to 1,800 seconds and 100,000 input plus output tokens across requests, including cached context and reasoning. Use the same model and effort throughout.

Proposed model: gpt-5.4-mini-2026-03-17, medium effort, default tier, text only. [OpenAI rates](https://developers.openai.com/api/docs/models/gpt-5.4-mini) consulted 13 December 2026 were $0.75 per million uncached input tokens, $0.075 per million cached input tokens and $4.50 per million output tokens. Recheck rates before launch. Do not silently substitute a model or pricing tier.

## Budget

| Category | Limit per first attempt | All 24 |
|---|---:|---:|
| Model, assuming every token costs the output rate | $0.45 | $10.80 |
| Incremental compute allowance | $0.55 | $13.20 |
| Total first attempts | $1.00 | $24.00 |
| Unallocated reserve | | $1.00 |
| Authorized ceiling | | $25.00 |

These are upper bounds under the proposed rates. Meter actual usage. Record setup and reviewer minutes separately. Charge billable preflight against the reserve. Do not retry automatically. A failed request with ambiguous billing remains reserved until reconciled. Paid tools are excluded.

## Preflight and restart

1. Use a trusted coordinator with a metered API connection. Never put a key in a job, a log, or source control. The coordinator alone contacts the model. The model receives only the task, permitted source files and sanitized tool results.
2. Pin the sandbox image digest, Go, Java and TLC versions, CPU and memory allocation. Use an offline ephemeral filesystem containing one fixture, preloaded dependencies and allowed tools. Verify it cannot see the ledger, coordinator, host credentials, network, or another job. Do not run generated commands on the coordinator.
3. Test the meter with a harmless small inference and reconcile billed usage. The unit tests use synthetic responses only. The meter is a helper, not a live runner. Before each call reserve a conservative input bound and an enforced output limit. Record actual usage and stop on unknown limits or missing usage.
4. Record the successful preflight commit and remaining balance in this repository. Start with the first pending ID for the arm. On interruption retain the full reservation until the provider usage and compute charges are reconciled. Save sanitized results by ID and commit them.
