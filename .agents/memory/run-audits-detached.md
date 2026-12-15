---
name: run-audits-detached
description: Start each pilot audit with nohup, not as a session background task; a session restart killed r0010
metadata:
  type: project
---
An audit started as a Claude Code background task stops when the session restarts. r0010 attempt 1 stopped after 15 s this way (2026-12-15), and Alex chose to rerun and score attempt 2.

**Why:** session restarts happen often in the app. A killed audit wastes the attempt and makes a deviation from the procedure.

**How to apply:** start the job with `nohup <coordinator>/next.sh <run> [attempt] &`, save its pid, and wait on the pid in a separate background command. Before you start a job, check `isolates/` and `records/` to make sure it has not already started. Hold the `build` lease while the job runs. See [[codex-token-count-includes-cache]].
