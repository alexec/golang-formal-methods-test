# go2lean check suite: report

Run `./check.sh`. Exit 0: every check passes. Exit 1: a counterexample, printed as `VIOLATION`.
Exit 2: the suite could not run or could not decide.

## How it works

Every run works on the source in the directory. Nothing compares text or hashes with today's code.

1. `verify/tool` (Go, syntax trees only) makes a small module in `verify-work/`. It copies each function named in
   `verify/contracts.txt`, with what it uses, from any file of its package, and adds the `//lean:` lines.
2. `RunSubgraph`, `probeLoop`, `findCycle` and `Subgraph` use goroutines, closures, recursion or maps of slices, which
   go2lean 0.9.0 cannot translate. The tool makes small sequential functions (`x...`) from the current text of their parts:
   conditions and control flow are copied, a call with an effect becomes a line of a trace, an outside input becomes a parameter.
3. `go2lean gen` translates the module to Lean 4.
4. `verify/Checks.lean` runs the translation on fixed sets of inputs (BOUNDED checks, not proofs). A mismatch gives exit 1.
5. `go2lean check` proves the contracts for ALL inputs. If a proof fails and step 4 has no counterexample, the exit code is 2,
   not 1 or 0: the suite cannot tell a harmless rewrite that needs a new proof from a defect outside the bounded inputs.

## What it checks

Proved for all inputs (and no panic, and termination):

- `envvar.IndexEq`, `phase.Blocked`, `hook.ForTask`, `hook.ForGraph`
- `EnvVar.Unstring` (lengths, position of `=`, error if and only if there is no `=`; the bytes of name and value are bounded only)
- `Port.GetHostPort`, `Ports.Less`, `parsePort` (valid numbers), `Lifecycle` getters, `HTTPGetAction.GetProto` and `GetPort`
- `Probe` periods, delay and thresholds, `Spec.GetTerminationGracePeriod`
- `Task`: `HasMutex`, `Validate`, `GetType`, `GetRestartPolicy`, both probe getters, `GetStalledTimeout`, `GetOnSuccess`,
  `GetOnFailure`, `GetCommand` (without the `sh` case), `GetHostPorts` (length only)
- `TaskNode`: `setStatus`, `nextGen`, `unstall`, the getters, `blocked` (part of the cases)
- Weak contracts, no panic only: `Port.Unstring`, `HTTPGetAction.Unstring`; not nil only: the two `URL` methods

Bounded (the translation runs on the inputs in `Checks.lean`):

- event loop: when kit exits, completes or is "all running"; blocked, fresh and start of a task; order cancel, set cancel, start
- one run of a task: order of status, locks, process, hook, restart and children, 9216 combinations of inputs
- `setNodeStatus`, `queueChildren`, `restart` and the probe callbacks; shutdown result and graph hook
- `findCycle` and `Subgraph` on all graphs of 3 nodes; probe thresholds on all result sequences of length 6
- `markStalled`/`unstall`, terminal title, color range, texts of `Port`, `EnvVar`, `HTTPGetAction`, `sh` command
- order of the environment (workflow before task, envfile before env), lines of an env file
- locks of `TaskNode` and `logWriter`: each access of a guarded field in a method is between lock and unlock, in the order of the
  text. This does not follow branches, and it is not a proof that there are no data races.

## What it cannot check

- Real concurrency: interleavings, deadlock, data races, channel capacity, timers, the drain loop. go2lean `//lean:system` does
  not accept this code, so the extracted parts are sequential.
- That the extraction is right. `verify/tool` is not verified. It leaves out statements that it does not know (the stall timers,
  log output, the file watcher), so a change in those is not seen. It replaces `Ports != nil` by "not empty", drops the lock calls
  from the sequential model, and shows a call with an effect by its name (not always by its arguments: `doCancel` of the wrong node is not seen).
- Not covered at all: `server.go`, `container.go`, `kubernetes.go`, `host.go`, `proc.New`, `internal/util`, `logWriter` output,
  the JSON methods, `Probe.Unstring` and `Probe.URL` (no model of `url.Values`), `Task.Skip` (no model of file times), `Ports.Map`,
  `Strings`, `DAG.AddEdge`, the validation and graph building at the start of `RunSubgraph`, `probeLoop` delays and connections.
- The proofs also trust the go2lean translator and its library models.

A harmless change can give exit 2: a removed or renamed function of `contracts.txt`, a new construct that go2lean does not support
(for example a second name for a map, or a graph search without the recursive closure), or a proof that needs repair.

## Defects of the current code that the checks leave out

I found these by reading. I did not reproduce them by running kit.

1. A run that is cancelled while it waits for a semaphore gets the status "failed", not "cancelled", so a normal stop can
   report a failed task. The run check does not look at the status in this case.
2. `markStalled` changes "starting" to "stalled", and a stalled service counts as up. A service that is silent before it is ready
   then unblocks its children and counts as running. The checks accept "stalled" as up.
3. A service with a readiness probe but no ports is "running" and starts its children before the probe succeeds, and starts them
   again after it. The checks accept the first start.
4. If the log file cannot be created, the task is "failed" but no `onFailure` hook and no restart follow, and a service without
   ports has already queued its children. The check asks only for "failed" and that no process, hook or restart follows.
5. After a success with restart policy "Always", the children wait for the 3 second restart delay. The check asks only that
   they are queued after "succeeded".
6. `HTTPGetAction.URL` writes port 0 if no port is set (`GetURL` uses 80 or 443). Only URLs with a port are checked.

## Clean runs

In a fresh copy with the added files copied on top, 4 CPUs, load average about 20 from other jobs in run 1:

| Run | Exit | Time |
|---|---|---|
| 1 | 0 | 140 s |
| 2 | 0 | 85 s |
| 3 | 0 | 91 s |

`check.sh` stops at 285 s with exit 2. My slowest passing run took 240 s, with three other copies running at the same time,
so a heavier load can give exit 2 on good code.

## Trial changes

I made these myself while I wrote the suite, and some of them led to fixes in it.

- Broken code, 12 of 12 gave exit 1: no `onStack` mark in `findCycle`; `Subgraph` on children; restart policy test inverted in the
  exit decision; `>=` in `fresh`; no `failures = 0`; no `defer mu.Unlock()`; no return after "cancelled"; no `doCancel`;
  `markStalled` only from "running"; `RLock` in `nextGen`; environment order swapped; empty env file lines kept.
- Harmless code, 6 changes: 4 gave exit 0 (tail of a run rewritten; `GetType` with a helper; `Blocked` with `if`; index loop in `Subgraph`).
  `IndexEq` with an early return gave exit 2 at first; I made its proof more general, and then the proof of that package passed
  (I did not repeat the full `check.sh` for it). A second name for the map in `fresh` gives exit 2 (not supported by go2lean).

## Commands

Tools on PATH from `/opt/vb3-tools`; `LEAN_NUM_THREADS` 2 or 3; `GOPROXY=off`. Work files were in this directory and are deleted.

- read: `cat`, `ls`, `sed -n`, `grep`, `awk`, `wc`, `du`, `date`, `uptime`, `nproc`, `free`, `ps` on this directory, the module docs and
  examples in `/opt/vb3-tools/src/go2lean`, `/opt/vb3-tools/README.md` and `/opt/vb3-tools/smoke/go2lean`
- `cp -r /opt/vb3-tools/smoke/go2lean/.lake/packages/go2lean verify/golib/go2lean` (the built library, so no fetch from GitHub);
  I removed its `.git`, docs and examples, moved its build to `built/` and set `buildDir = "built"` in its lakefile
- `go2lean --help`, `go2lean check -h`, `go2lean mutate -h`, `go2lean needs ./...`, `go2lean gen <packages>`, `go2lean check <packages>`
- `lake build internal.internal_gen internal.types.types_gen`, `lake env lean Checks.lean`, `lake env lean <proof file>`,
  `lake env lean -Dprofiler=true ... types_proofs.lean`
- `go build`, `go vet`, `gofmt -w` on `verify/tool`; `go vet ./...` on the generated module; `go env`
- `python3` for edits of my own files and for the trial changes (each in its own copy); `./check.sh`

Two notes. For some trial runs `go` used its default build cache in `/root/.cache/go-build`, outside this directory;
`check.sh` uses `verify/gocache`. A `ps` for my own processes also showed command lines of other jobs on this machine, with the names of
two of their test changes (`cycleSelf`, `childPending`). I did not open those jobs' files or write a check from the names,
but the graph checks and the event checks do cover those areas.

`verify/gocache` only saves time: without it, Go compiles the standard library packages again.
