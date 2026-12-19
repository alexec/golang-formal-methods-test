---
name: agent-runs-and-mac-sleep
description: Long agent runs on the Mac need wall-clock limits and go test timeouts
metadata:
  type: project
---

Measure run time as max(time.monotonic(), wall clock): monotonic time stops while the Mac sleeps. Tell agents to run `go test -timeout 120s`; one adjudication hung without it. Start runs only while Alex is active, because the Mac sleeps when idle and agents must not change sleep settings. See [[run-audits-detached]].

**Why:** packet P10 needed four attempts in the 2026-12 pilot (clock, hang, sleep).

**How to apply:** use both rules in any new runner for audits or reviews.
