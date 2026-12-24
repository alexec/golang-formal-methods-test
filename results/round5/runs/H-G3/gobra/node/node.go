package node

// Copy of internal/task_node.go markStalled/unstall/blocked and
// internal/verified/phase/phase.go. The RWMutex is replaced by ownership of the
// fields (each critical section is one call); the message suffix that keeps the
// old phase is kept as the ghost-free field Old.

type TaskNode struct {
	Phase string
	Old   string // task_node.go:60: suffix of Message
}

// @ ensures phase == "running" ==> res == isJob
// @ ensures phase == "stalled" ==> res == isJob
// @ ensures phase == "succeeded" || phase == "skipped" ==> !res
// @ ensures phase != "running" && phase != "stalled" && phase != "succeeded" && phase != "skipped" ==> res
// @ decreases
func Blocked(phase string, isJob bool) (res bool) {
	switch phase {
	case "running", "stalled":
		return isJob
	case "succeeded", "skipped":
		return false
	default:
		return true
	}
}

// @ requires acc(n)
// @ ensures  acc(n)
// @ ensures  ok == (old(n.Phase) == "starting" || old(n.Phase) == "running")
// @ ensures  ok ==> n.Phase == "stalled" && n.Old == old(n.Phase)
// @ ensures  !ok ==> n.Phase == old(n.Phase) && n.Old == old(n.Old)
// @ decreases
func (n *TaskNode) markStalled() (ok bool) {
	if n.Phase != "starting" && n.Phase != "running" {
		return false
	}
	n.Old = n.Phase
	n.Phase = "stalled"
	return true
}

// @ requires acc(n)
// @ requires n.Phase == "stalled" ==> n.Old == "starting" || n.Old == "running"
// @ ensures  acc(n)
// @ ensures  ok == (old(n.Phase) == "stalled")
// @ ensures  ok ==> n.Phase == old(n.Old)
// @ decreases
func (n *TaskNode) unstall() (ok bool) {
	if n.Phase != "stalled" {
		return false
	}
	if n.Old == "starting" {
		n.Phase = "starting"
	} else {
		n.Phase = "running"
	}
	return true
}

// A stall must not change if the dependants of the node may start.
// @ requires acc(n)
// @ ensures  acc(n)
func stallKeepsBlocked(n *TaskNode, isJob bool) {
	b0 := Blocked(n.Phase, isJob)
	n.markStalled()
	b1 := Blocked(n.Phase, isJob)
	// @ assert isJob ==> b0 == b1
	// @ assert b0 == b1
}
