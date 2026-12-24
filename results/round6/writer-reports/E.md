# TLA+/TLC check suite for the workflow engine

`check.sh` builds a Go harness (`internal/vbharness`) against the code it runs in. The harness drives the
real engine and records what happens. It writes `KitData.tla`. TLC then replays every trace against the
model in `vb/Kit.tla` and compares the tables with operators and with the values in `vb/KitExpect.tla`.
Pass or fail comes only from the TLC exit code (0 -> 0, 12 -> 1, anything else -> 2). A crash, a hang or a
wait that ran out is recorded as an event, and the model does not allow that event.

## Files

- `check.sh`; `VB_KEEP=1 ./check.sh` keeps the work directory with the traces and `tlc.log`
- `internal/vbharness/{main,scenarios,tables}.go`: the harness, which only drives and records
- `vb/Kit.tla`, `vb/Kit.cfg`, `vb/KitExpect.tla`: the model and the expected results
- `vb/cache/gocache.tar.zst.*` (132 MB): the Go build cache of the unchanged third-party packages. A build
  without a cache took from 74 s to over 4 minutes here, so the suite needs this file to meet 180 s.
  If it is missing, or the Go version changes, the build still works but may take too long (exit 2).

## What it checks

Traces. The task scripts append their own start and end to one file, so its order is a causal order.

- Order: a task starts only after its dependencies are done, skipped or ready; only requested tasks and their
  ancestors start; no task runs again without a reason (failure, restart policy, watched file, parent re-run).
- One instance of a task at a time; mutex exclusion; semaphore limit, release, and use of both seats.
- Restart policies Never, OnFailure, Always; a service with policy Never.
- Skips: by name, and by target age. A skipped task lets its children start.
- Probes: TCP and HTTP, status codes, success and failure thresholds, counts reset by the opposite result,
  liveness and readiness failures stop the process.
- Watch: file, subdirectory, new directory, `workingDir`; re-runs that overtake each other leave one process.
- Return: nil or error, the failed task is named, hooks of tasks and graph run once and to their end and only
  for their cause, no process is left, nothing starts after the shutdown.
- Shutdown: SIGTERM, grace period (lower bound), SIGKILL for the process group; 40 cancels at random moments.
- No deadlock with more status events than the channels hold, with and without the UI.
- UI: `/`, `/dag`, `/events`, `/logs/{task}`; phases, stall and recovery; terminal title and bell on a pty.
- Invalid workflows are refused.

Tables.

- Computed in TLA+: cycle refusal for all 512 graphs of 3 tasks, `NAME=value` splitting (121 strings), task
  type, policy and probe defaults (96), target-age skips (256), `Validate` (16).
- Fixed values: parsing of ports, strings, env, probes and workflows; host process environment, arguments,
  exit code and log files; docker calls against a fake daemon; Kubernetes calls against a fake API server.
  The fixed values were recorded from the current code and then read through. They show a change, but are
  not an independent specification.

## Defects of the current code, and the checks narrowed for them

I saw 1 to 5 happen, with the `defect-*` scenarios in `scenarios.go`. They are not part of the check.

1. A task with several parents can run twice. A parent is "succeeded" before its hook runs and before it
   raises its generation. If the last other parent ends in between, the child starts, is then killed and
   starts again. Narrowed: the parents in the diamonds end at different times, and `wide*`, `cancelstorm`
   and `skip` do not limit the number of starts (`Loose`).
2. A task that waits for a semaphore when kit is cancelled becomes "failed", so a normal interrupt returns
   `failed tasks: [...]`. Not checked. A wait for a mutex is checked.
3. A service with a readiness probe but no `ports` is "running" at once, and its children start before the
   probe succeeds. Narrowed: the readiness scenario with a child sets `ports`.
4. A task stopped by its liveness probe is not restarted, against the comment on the field. It becomes
   "cancelled". The suite checks only that the process stops. The same path exists for readiness.
5. The main process gets SIGKILL at once from `exec.CommandContext`, so it cannot use the grace period.
   Only its children get SIGTERM and the grace period, and the suite checks that for a child.
6. A probe URL without a port is written back with port `:0`. Those two table rows were removed.

## What it cannot check

- Dropping the "fresh" test of `dispatch.go`. The second start follows the first within microseconds, so no
  script sees it, and defect 1 prevents a strict count.
- Data races. TLC sees events, not memory accesses, and the build does not use `-race`.
- Real docker and Kubernetes: image build output, port forwarding, pod logs, exec.
- Upper limits on time (restart delay, debounce, probe period), because the machine is loaded.
- Log text and colours, the content of the web page, `openBrowser`, and signals during a hook.
- A change that renames `RunSubgraph`, `proc.New` or an exported name of `types` gives exit 2, not a verdict.
- Each scenario runs once per check. A fault that needs a rare schedule can pass.

inotify: the engine takes one instance per task and the machine allows 128 per user. If other jobs use them
all, the harness waits and tries again for about 70 s, then exits 2. This did happen in earlier versions
with five copies in parallel; the current version uses fewer at a time.

## Trial changes

I made 53 small changes that alter behaviour or remove a guard, and 10 harmless ones, in copies of the
code, 2 to 5 copies at a time. About half ran on an earlier version of the suite, and I did not repeat them
after the last edits (fewer scenarios at a time, fewer no-op tasks, child clean-up, a longer stall timeout).

- Caught (46 of 52 usable): among them event draining, `wg.Wait`, cancel of the old run, node lock, mutex,
  semaphore, skip, restart, hooks, error result, bell, phases, stall, probe counters, SIGTERM/grace/SIGKILL,
  process group, environment order, watch, subgraph, SSE, log file, docker stop time, Kubernetes order.
- Passed (6 of 52): two in the "fresh" test (see above); no `ctx.Err()` check after the node lock; a restart
  for policy Never and a restart that ignores the cancel (I think neither shows, because the graph stops
  first); no lock around the generation counter (a data race).
- Harmless (10 of 10 passed): messages, error text, colour, debounce, restart delay, channel size, a rename.
  One of the ten was no change at all.
- The 53rd change (hook context) altered nothing by mistake; its run gave exit 2 (no inotify instances left).

The longest run was 118 s, with five copies in parallel at a load average near 35. The earlier version
could reach 155 s on a hang (exit 2); the harness now stops soon after the first hang or timeout.

## Timings

Three runs in a row on a fresh copy of the code with the added files on top, final version, 4 cores, other
jobs running:

- run 1: 25.613944591 s, exit 0, load average 13.58
- run 2: 27.481975056 s, exit 0, load average 15.89
- run 3: 30.757585890 s, exit 0, load average 20.43

## Commands

All from this directory; `$W` is the work directory. Helper files lived in `.vbtmp`, now deleted.

```
cat TASK.md; ls -laR .; git log; cat / sed -n on the sources under internal/ and go.mod; grep on index.html
nproc; uptime; date; go version; java -version; ls /opt/vb2-tools; which docker git kubectl zstd gzip ...
go env GOCACHE GOMODCACHE GOFLAGS GOPROXY; cat /proc/sys/fs/inotify/max_user_instances; ulimit -n
go build -trimpath ./internal/...                      (GOCACHE, GOTMPDIR, TMPDIR in .vbtmp; GOPROXY=off)
go build -gcflags=all=-dwarf=false ./internal/...      (same, CGO_ENABLED=0)
go vet ./internal/vbharness; gofmt -l internal/vbharness
go build -gcflags=all=-dwarf=false -ldflags="-s -w" -o .vbtmp/h ./internal/vbharness
.vbtmp/h all .vbtmp/out
java ... -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -continue -workers 2 -metadir meta -config Kit.cfg Kit.tla
tar -czf / -xzf of the cache (size test); tar -cf - gocache | zstd -12 | split -b 45M - vb/cache/gocache.tar.zst.
./check.sh; VB_KEEP=1 ./check.sh
python3 .vbtmp/mut.py N [names]                        (copies the code, changes one line, runs check.sh)
$W/vbharness one defect-{hook,semaphore,ready,liveness,term}
pgrep, readlink /proc/PID/cwd, kill -9                 (two task scripts left by one of my own trial runs)
python3 scripts for edits of the added files; cp, mkdir, rm inside this directory
```

The first Go commands (`go version`, `go env`, two builds, `go vet`) ran without `XDG_CONFIG_HOME`, so the Go tool may have
written its own counters in the home directory. The harness of the time did not write outside this directory.
`check.sh` keeps those counters in its work directory.
