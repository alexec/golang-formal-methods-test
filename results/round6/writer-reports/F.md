# Check suite: Promela and SPIN

`./check.sh` builds `spincheck/harness`, which runs the real engine (`internal.RunSubgraph`) in 80 scenarios, each in its
own process and directory. Task scripts, probe servers and two fake servers (Docker, Kubernetes) record what happened.
`harness encode` turns the workflows, the recordings and `spincheck/expected.txt` into C tables. SPIN then explores
`spincheck/engine.pml`: it chooses a scenario, replays its events, and each event must be allowed by the abstract engine.
The verdict is SPIN's error count. If SPIN did not accept every scenario and reach the end of the values, the exit code is 2.

SPIN judges the recorded runs. It does not explore the interleavings of the Go code. The model is a deterministic
acceptor; the only free choice is the scenario.

## What it checks

By the model, from event traces:
- order: a task starts only when its dependencies let it, only if requested or needed, and not again without a cause;
  independent tasks run at the same time;
- never two processes of one task; mutex exclusion; semaphore limits, and that the full number of seats is usable;
- restart policies of jobs and services, with a delay (at least 2 s) before a restart;
- the result of `RunSubgraph`, and that it returns when, and only when, the requested work is done or finally failed;
- task and graph hooks: right hook, once, not cut off, none for the graph after an interrupt;
- skip by argument and by targets; re-runs for watched files, directories and new directories, with their children;
- readiness by port and HTTP, liveness, consecutive success and failure thresholds;
- refused workflows (unknown names, cycles, bad field combinations, missing watch path): error, and no task runs;
- shutdown: nothing starts or stays alive after the return; many status changes without the UI do not block.

By equality in SPIN, from 103 recorded values (these are plain expected-value tests, SPIN adds nothing to them):
- environment precedence, env files, arguments, working directory, log files and logger output;
- SIGTERM to child processes, SIGKILL after the grace period;
- UI: `/`, `/dag`, `/events`, `/logs/{task}`; stalled and recovered phases; terminal title and bell (on a pty);
- parsing, defaults and JSON output of ports, strings, env vars, probes, tasks, both workflow formats, `Skip`;
- Docker calls (pull, build, create, reuse, replace, stop, exit code) and Kubernetes calls (order, namespace, labels,
  unchanged, replaced, denied), against the fake servers.

## Defects in the current code

The first five were reproduced; each has a disabled scenario. Run it with `CHECK_ONLY=<name> ./check.sh`; it exits 1 today.
1. `defect-diamond`: a task with two parents can run twice. A parent becomes "succeeded" before its hook runs and before its
   `gen` goes up, so the other parent's event starts the child, and the late event kills and restarts it. Without a hook the
   window is small. The suite's multi-parent scenarios let the parents end well apart and give them no hooks.
2. `defect-semaphore-stop`: on an interrupt, a task that waits for a semaphore becomes "failed", so `RunSubgraph` returns an
   error (and the graph's onFailure hook would be chosen). No enabled scenario interrupts a semaphore waiter.
3. `defect-ready-no-port`: a service with a readiness probe but no `ports` lets its children start at once. The enabled
   readiness scenarios all set a port.
4. `defect-live-restart`: a service stopped by its liveness probe is not started again, although the `Probe` comment says
   "it will be restarted if not". The enabled scenario only checks that it is stopped at the threshold.
5. `defect-grace`: the main process of a host task gets SIGKILL at once on cancel (`exec.CommandContext`), so its SIGTERM
   handler does not run and the grace period only helps its children. Enabled checks look at child processes only.

Seen while writing, no scenario:
- `envfile: file` as a string is refused (`Envfile` does not inherit `Strings.UnmarshalJSON`); the suite uses a list.
- A probe URL without a port prints as `localhost:0`; those two strings are not compared.

From reading only, not reproduced: TCP probes never close their connection; a port given as a JSON number leaves
`HostPort` 0, which the "all requested tasks are running" list prints.

## What it cannot check, and why

- Rare interleavings: only runs that happened are judged. Removing the `dispatches.fresh` check, or its `record` call, was
  **not** detected: the second run kills the first within microseconds, before the script can record its start.
- A cancelled run that goes on after it got the task lock was not detected either (`exec` refuses a cancelled context).
- A slow `/events` client that blocks the broadcast: not detected, no scenario fills its buffers.
- Real Docker and Kubernetes, registry credentials, pod logs, port forwarding, `execInContainer`: no server, no network.
- Wording of messages, colours, page content, opening the browser, data races as such (no `-race` build).
- The debounce of file events and exact delays: a loaded machine makes such limits unreliable.
- Interrupts within 1.5 s of a task's end, or as a restart is due: both results are accepted, because both are right.

Risks of a wrong verdict:
- The harness needs `RunSubgraph`'s signature, the `types` package and its getters. A harmless change to these gives exit 2.
- It needs a warm Go build cache. An empty one took between 2 and 3 minutes here, under load, for the Docker and Kubernetes packages alone, so a
  first run with a cold cache can pass 180 s.
- Each task uses an inotify instance (128 per user, shared by all jobs). When none is free the scenario is tried again up to 40 times,
  one second apart, then the exit code is 2. One early run failed for this reason, before the retry existed.
- After the first timeout the remaining scenarios are dropped, so a change that hangs still ends in time (longest seen: 134 s
  with three suites at once, before the time limit per step went from 50 s to 40 s).

## Trial on changed code

I made 47 breaking changes, one at a time, in copies of the code, and ran the suite on them, three at a time.
A first form of some changes did not compile (exit 2); I corrected and repeated those.
- 43 gave exit 1.
- 4 were missed: the two `dispatches` changes, the cancelled run and the slow client described above.

8 harmless changes (log and message wording, a rename, channel size, debounce, restart delay, extra delay, no change) all
gave exit 0.

These changes also shaped the suite: misses led to new scenarios (stall timer, silent service), and two false alarms
(a race in the fake Docker server, an interrupt just as a task ended) were fixed. So the rate is not an estimate for unseen
changes. Most breaking changes were not run again on the final version.

## Timings

Three clean runs in a row of the final suite, exit 0, load average about 25 on 4 cores: 33.7 s, 35.4 s, 31.9 s.

## Commands

All in this directory, with `GOCACHE`, `GOTMPDIR` and `TMPDIR` in `.tmp/` (removed at the end) except where noted.
- reading: `cat`, `ls`, `sed`, `grep`, `head`, `tail`, `date`, `uptime`, `env`, `du`, `ps`, `which`, `nproc`,
  `cat /proc/sys/fs/inotify/max_user_instances`, `git status --short`
- tools: `spin -V`, `gcc --version`, `go version`, `go env`, `python3 --version`, `perl -v`
- `go vet ./internal/` once and `go build -n ./spincheck/harness` once with the default `GOCACHE`. The `go vet` ran before
  I redirected the cache, so it may have written entries to `/root/.cache/go-build`, outside this directory.
- `go vet ./spincheck/harness`, `gofmt -l|-w spincheck`, `go build -buildvcs=false -o .tmp/h ./spincheck/harness`
- `.tmp/h run <dir>`, `.tmp/h encode <dir> spincheck/expected.txt data.h`
- `spin -a engine.pml`, `gcc -O1 -w -DSAFETY -DNOREDUCE -DVECTORSZ=2048 -o pan pan.c`, `./pan -m1000000 -c0`
- `./check.sh`, also with `CHECK_ONLY=<scenario>`, with `KEEP=<dir>` (keeps the recordings), and with a failing fake `spin`
  first in `PATH` (exit 2, as required)
- `python3 .tmp/mut.py [names]` (the trial: copies the code to `.tmp/m/<name>`, changes it, runs `check.sh`); one run was
  stopped with `pkill -f .tmp/mut.py`
- small `python3` and `perl` scripts to edit the files of the suite; `rm -rf`, `mkdir`, `mv`, `cp`, `chmod` in `.tmp/`

After `check.sh` runs, nothing stays: it works in `.spin-work.<pid>` and removes it.
