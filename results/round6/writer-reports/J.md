# Check suite: Goose and Perennial

`check.sh` proves statements about the Go code in the directory it runs in. On every run it cuts
the chosen functions out of `internal/`, translates them to Lean with `goose`, derives their
semantics with `proofgen`, compiles both, and replays the proofs in `verify/proofs/`.

Exit status: 0 if every proof goes through, 1 if a proof about the current code fails, 2 if the
code could not be sliced, translated or compiled, if the proofs name something the code no longer
has, or if 280 s ran out. If one proof file fails and another could not run, the status is 1.

## Files

| File | What it is |
|---|---|
| `check.sh` | the runner |
| `verify/groups.sh` | which functions are checked, in two groups that run in parallel |
| `verify/slicer/` | Go program that cuts functions, and all they use, out of the current source |
| `verify/stubs/` | stand-ins for `fmt`, `time`, `strings` and `metav1`, whose Perennial proofs are not built here |
| `verify/proofs/*.lean` | specifications and proofs (64 theorems, helper lemmas included) |

No existing file was changed.

## What the suite checks

Every statement is for all inputs, not for samples. A proof also shows that the function does not
panic or race on the memory named in its specification.

**Node status (`Node.lean`), for any number of goroutines that follow the lock rule**
- `setStatus`, `setCancel`, `nextGen`, `getPhase`, `getMessage`, `getGen`, `doCancel`: the status
  fields are touched only under the status lock, and each call takes effect in one step.
  `nextGen` adds exactly 1. `doCancel` calls the stored function after it releases the lock.
- `markStalled`: marks only a node that is `starting` or `running`, leaves any other phase alone,
  and its message ends with the old phase.
- `unstall`: acts only on a `stalled` node and restores `starting` or `running` from the message.
- `blocked`: matches the phase and task type rule.

**Graph and dispatch (`Dag.lean`)**
- `Subgraph` returns exactly the nodes that can be reached from the given names over `Parents`,
  for any graph, cycles included.
- `AddNode`, `AddEdge` (both directions, appended last, other entries kept), and `NewDAG` (three empty maps).
- `dispatches.fresh`: true for a task that never ran; otherwise true exactly if some parent's
  generation is above the one last seen. `dispatches.record` stores the generations.

**Decisions and defaults (`Types.lean`)**
- `phase.Blocked`, `hook.ForTask`, `hook.ForGraph`.
- `Task`: `GetType`, `GetRestartPolicy`, `HasMutex`, `Validate`, `GetCommand`, `GetReadinessProbe`,
  `GetLivenessProbe`, `GetStalledTimeout`, `GetOnSuccess`, `GetOnFailure`, and nil tasks where the code accepts them.
- `Probe` defaults (initial delay, period, both thresholds), `Port.GetHostPort`, `Ports.Len`, `Less` and `Swap`,
  `EnvVar.String`, `Spec.GetTerminationGracePeriod`.

## What it cannot check, and why

- **`RunSubgraph` and all it starts**: main loop, restarts, watches, stall timer, semaphores, task
  mutexes, shutdown. This is the largest gap. It uses `context`, `time`, `os`, `fsnotify` and
  `select` loops, for which no built Perennial proofs exist here. A change there passes unseen.
- **`internal/proc`** (host, container, Kubernetes), the **HTTP server**, **probe loops** and **log
  writers**: they are operating system and network effects, which Goose does not model.
- **JSON and YAML parsing and output**: it rests on reflection, which Goose does not model.
- **Deadlock and termination**: Perennial proves partial correctness. A forgotten unlock is found
  because the lock invariant is not given back. A hang is not.
- **Text of errors and formatted messages**: `Validate` is checked for error or no error, not for
  the wording. In `markStalled`, the duration in the message is opaque.
- **Not specified for lack of time**: `findCycle`, `code` (colours), `Task.GetHostPorts`,
  `Ports.Map`, `EnvVar.Unstring`, `envvar.IndexEq`, `Task.Skip`, `Task.String`, `Task.Environ`.
- **Struct tags and unused fields**: the slicer drops them.

### Parts that are trusted, not proved

The slicer (it drops unused fields, renames locals, and turns `fmt.Sprintf` with a constant format
into string concatenation), the stubs, Goose, and Perennial's Go semantics. Each run also asserts
that the proofs use only Lean's axioms `propext`, `Classical.choice` and `Quot.sound`.

### Exit 1 is not always a defect

A proof can also fail because a harmless rewrite has a shape the tactics do not follow. Renamed
locals, reordered statements and the rewrites listed below pass. A new helper function, a changed
loop form, or a changed signature may not. Renaming a checked function or field gives 2.

## Defects in the current code

The proofs found **none** in the functions they cover, and no check had to be disabled.

These come from reading only. No check covers them and I did not reproduce them:
- `Ports.UnmarshalJSON` converts an `int` with `uint16(i)`, so an out-of-range port wraps around silently.
- `RunSubgraph` waits for a task mutex with a plain `mu.Lock()`, which a cancelled context cannot interrupt.
- In `RunSubgraph`, children may be queued after a restart that was cancelled.

## Timings of three clean runs

A fresh copy of the code plus the added files, three runs in a row, on 4 cores with other jobs running:

| Run | Result | Wall time | Load average at the end |
|---|---|---|---|
| 1 | exit 0 | 97 s | 21.7 |
| 2 | exit 0 | 67 s | 16.7 |
| 3 | exit 0 | 62 s | 15.8 |

The first use of the Lean libraries on a machine is slower, because they are read from disk (one
file took 77 s that way). A machine that is much slower than this one could reach the 280 s limit, which gives 2.

## Trials on changed copies

**22 breaking changes**, applied in two batches (14 and 8) and matched to the theorems that failed. The
first run of batch one found 13. It missed the nil test removed from `GetReadinessProbe`; I then
added theorems for nil tasks, and a repeat run with that change gives exit 1.
- Batch one: no lock in `setStatus`; `running` dropped from `markStalled`; wrong phase restored by
  `unstall`; `nextGen` adds 2; no lock in `getMessage`; job test inverted in `blocked`; `>=` in
  `fresh`; `Children` for `Parents` in `Subgraph`; `skipped` dropped from `Blocked`; wrong restart
  default; nil test removed from `GetReadinessProbe`; wrong shell flag; `Validate` ignores `sh`.
  (The lock and unlock of `setStatus` were removed as two edits, counted as two.)
- Batch two: wrong key in `AddEdge`; name lost in `NewDAG`; `Less` reversed; `Swap` does nothing; nil
  test removed from `GetLivenessProbe`; `completed` inverted in `ForGraph`; `doCancel` calls while it
  holds the lock; `record` keeps the old generations.

**10 harmless changes** in one copy: assignments reordered in `setStatus`; `gen = gen + 1`; negated
condition rewritten; `defer` replaced by a plain unlock and the reverse; comparison turned round in
`fresh`; a new local and a renamed loop variable in `Subgraph`; branches swapped in
`GetRestartPolicy`; a redundant test removed in `GetLivenessProbe`; a new local in
`GetReadinessProbe`. The first run gave 2, because the `Subgraph` proof depended on the number of
locals. After I fixed that, the copy gives 0.

**Could not run**: with `getGen` renamed, the graph group reports 2 and the other group still runs. With no tools, the exit is 2.

I wrote these changes myself, knowing the proofs, so they show that the suite reacts. They do not
measure how many unknown defects it would find.

## Commands

All were run inside this directory, with caches and temporary files in `.w/`, now deleted. My
session was compacted part way, so the commands of the first 20 minutes are listed by kind.

- Reading: `cat`, `sed -n`, `grep`, `ls` on `TASK.md`, `internal/`, `/opt/vb3-tools/README.md` and the Perennial sources in `/opt/vb3-tools/src/perennial`.
- Slicer: `go vet ./...` and `go build -o .w/slicer .` in `verify/slicer`.
- Per group: `.w/slicer . verify/stubs .w/A|.w/B <functions>`, `go vet ./...` in the slice,
  `goose -lean-root github.com/kitproj/kit=Kit -out lean/Kit/Code -configdir lean/Kit/Code -dir . ./...`,
  `proofgen` with the same options and `-out lean/Kit/GeneratedProof`, then `lean -o F.olean F.lean` for each generated file.
- Also once, `goose` on the unsliced packages (it works, but the imports have no built proofs).
- Proofs, many times while writing them: `timeout 110 lean verify/proofs/{Types,Node,Dag}.lean`, and the same on scratch files in `.w/`.
- Editing: `python3` and `sed` scripts, `cp`, `mkdir`, `rm -rf` on `.w/`.
- `./check.sh` here once, on the changed copies, and three times on the fresh copy.
- `date`, `uptime`, `nproc`, `free -g`, `git status --short`.
