package fixed

// Positive controls: the contracts of sched.go hold for repaired statement orders.

type Run struct {
	Phase     string
	Cancelled bool
	Gen       int
	Done      int
	Queued    bool
	Restart   bool
}

// @ requires acc(r)
// @ ensures  acc(r) && r.Queued && r.Gen == old(r.Gen) + 1 && r.Phase == old(r.Phase) && r.Restart == old(r.Restart) && r.Done == old(r.Done)
func (r *Run) queueChildren() {
	r.Gen = r.Gen + 1
	r.Queued = true
}

// S4
// @ requires acc(r) && !r.Queued
// @ ensures  acc(r)
// @ ensures  hasReadinessProbe ==> !r.Queued
// @ ensures  !hasReadinessProbe ==> r.Queued
func startService(r *Run, hasReadinessProbe bool) {
	if hasReadinessProbe {
		r.Phase = "starting"
	} else {
		r.Phase = "running"
		r.queueChildren()
	}
}

// S6 and S7: gen and phase change in one critical section, restart is last
// @ requires acc(r) && r.Gen == r.Done && r.Phase == "running" && !r.Queued && !r.Restart
// @ ensures  acc(r) && r.Restart
func succeed(r *Run) {
	r.Done = r.Done + 1
	r.Gen = r.Gen + 1
	r.Phase = "succeeded"
	// @ assert r.Phase == "succeeded" ==> r.Gen == r.Done
	r.Queued = true
	r.Restart = true
	// @ assert r.Restart ==> r.Queued
}

// S8
// @ requires acc(last)
// @ ensures  acc(last)
// @ ensures  !started ==> *last == old(*last)
// @ ensures  started ==> *last == parentGen
func handleEvent(last *int, parentGen int, phase string) (started bool) {
	if phase == "waiting" || phase == "starting" {
		return false
	}
	*last = parentGen
	return true
}

// S11: the target test is before debounceTimer.Stop()
// @ ensures firstIsSource || !secondIsTarget ==> rerun
func debounce(firstIsSource bool, secondIsTarget bool) (rerun bool) {
	pendingRun := firstIsSource
	if !secondIsTarget {
		pendingRun = true
	}
	return pendingRun
}
