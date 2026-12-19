---
name: reviewer-kit-outside-tmp
description: Keep the coordinator kit and sealed mapping in ~/verifybench-coordinator, never /tmp
metadata:
  type: project
---

The coordinator kit (Codex runtime, Go toolchain, module cache, reviewer runner, sealed packet mapping) lives in ~/verifybench-coordinator. The committed copies of the reviewer runner are in results/adjudication/runner.

**Why:** macOS wiped /tmp during the pilot and the mapping had to be rebuilt and hash-checked.

**How to apply:** put any sealed or long-lived coordinator state under the home folder, outside the repo and outside every agent sandbox.
