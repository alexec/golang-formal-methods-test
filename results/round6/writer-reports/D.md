# Check suite: Go fuzzing and rapid

Run `./check.sh`. Exit 0: all checks pass. 1: violation. 2: could not run.
It took about 60 minutes, 15 more than the time box. The extra time went on two false alarms of the suite itself
(see "Timings" and "Tried on broken code").

## Files

- `check.sh`: builds four test binaries with the race detector and runs them, and three fuzz targets, side by side.
- `checks/typescheck`: `internal/types`, `internal/util`, `DAG.Subgraph`, fuzz targets.
- `checks/enginecheck`: whole workflows through `RunSubgraph`, with real shell tasks and the real HTTP server.
- `checks/proccheck`: `proc.New` for host processes, and against a fake Docker API and a fake Kubernetes API.
- `internal/checks_title_test.go`, `internal/checks_dispatch_test.go`: the only checks that use unexported names.
- `checks/gocache.tar.gz` (180 MB): compiled dependencies. A cold build took 3.5 to 4.5 minutes here, more than the
  180 s limit, so **this file must be copied with the suite**. It holds for go1.27.5, the current `go.mod` and
  `/root/go/pkg/mod`. `checks/pack.sh` rebuilds it, `checks/build.sh` holds the flags.

The rapid seed is fixed (`CHECK_SEED` changes it). Fuzz targets run 30000 inputs each, without coverage guidance,
and their inputs are random on each run.

## What it checks

Random inputs (rapid):
- Graphs of up to 7 jobs with failures, skips, mutexes and hooks. Only the needed tasks run, after all their ancestors.
  Nothing runs below a failure. The error names a failed task. Hooks are the right ones, and the graph hook is last.
- Invalid workflows (cycle, unknown name, bad field mix) give an error and start nothing.
- Which child events start a run; the terminal title; `Subgraph`; mutex and semaphore lookup.
- Every short, long and legacy form of env, ports, probes, strings, tasks and workflows, in JSON and YAML; defaults;
  `Validate`; `Skip`; environment precedence.
- Host process arguments, directory, environment, output, exit code.
- Container settings, pull policy, build, reuse of an unchanged container, replacement of a changed one.
- Manifest order, labels, namespace, no writes if unchanged, replacement of only the changed object.

Fuzz targets: `FuzzWorkflow` (no panic), `FuzzEnvVar`, `FuzzPort`.

Fixed scenarios. These are example-like, which the task advised against; time-dependent behaviour did not fit random
generation in the time limit. They cover semaphore limits, parallel starts, interrupt and grace period, leftover
children, restart policies, watched files and directories, targets, log files, stalled and restored phases,
readiness and liveness thresholds, the UI pages, a browser that does not read, over 100 status changes without the
UI, shutdown of many jobs, container stop, pod logs.

The race detector is on in all of them.

## Defects in the current code, and how the checks avoid them

Seen in a failing or adjusted check:
1. A child with several parents can start more than once. A parent gets the phase "succeeded" before its generation
   goes up, so another parent's event can start the child in between. With 8 parents that end together it happened in
   0 to 3 of 12 runs; with a slow logger in 9 to 12 of 12. `TestGraph` allows repeated starts below a fan-in, and
   `TestFanIn` fails only above 9 of 12.
2. A service with a readiness probe but no `ports` is "running" at once, and its children do not wait for the probe.
   `TestReadiness` sets `ports`.
3. Every task takes an inotify instance, even with nothing to watch. A workflow with about 128 tasks fails with "too
   many open files". The big workflows are kept to 51 tasks, and a run that gets this error is tried again.

Found by reading the code, not reproduced; the checks stay away from them:
4. An interrupt or a failure elsewhere marks a task that waits for a semaphore as "failed".
5. On cancel the main process gets SIGKILL at once. Only its children get the grace period.
6. A task that fails its liveness probe is stopped but not restarted, and "cancelled" can replace "failed".
7. A service that stalls while "starting" counts as up.
8. `/events` blocks for ever for a workflow with more than 100 tasks.
9. A TCP probe never closes its connection.
10. A job with restart policy Always queues its children only after the 3 s restart delay.
11. A numeric port above 65535 is cut to 16 bits. An empty string for a list such as `command` is an error.
12. A change of the workflow-level env does not replace a container. Output of a container with a TTY is not decoded.
13. `Ports` sorts by the raw host port, so an entry without one sorts first. The check sets all host ports.

## What it cannot check

- Real Docker and Kubernetes: no daemon or cluster. Port forwarding, exec and image build content are not checked.
- `index.html`, opening the browser, colours, and the wording of log lines.
- A double start by a fan-in, end to end: defect 1 hides it. Only `TestChecksDispatch` guards the rule itself.
- Rare interleavings. The schedule is not controlled, so a small race window can be missed.
- Signals to kit during a hook, and semaphores combined with failures or fan-in.
- A change that renames `dispatches`, `fresh`, `record`, `workflowTitle`, `setTerminalTitle`, `ringTerminalBell`,
  `terminalWriter`, `isTerminalWriter` or `TaskNode` fields breaks the build, so a harmless rename gives exit 2.
- If go.mod or the Go version changes, the packed cache does not match and the build may pass its 110 s limit: exit 2.

## Timings

Final version, first three clean runs in a row: 72.7 s, 48.9 s, 33.6 s. Five more followed: 67.1 s, 52.1 s, 43.3 s,
42.3 s, 53.3 s. All eight gave exit 0, with other jobs on the machine (load 16 to 21 on 4 cores).

The version just before it passed three runs (33.2 s, 33.8 s, 31.0 s) and three copies at the same time (130 s, 135 s,
128 s), but then failed a run: another connection had taken the port chosen for the UI server. Ports now come from
below the ephemeral range, and "address already in use" gives exit 2. That is the only change since. Three copies
at once were not tried again.
More load than that can pass the time limit. A timeout with no failed check gives exit 2, not 1.

## Tried on broken code

I ran `check.sh` on copies with one deliberate fault each, before the last changes to the suite.

| Fault | Result |
|---|---|
| child event always starts a run | missed at first; caught after `TestChecksDispatch` was added |
| server blocks on a slow browser | caught |
| status sent without a UI | caught |
| no lock between two runs of a task | caught (crash) |
| wrong phase restored after a stall | caught |
| semaphore not released | caught |
| `Subgraph` ignores grandparents | caught |
| probe success does not reset failures | caught |

A ninth, on lifecycle hooks, passed, but my edit did not really break the hook, so it says nothing.
Faults in shutdown draining, log writer locking, cancel order, pod list locking, mutex locking, generation counting,
environment order and container hash were prepared but got no result: I stopped those runs or they ran out of time.
In that round three suites ran at once and the engine binary hit its 100 s limit, which would have been a false
alarm. I then limited the random tests by time, gave the tests what is left of 165 s, and made a bare timeout
exit 2. The faults were not run again after that.

## Commands

All in this directory. Temporary files were in `.work` and `.check`, both removed.
- `cat`, `sed -n`, `ls`, `grep`, `which` on the sources and tools; `go version`, `go env`, `nproc`, `docker ps` (no daemon)
- `go build ./internal/...` and `go build -race ./internal/...`, with `GOCACHE` in `.work`
- `go test -race -vet=off ./checks/typescheck`
- `go test -race -vet=off ./checks/enginecheck -rapid.checks=60 -v`
- `go test -race -vet=off ./checks/... ./internal -rapid.checks=40 -v`
- `go test -c -race -vet=off -o .work/bin/e.test ./checks/enginecheck`, then that binary with `-test.run` for
  `TestStalled|TestUI` and, many times, `TestFanIn`; the same for a copy with the first fault above
- `sh checks/pack.sh`; `gofmt -l`
- `./check.sh`, also with `CHECK_SEED=7`, and in three copies at once. Two early runs failed because of faults in the
  suite (slow polling in one test, too many inotify instances); both are fixed.
- `python3 .work/mut.py <names>`: copies the tree, makes one fault, runs `check.sh`
- `pkill -f` on my own fault runs
