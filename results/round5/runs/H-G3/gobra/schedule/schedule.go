package schedule

// Concrete schedules through run.go:356-383 for child C with parents A and B
// and the exact comparison of dispatch.go:21-25. seen* is lastRuns[C].

type St struct {
	genA, genB   int
	seen         bool
	seenA, seenB int
	runs         int
}

// childEvent for C; parentsOpen is !blocked, phase is C's phase
// @ requires acc(s)
// @ ensures  acc(s) && s.genA == old(s.genA) && s.genB == old(s.genB)
// @ ensures  let f := !old(s.seen) || old(s.genA) > old(s.seenA) || old(s.genB) > old(s.seenB) in (
// @ 	(parentsOpen && f ==> s.seen && s.seenA == s.genA && s.seenB == s.genB) &&
// @ 	(parentsOpen && f && phase != "waiting" && phase != "starting" ==> s.runs == old(s.runs) + 1) &&
// @ 	(!(parentsOpen && f && phase != "waiting" && phase != "starting") ==> s.runs == old(s.runs)) &&
// @ 	(!(parentsOpen && f) ==> s.seen == old(s.seen) && s.seenA == old(s.seenA) && s.seenB == old(s.seenB)))
func (s *St) childEvent(parentsOpen bool, phase string) {
	if !parentsOpen {
		return
	}
	if s.seen && !(s.genA > s.seenA || s.genB > s.seenB) {
		return
	}
	s.seen = true
	s.seenA = s.genA
	s.seenB = s.genB
	if phase == "waiting" || phase == "starting" {
		return
	}
	s.runs++
}

// Each parent succeeds exactly once, so C must run exactly once.
// @ requires acc(s) && s.genA == 0 && s.genB == 0 && !s.seen && s.runs == 0
func twoParents(s *St) {
	// A: setNodeStatus("succeeded"), then its onSuccess hook runs (gen still 0)
	// B: setNodeStatus("succeeded"), nextGen, childEvent(C)
	s.genB++
	s.childEvent(true, "pending")
	// @ assert s.runs == 1
	// A: the hook ends, nextGen, childEvent(C); C is running or has succeeded
	s.genA++
	s.childEvent(true, "running")
	// @ assert s.runs == 1
}

// C ran for gens (1,1) and is "starting" again; A and B both finish a new run.
// C must start again after them.
// @ requires acc(s) && s.genA == 1 && s.genB == 1 && s.seen && s.seenA == 1 && s.seenB == 1 && s.runs == 2
func lostUpdate(s *St) {
	s.genA++
	s.genB++
	s.childEvent(true, "starting") // from A: dropped but recorded
	s.childEvent(true, "running")  // from B: "not fresh"
	// @ assert s.runs == 3
}
