# Check suite: Go tests, `-race`, `testing/synctest`

Run `./check.sh`. Exit 0: all checks pass. 1: a violation (failed test, data race, panic or hang). 2: could not build.

## Files

Part of the suite:

- `check.sh`
- `internal/checks/*_test.go`: black-box checks. They use only exported names.
- `internal/whitebox_check_test.go`: checks of unexported parts, behind the build tag `checkwhitebox`.
- `check-cache/`: 1.6 GB of compiled dependencies (Go build cache). **Copy it with the suite.** A cold `-race`
  build took 3 to 4.5 minutes here, which is over the 180 s limit. The cache is valid for this Go version
  (1.27.5), platform and module cache path. Without it, `check.sh` uses the normal Go cache, and exits 2 if the
  build does not finish in time. About half of it is from `go vet` and is not needed.

Not part of the suite, safe to delete: `.tmp/` (4.7 GB) and `.gocache/` (1.6 GB). They are my scratch copies and first
build cache. The command that removed them was refused by a safety check, so they are still here.

## What it checks

- Engine, with real processes: order, only the requested subgraph runs, invalid workflows, failure stops the run and
  is named in the error, restart policies, readiness (TCP, HTTP, default port), a failed probe stops the process,
  skip and targets, mutex and semaphore limits and their release, environment precedence, logs, task and graph hooks,
  interrupt (group TERM, grace period, KILL, no survivors), file watch (restart, no overlap, new directories,
  debounce), more than 100 phase changes without the UI.
- UI server: `/`, `/dag`, `/events` (live events and a snapshot for a late client), `/logs/{task}`, stalled phases, shutdown.
- `proc`: host processes; containers against a fake Docker API (config, reuse, replace, exit code, stop);
  Kubernetes manifests against a fake API server (order, labels, namespace, unchanged, changed).
- `types`: JSON forms, round trips, defaults, `Validate`.
- White-box: `probeLoop` in fake time (synctest), stall transitions, `dispatches`, DAG functions against a reference on
  1500 random graphs, `logWriter`, terminal title, phase and hook tables, locks under `-race`.

## Defects in the current code, and how the checks avoid them

Seen in a run:

1. **The grace period does not apply to the main process.** On cancel, `exec.CommandContext` sends KILL to it at once.
   Only its children get TERM and the grace period. The checks trap TERM in a child of the shell.
2. **A task with several parents can run twice.** A parent is "succeeded" before its `gen` goes up, so a child that
   starts in between is started again. The checks allow up to one run per parent when parents finish together. They want
   exactly one run when the parents finish far apart.
3. **A readiness probe on a service without `ports` does not hold its children.** The service is "running" at once.
   The HTTP readiness check sets `ports`.
4. **A failed liveness probe does not restart the task**, although the field comment says so. The phase ends as
   "cancelled" (1 start in 9 s). The check only wants the process to stop.
5. **An interrupt while a task waits for a semaphore is reported as a failure** of that task. Not checked.
6. **Children of a job with `restartPolicy: Always` wait 3 s** for the restart pause. Not checked.
7. **One inotify instance per task.** The limit here is 128 for all processes of the user, so large workflows fail
   with "too many open files". The checks use few tasks and start again after this error.

From reading only, not run:

8. `/events` puts one state per node in a queue of 100 before it reads any, so it hangs with more than 100 nodes.
9. A failed readiness probe takes the same path as defect 4.
10. `docker` list errors in the first `getContainer` call of `container.Run` are ignored.

## What it cannot check, and why

- Real Docker and Kubernetes, image build, registry login, pod logs and port-forwarding: no daemon or network.
- Whole-engine runs in synctest: fsnotify and child processes block outside the bubble, so fake time does not advance.
  Only `probeLoop` uses it. Engine checks use real time and wide limits.
- Rare interleavings. The race detector sees only what runs. In particular, a broken `dispatches.fresh` rule at its
  call in `run.go` is **not** caught: I turned the rule off and the counts looked the same as defect 2.
  Only the function itself is checked.
- The look of the UI page, colours, exact log text, opening a browser, a real terminal, signals to kit itself.
- If a change renames something that the white-box checks use, they do not compile. `check.sh` then prints a warning,
  skips them and can still exit 0. The black-box checks still judge the change.

## Trial changes

I wrote 24 behaviour changes and one harmless rename. I ran 22 of the 24, and the rename, in scratch copies.

- First batch, with an earlier version of the suite, 12 results: all exit 1. But two checks in it
  (`TestManyTasksWithoutUIComplete`, `TestWatchFileNewDirAndDebounce`) also failed for unrelated changes, because the
  machine ran out of inotify instances or was slow. So for `skip-no-children`, `no-mutex-unlock` and the like, the listed failures prove less than
  they seem to. I then replaced the first check with a smaller one. I did not run the other 11 again.
- `restart-ignored-never` was one of these false results. On the final suite it exits 0, which is right: a failed task
  with policy Never already ends the run, so the change has no effect.
- Second batch, on the final suite: 9 changes exit 1, each through a related check. `stall-restart` did not compile
  (exit 2), so it tests nothing. The harmless rename exits 0 with the white-box warning.
- `skip-oldest` and `cycle-check-off` were not run.

These are changes that I chose, so this is not a detection rate.

## Clean runs

Final suite, three in a row, each in a fresh copy, load average 15 to 22 on 4 CPUs, no Go variables set:

| Run | Exit | Time |
|---|---|---|
| 1 | 0 | 34.3 s |
| 2 | 0 | 21.8 s |
| 3 | 0 | 17.9 s |

Three copies at the same time, before these: all exit 0, 64 s, 65 s and 55 s (load 25).
An earlier version failed one of three clean runs in the debounce check. That check now accepts one good round out of
four. It can still give a false alarm on a machine that is slow for all four.

## Commands

All in this directory, with `GOCACHE`, `GOTMPDIR` and `TMPDIR` inside it and `GOPROXY=off`, except the clean runs.
Shell loops and heredocs are shortened.

```
cat TASK.md; ls -laR .; date; go version; nproc; cat go.mod; cat internal/...; git status; uptime; df -h .
go env GOCACHE GOMODCACHE GOFLAGS GOPROXY CGO_ENABLED; which gcc sh python3
go build -race ./internal/... ; go vet ./internal/... ; du -sh .gocache
gofmt -l / -w internal/checks internal/whitebox_check_test.go
go test -c -race -vet=off -ldflags='-s -w' -o .tmp/bb.test ./internal/checks
go test -c -race -vet=off -ldflags='-s -w' -tags checkwhitebox -o .tmp/wb.test ./internal
.tmp/wb.test -test.v ; .tmp/bb.test -test.v -test.parallel 16 (then 12)
.tmp/bb.test -test.v -test.run Debounce            (3 times)
.tmp/bb.test, .tmp/mut.test -test.v -test.run ManyParents   (13 times each; mut.test has the fresh rule off)
cat /proc/sys/fs/inotify/max_user_instances ; grep, sort, uniq, head on the output files
python3 - (small scripts that edited my own test files)
GOCACHE=$PWD/check-cache go test -c ... (both binaries, to fill check-cache) ; du, ls, find on check-cache
cp -r (suite) .tmp/fresh ; ./check.sh              (3 times)
go vet ./internal/checks
timeout 580 python3 .tmp/mutate.py                 (first batch, stopped by me; kill and pkill of its own processes)
cp -r (suite) .tmp/c1..c3 ; ./check.sh             (3 at the same time)
timeout 330 python3 .tmp/mutate.py HARMLESS-rename no-pgid-kill no-kill env-order stale-unlocked-phase
    subscribe-no-newdir snapshot-missing log-writer-nolock stall-restart job-running-unblocks
    cancel-is-failure restart-ignored-never
go test -race -vet=off -v -run TestDef ./internal/checks    (in .tmp/d, shows defects 4, 5, 6)
cp -r (suite) .tmp/clean1..3 ; .tmp/cleanN/check.sh (the clean runs above)
rm -rf of scratch copies in .tmp                   (the last one, with .gocache, was refused and did not run)
```
