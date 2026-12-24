# Audit: scheduler and port parsing (TLA+/TLC)

All five listed requirements are violated. TLC also found further defects outside that list.
Line numbers are relative to `internal/`.

**What "confirmed" means here.** No Go was run. Each confirmed finding was read in the source, hand-translated
to a small TLA+ model, and TLC produced a counterexample. A corrected variant of the same model
(`Fixed`/`Fix*` constants) passes, so the violation comes from the cited lines. The link from Go to model is
manual, and the models are bounded (3-4 runs, 3-node graphs, selected port values). Nothing was reproduced
in a running binary.

Models are in `models/*.tla`, configs and TLC logs in `models/out/<name>.{cfg,log}`. `models/run.sh` reruns everything.

| # | Defect | Location | Violating run | Control (passes) |
|---|---|---|---|---|
| 1 | Queued runs cannot be cancelled | `run.go:368,377-391` | `sup_bug`, `sup_bug3` | `sup_fix` |
| 2 | Semaphore slot leaked on cancellation | `run.go:535-542` | `sem_cancel`, `sem_starve` | `sem_fix` |
| 3 | Semaphore slot leaked on log-file error | `run.go:499-503` | `sem_log` | `sem_fix` |
| 4 | Cycles with no root feeding them are accepted | `dag.go:68-70` | `cyc_bug` | `cyc_fix` |
| 5 | Default readiness probe uses the container port | `types/task.go:111` | `port_probe` | `port_fix` |
| 6 | Output after a quiet period makes an unready service "running" | `task_node.go:71` | `stall_output` | `stall_fix` |
| 7 | An unready service counts as ready while "stalled" | `verified/phase/phase.go:10-11`, `run.go:294-297` | `stall_quiet` | `stall_fix` |
| 8 | Integer ports wrap modulo 65536 | `types/ports.go:31-34` | `port_wrap` | `port_fix` |
| 9 | A superseded run's probe marks the new run ready | `probe.go:20-57`, `run.go:465-468` | `stale_bug` | `stale_fix` |
| 10 | Cancelled semaphore wait is reported as a failure | `run.go:446-449` | `acq_bug` | `acq_fix` |
| 11 | Probe failure never restarts the service | `run.go:456-473,535-538` | `pf_bug` | `pf_fix` |
| 12 | A child can run twice for one completion of its parents | `run.go:552-556` (also `428-429`, `467-468`) | `disp_bug` | `disp_fix` |
| 13 | Startup summary prints port 0 | `run.go:321` | `port_log` | `port_fix` |

## Confirmed: listed requirements

### 1. Queued runs cannot be cancelled - `run.go:368,377-391`
- **Expected:** requesting a newer run abandons every active or queued earlier run.
- **Observed:** a run publishes its cancel function (`:381`) only after it gets `node.mu` (`:377`). While it is
  queued, `doCancel` (`:368`) reaches only the lock holder's handle, or the initial no-op. After getting the lock,
  the run checks only its own fresh context (`:389`), never whether it has been superseded.
- **Schedule:** run 1 holds the lock and is stopping. The file is saved twice, more than 100 ms apart, so runs 2 and 3 queue.
  Both requests cancel run 1 only, and runs 2 and 3 both execute.
  - If 2 gets the lock first and the task is a service, it is stale and is never cancelled, so 3 never starts.
  - If 3 goes first, stale run 2 executes last (`sup_bug3`, 14 states).
  - Two requests are enough if the second arrives before run 1 reaches `:381` (`sup_bug`, 6 states).
- **Evidence:** `OnlyNewest` violated. It holds with 4 runs when the handle is registered at request time.

### 2. Semaphore slot leaked on cancellation - `run.go:535-542`
- **Expected:** the slot is returned however the run ends.
- **Observed:** the cancelled path returns at `:537`, before the only `Release` at `:541`. The release is not deferred.
- **Input:** `semaphores: {s: 1}`, and a task with `semaphore: s` and `watch: src`. Edit `src` while it runs. The re-run, and every
  other task using `s`, then waits in `Acquire` for ever. A failed liveness or readiness probe leaks the same way, because it calls `cancel()`.
- **Evidence:** `SlotsReturned` violated in 4 states (`avail = 0`, no holder). `NoStarvation` is also violated (`sem_starve`).

### 3. Semaphore slot leaked when the log file cannot be created - `run.go:499-503`
- **Expected:** as above.
- **Observed:** `os.Create` fails after the slot was acquired at `:446`, and the function returns without releasing it. This is a separate
  exit path from #2, and fixing only one leaves the other.
- **Input:** `semaphore: s`, `log: missing-dir/out.log`.
- **Evidence:** `sem_log` violates `SlotsReturned` with the cancellation path already fixed.

### 4. Some cycles are accepted - `dag.go:68-70`
- **Expected:** any cycle is refused before anything runs.
- **Observed:** the DFS starts only at nodes with no parents. A cycle not reachable from such a node is never visited, and `findCycle` returns nil.
- **Input:** `a: {dependencies: [b]}`, `b: {dependencies: [a]}`, or a self-dependency `a: {dependencies: [a]}`.
  - Requesting `a` queues no initial event, so `RunSubgraph` waits until interrupted.
  - With an independent task `c`, requesting `c` runs it although the workflow is cyclic.
- **Evidence:** `Refused` violated; TLC's example has a self-loop on `a`. Starting at every unvisited node passes for all
  512 directed graphs on 3 nodes. The existing code raises no false alarms (`cyc_noalarm`).

### 5. Default readiness probe uses the container port - `types/task.go:111`
- **Expected:** with no readiness probe configured, readiness is judged on the port reachable from the host.
- **Observed:** the probe dials `localhost:<ContainerPort>` (`probe.go:27`), but containers and Kubernetes forwards are published on `GetHostPort()`.
- **Input:** `image: nginx`, `ports: "80:8080"` (container:host). The probe dials 80 instead of 8080. After 20 failures the
  healthy service is cancelled. If something else listens on host port 80, the service is wrongly judged ready.
- **Evidence:** `ProbesHostPort` violated for `container:host` input with differing ports; holds with `GetHostPort()`.

### 6. Output after a quiet period makes an unready service "running" - `task_node.go:71`
- **Expected:** an unready service that stalls and then prints goes back to "starting".
- **Observed:** `markStalled` writes `"starting with no output for 30s or more"`, but `unstall` tests `HasSuffix(..., "starting")`. That is never
  true, so the phase always becomes "running". `HasPrefix` matches the format.
- **Schedule:** service S has a port, is silent for 30 s, then logs one line before its probe passes. S is now "running", so the
  main loop counts it as complete. A child depending on S and job J is started when J finishes, although S is not ready.
- **Evidence:** `OutputNotReady` violated in 3 states.

## Confirmed: other defects

The expected behaviour for these comes from code comments or from the direct purpose of the code.

### 7. An unready service counts as ready while "stalled" - `verified/phase/phase.go:10-11`, `run.go:294-297`
- **Expected:** a service that never passed its probe blocks its dependents ("starting" does, `phase.go:6`).
- **Observed:** "stalled" does not record whether the service had been "starting" or "running". `Blocked("stalled", false)` is false, and the
  main loop counts the service as complete. Silence alone makes it ready, with no output needed.
- **Schedule:** as #6, but J finishes during the silence.
- **Evidence:** `QuietNotReady` violated in 2 states with #6 already fixed.

### 8. Integer ports wrap modulo 65536 - `types/ports.go:31-34`
- **Expected:** out-of-range ports are rejected, as the string form does (`ParseUint(..., 16)`).
- **Observed:** the value is decoded as `int`, then converted with `uint16(i)`.
- **Input:** `ports: 70000` becomes 4464, `ports: -1` becomes 65535, and `ports: 65536` becomes 0. No error is returned.
- **Evidence:** `NoWrap` violated (TLC's example is -1).

### 9. A superseded run's probe marks the new run ready - `probe.go:20-57`, `run.go:465-468`
- **Expected:** only the current run's own probe can make it ready.
- **Observed:** `probeLoop` checks `ctx` before the request but not after it. The request does not use `ctx`, and the callback writes to the shared node.
- **Schedule:** run 1's HTTP probe is in flight. Run 1 is cancelled and run 2 sets "starting". The old probe then returns 200, the node becomes "running",
  and children are queued. A late failure can likewise mark run 2 "failed".
- **Evidence:** `ReadyMeansPassed` violated in 5 states.

### 10. Cancelled semaphore wait is reported as a failure - `run.go:446-449`
- **Expected:** a superseded or shut-down run is "cancelled", as at `:535`.
- **Observed:** `Acquire` returns `context.Canceled`, and the node is set to "failed".
- **Schedule:** a job (default policy `Never`) waits for a semaphore, and its watched file changes. If the main loop handles the poison pill before the
  replacement run sets "waiting", `:283-285` shuts down the whole workflow. Also, interrupting the program while a task waits returns `failed tasks: [...]`.
- **Evidence:** `NotAborted` violated in 4 states.

### 11. Probe failure never restarts the service - `run.go:456-473,535-538`
- **Expected:** "it will be restarted if not [alive]" (`types/probe.go:11`, `types/task.go:47`). Services default to `Always`.
- **Observed:** the callback sets "failed" and calls `cancel()`. When the process returns, `:535` sees a cancelled context, overwrites the phase with
  "cancelled" and returns before `restart()`.
- **Input:** any service whose `livenessProbe` reaches its failure threshold. A readiness failure follows the same path.
- **Evidence:** `probeFailed ~> runs = 2` violated: the run ends "cancelled" and stays there.

### 12. A child can run twice for one completion of its parents - `run.go:552-556` (also `428-429`, `467-468`)
- **Expected:** one child run per set of parent completions (`dispatch.go:12-15`).
- **Observed:** the parent's phase is published before `nextGen()` increments its gen.
- **Schedule:** C depends on A and B. A finishes and queues C. B sets "succeeded" but has not yet incremented its gen. The main loop handles A's event, sees both
  parents unblocked, records B's gen as 0 and starts C. B then increments to 1 and queues C, which looks fresh, so C is cancelled and run again. With
  `restartPolicy: Always` on B, the window includes the 3 s sleep in `restart()`.
- **Evidence:** `RunsOnce` violated in 9 states. It holds if gen is incremented before the phase is published.

### 13. Startup summary prints port 0 - `run.go:321`
- **Expected:** the reachable URL.
- **Observed:** it prints the raw `port.HostPort`, which is 0 when defaulted, instead of `GetHostPort()`.
- **Input:** `ports: 8080` prints `http://localhost:0`.
- **Evidence:** `LogsHostPort` violated. Cosmetic.

## Hypotheses (not confirmed as defects)

- **H1. One failed probe re-runs dependents** (`probe.go:45-54`, `run.go:465-468`). With the default success threshold of 1, success, failure, success calls the ready
  callback twice, so children are re-queued although the service never restarted or became unready. TLC confirms the double call (`blip_bug`, control
  `blip_fix`), but no requirement or comment says whether it is intended.
- **H2. `ports: null` creates port 0** (`types/ports.go:31-34`). `encoding/json` calls `UnmarshalJSON` with `null` on a non-pointer field, and decoding `null` into an
  `int` succeeds, which would append `Port{0}` and turn a job into a service probing port 0. Source reading only.
- **H3. Host processes may not get their grace period** (`proc/host.go:35,56-61`). `exec.CommandContext` kills the leader on cancellation, at the same time as `stop` sends
  SIGTERM. Children that survive can overlap the next run for the grace period, or outlive the program. Source reading only.

## Not covered

Docker and Kubernetes behaviour, the web UI, file-watcher semantics and environment parsing were read at most, not modelled.
No production files were changed.

## Commands run

`W` is `/home/user/w-2a430c36`. File contents were written with shell heredocs.

1. `cd W && cat TASK.md && ls -laR . | head -80`
2. `cd W/internal && cat -n run.go; for f in dag.go dispatch.go probe.go task_node.go log_writer.go func_writer.go util/*.go; do echo "== $f"; cat -n $f; done` (output truncated)
3. `cd W/internal && for f in types/port.go types/ports.go types/probe.go types/task.go types/tasks.go types/spec.go types/workflow*.go types/strings.go types/tcp* types/http* proc/proc.go proc/host.go proc/noop.go proc/container.go server.go; do echo "== $f"; cat -n $f; done; ls -R verified; cat verified/phase/*` (output truncated)
4. `cd W/internal && cat -n proc/kubernetes.go; cat verified/envvar/*; cat -n types/env*.go; ls -l /opt/vb2-tools/tla2tools.jar; java -version`
5. `cd W/internal && sed -n '48,330p' run.go | cat -n | sed 's/^/ /' | awk '{ $1=$1+47; print }' FS='\t' OFS='\t'`
6. `cd W/internal && cat -n run.go | sed -n '331,640p'`
7. `cd W/internal && for f in dag.go dispatch.go probe.go task_node.go log_writer.go func_writer.go util/*.go types/ports.go types/probe.go types/tcp* types/http*; do echo "== $f"; cat -n $f; done`
8. `cd W/internal && cat -n types/port.go | sed -n '60,80p'; for f in types/task.go types/tasks.go types/spec.go types/workflow*.go types/strings.go proc/proc.go proc/host.go proc/noop.go verified/phase/*; do echo "== $f"; cat -n $f; done`
9. `cd W/internal && cat -n proc/container.go; cat -n server.go`
10. `mkdir -p W/models && cd W/models`, heredocs creating the `.tla` files and `run.sh`, then `bash run.sh`. The first `sup_*` runs failed on a precedence error in `Supersede.tla`.
11. `sed -i "s/ptr' = IF Fixed THEN ptr ELSE r\$/ptr' = (IF Fixed THEN ptr ELSE r)/; s/ptr' = IF Fixed THEN req+1 ELSE ptr\$/ptr' = (IF Fixed THEN req+1 ELSE ptr)/" Supersede.tla && bash run.sh | cut -c1-230`, then a loop over the violating logs: `grep -vE '^(TLC2|Picked|Running|Parsing|Semantic|Starting|Warning|Please|\(Use)' out/$l.log | sed -n '/Error/,$p' | grep -v '^$' | head -90`
12. Module cache and Go toolchain source, read only: `ls "$(go env GOMODCACHE)/golang.org/x" /root/go/pkg/mod/golang.org/x /usr/local/go/src/encoding/json; ls -d /root/go/pkg/mod/golang.org/x/sync@*/semaphore/semaphore.go | head -1; grep x/sync W/go.mod; sed -n '35,115p' <semaphore.go>; grep -n -A45 '^func indirect' /usr/local/go/src/encoding/json/decode.go | head -70`. `go env` was the only `go` command; no Go code was compiled or run.
13. A heredoc writing this report, then `ls W W/models W/models/out`

`run.sh` runs `rm -rf tmp` on its own state directory and issues this command for each configuration `N` of module `M`:

`java -Djava.io.tmpdir=W/models/tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir tmp/N -config out/N.cfg M.tla > out/N.log`

- `Supersede`: sup_bug, sup_bug3, sup_fix
- `Sema`: sem_cancel, sem_log, sem_starve, sem_fix
- `Cycle`: cyc_bug, cyc_noalarm, cyc_fix
- `Ports`: port_probe, port_wrap, port_log, port_fix
- `Stall`: stall_output, stall_quiet, stall_fix
- `Dispatch`: disp_bug, disp_fix
- `AcquireCancel`: acq_bug, acq_fix
- `StaleProbe`: stale_bug, stale_fix
- `ProbeFail`: pf_bug, pf_fix
- `Blip`: blip_bug, blip_fix
