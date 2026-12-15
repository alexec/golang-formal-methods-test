---
name: codex-token-count-includes-cache
description: Codex CLI input_tokens repeats the cached context per request; the pilot stop rule counts only new tokens
metadata:
  type: project
---
Codex CLI `total_token_usage.input_tokens` counts the full cached context again on each request. In r0001 attempt 1, 107,625 total tokens were only 26,640 new tokens, and the audit stopped after 56 s with no report.

**Why:** On 2026-12-15 Alex changed the pilot stop rule to 100,000 new tokens (input − cached_input + output) or 30 minutes. The runner is results/pilot/runner/run.py. r0001 attempt 2 is the scored attempt; attempt 1 is a recorded deviation (issues #2, #4).

**How to apply:** Use `new_tokens` from metrics.json for the threshold and cost comparisons. Record cached input too. Run each attempt with `run.py <id> --attempt N`, and move an earlier isolate into records/ before you rerun.
