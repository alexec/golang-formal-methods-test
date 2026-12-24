# What go2lean needs for Kit

**go2lean v0.35.0 · Kit 97fa6a4 · 23 December 2026**

## How the list was made

`go2lean needs` was run on the clean code with a trivial contract (`//lean:ensures true`) on `RunSubgraph`, `probeLoop`, `findCycle` and `Subgraph`. It reports what those four functions and everything they use still need. No planted defect informed the list. More gaps may appear once these are closed.

Full output: [the four functions](results/round6/go2lean-needs-core.txt), [every function](results/round6/go2lean-needs-all.txt).

## Library functions and types with no model (13)

| Name | Places |
|---|---:|
| `context.Context` | 5 |
| `net/http.ServeMux.HandleFunc` | 4 |
| `sync.WaitGroup` | 3 |
| `context.CancelFunc` | 2 |
| `net/http.Server` | 2 |
| `net.Listener` | 1 |
| `net/http.NewServeMux` | 1 |
| `net/http.ServeMux` | 1 |
| `net/http.Server.ListenAndServe` | 1 |
| `os/signal.NotifyContext` | 1 |
| `path/filepath.Walk` | 1 |
| `sync.WaitGroup.Add` | 1 |
| `time.AfterFunc` | 1 |

Other modules, which go2lean does not translate: `fsnotify.NewWatcher`, `fsnotify.Watcher`, `fsnotify.Watcher.Add` and `browser.OpenURL`. These can sit behind `//lean:trusted` functions.

## Language constructs (38 kinds, 142 places)

Suggested order. It is a judgement from the counts and from which constructs carry the run loop.

1. **Concurrency in the run loop.** `channels` (7), `go` statements (4). go2lean supports both in `//lean:system` programs, which this run did not declare. Its documentation says such programs have no `context` package, no channels of structs or pointers to structs, integer and boolean values only, and need a small finite state space. Kit's loop needs `context` and timers, so this is the main gap.
2. **`String` and `Error` methods passed to `fmt` and `log`** (about 60 places, the largest group). This may be the cheapest large win.
3. **Shared memory.** Writes through a range-loop pointer (8), maps of slices or pointers (7), copies of pointers (6).
4. **Function literals that change captured variables**, in `dag.go` (`Subgraph`, `findCycle`).
5. **Smaller items:** comparison of a slice with nil (3), `type struct{}` (2), `defer` in a loop (1).

Two loops also need a `//lean:decreases` comment. That is the suite writer's work, not go2lean's.

## Testing go2lean as if finished

Each new version should get a fresh suite from a writer that sees only the clean code. Features should be chosen from this list, not from the defects that go2lean missed, or the next score will overstate what it finds in other code.
