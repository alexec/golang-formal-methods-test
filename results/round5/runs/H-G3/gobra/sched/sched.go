package sched

// Sequential fragments of internal/run.go. Channel sends, timers and contexts
// are fields of Run; each function keeps the statement order of the source.

type Run struct {
	Phase        string
	Cancelled    bool // ctx.Err() == context.Canceled
	Gen          int  // node.gen
	Done         int  // number of successful runs so far (specification only)
	Queued       bool // queueChildren was called in this run
	Restart      bool // "events <- node.Name" was sent
	QueuedBefore bool // children were queued before the restart event
	Failure      bool // a failure was reported in this run
}

// run.go:477-481 and 490-493: the probe callback with ok == false
// @ requires acc(r)
// @ ensures  acc(r) && r.Phase == "failed" && r.Cancelled && r.Failure
// @ ensures  r.Restart == old(r.Restart) && r.Queued == old(r.Queued)
func (r *Run) probeFailed() {
	r.Phase = "failed"
	r.Failure = true
	r.Cancelled = true
}

// run.go:510-518
// @ requires acc(r)
// @ ensures  acc(r) && r.Phase == old(r.Phase) && r.Queued == old(r.Queued) && r.Gen == old(r.Gen) && r.Done == old(r.Done)
// @ ensures  old(r.Cancelled) ==> r.Restart == old(r.Restart)
// @ ensures  !old(r.Cancelled) ==> r.Restart && r.Cancelled
func (r *Run) restart() {
	if r.Cancelled {
		return
	}
	r.Cancelled = true
	r.Restart = true
}

// run.go:435-444
// @ requires acc(r)
// @ ensures  acc(r) && r.Queued && r.Gen == old(r.Gen) + 1 && r.Phase == old(r.Phase) && r.Restart == old(r.Restart) && r.Done == old(r.Done)
func (r *Run) queueChildren() {
	r.Gen = r.Gen + 1
	r.Queued = true
}

// run.go:554-580, the part after p.Run
// @ requires acc(r)
// @ ensures  acc(r)
// @ ensures  old(r.Cancelled) ==> r.Phase == "cancelled" && !r.Queued == !old(r.Queued) && r.Restart == old(r.Restart)
// @ ensures  !old(r.Cancelled) && failed && policy != "Never" ==> r.Restart
func (r *Run) end(failed bool, policy string) {
	if r.Cancelled {
		r.Phase = "cancelled"
		return
	}
	if failed {
		r.Phase = "failed"
	} else {
		r.Phase = "succeeded"
	}
	if failed {
		if policy != "Never" {
			r.restart()
		}
		return
	}
	if policy == "Always" {
		r.restart()
	}
	r.queueChildren()
}

// S1: task.go:47 "A probe to check if the task is alive, it will be restarted if not."
// @ requires acc(r) && !r.Cancelled && !r.Restart && policy == "Always"
// @ ensures  acc(r)
// @ ensures  r.Restart
func livenessFailureRestarts(r *Run, policy string) {
	r.probeFailed()
	r.end(true, policy)
}

// S2: a run whose probe failed must end as failed (run.go:259-265 builds the exit status from it)
// @ requires acc(r) && !r.Cancelled
// @ ensures  acc(r)
// @ ensures  r.Phase == "failed"
func probeFailureIsReported(r *Run) {
	r.probeFailed()
	r.end(true, "Never")
}

// S3: the process failed; during the 3 s of restart() the probe loop still runs and fails
// @ requires acc(r) && !r.Cancelled && !r.Restart
// @ ensures  acc(r)
// @ ensures  r.Restart
func probeFailsDuringBackoff(r *Run) {
	r.Phase = "failed"
	r.probeFailed()
	r.restart()
}

// S4: run.go:498-508. A service with a readiness probe must not release its children here.
// @ requires acc(r) && !r.Queued
// @ ensures  acc(r)
// @ ensures  hasReadinessProbe ==> !r.Queued
func startService(r *Run, portsNil bool, hasReadinessProbe bool) {
	if !portsNil {
		r.Phase = "starting"
	} else {
		r.Phase = "running"
		r.queueChildren()
	}
}

// S5: run.go:466-469. Acquire returns ctx.Err() if ctx is cancelled first.
// An interrupt is not a failure (hook.go:18).
// @ requires acc(r) && r.Phase == "waiting"
// @ ensures  acc(r)
// @ ensures  r.Cancelled ==> r.Phase != "failed"
func acquire(r *Run, free bool) {
	if !free {
		r.Cancelled = true
		r.Phase = "failed"
		return
	}
}

// S6: run.go:564-580 and 436. The main loop can read Phase and Gen of this node
// at every statement boundary. If Phase lets the children start, Gen must
// already count this run, or a child runs with a stale gen and once more later.
// @ requires acc(r) && !r.Cancelled && r.Gen == r.Done && r.Phase == "running"
// @ ensures  acc(r)
func succeed(r *Run) {
	r.Done = r.Done + 1
	r.Phase = "succeeded"
	// here: runLifecycleHook(onSuccess) and, with policy Always, 3 s of restart()
	// @ assert r.Phase == "succeeded" ==> r.Gen == r.Done
	r.queueChildren()
}

// S7: run.go:577-580. Children must be queued before the restart event makes
// the node wait (and block its children) again.
// @ requires acc(r) && !r.Queued && !r.Cancelled
// @ ensures  acc(r)
func alwaysJob(r *Run) {
	r.restart()
	// @ assert r.Restart ==> r.Queued
	r.queueChildren()
}

// S8: run.go:376-383 for one parent. An event that does not start a run must
// not be recorded as a run (dispatch.go:29).
// @ requires acc(last)
// @ ensures  acc(last)
// @ ensures  !started ==> *last == old(*last)
func handleEvent(last *int, parentGen int, phase string) (started bool) {
	*last = parentGen
	if phase == "waiting" || phase == "starting" {
		return false
	}
	return true
}

// S9: run.go:214-222 and 498-507. stallTimers are armed once when kit starts
// and re-armed only by output (run.go:530). A task that starts running must
// have an armed timer.
// @ requires 0 <= startedAt && 0 < timeout
// @ ensures  armed
func runningTaskHasTimer(startedAt int, timeout int) (armed bool) {
	armedUntil := timeout
	return startedAt <= armedUntil
}

// S10: run.go:301-325 for one requested service: kit must not exit while it runs.
// @ requires isService
// @ ensures  exit ==> phase != "running" && phase != "stalled"
func poison(phase string, isService bool, policy string) (exit bool) {
	isComplete := false
	pending := true
	switch phase {
	case "succeeded", "skipped":
		isComplete = true
	case "running", "stalled":
		isComplete = isService
	}
	if isComplete {
		if policy != "Always" {
			pending = false
		}
	}
	return !pending
}

// S11: run.go:161-171. A source write arrives, then a target write within 100 ms.
// Result: the timer that is pending at the end is for the last event.
// @ ensures firstIsSource ==> rerun
func debounce(firstIsSource bool, secondIsTarget bool) (rerun bool) {
	pendingIsTarget := !firstIsSource
	// second event: debounceTimer.Stop(); debounceTimer = AfterFunc(...)
	pendingIsTarget = secondIsTarget
	if pendingIsTarget {
		return false
	}
	return true
}
