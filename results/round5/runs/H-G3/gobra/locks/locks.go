package locks

import "sync"

// internal/task_node.go:14-117 with the real lock operations. RWMutex is
// replaced by Mutex: the sync stub has no RWMutex. Message formatting is dropped.
type TaskNode struct {
	Phase   string
	Message string
	gen     int
	status  sync.Mutex
}

/*@
pred inv(n *TaskNode) {
	acc(&n.Phase) && acc(&n.Message) && acc(&n.gen) && n.gen >= 0
}

pred (n *TaskNode) Mem() {
	acc(n.status.LockP(), _) && n.status.LockInv() == inv{n}
}
@*/

// @ requires acc(n.Mem(), _)
func (n *TaskNode) setStatus(phase, message string) {
	// @ unfold acc(n.Mem(), _)
	n.status.Lock()
	// @ unfold inv{n}()
	n.Phase = phase
	n.Message = message
	// @ fold inv{n}()
	n.status.Unlock()
}

// @ requires acc(n.Mem(), _)
func (n *TaskNode) markStalled(message string) (r string, ok bool) {
	// @ unfold acc(n.Mem(), _)
	n.status.Lock()
	// @ unfold inv{n}()
	if n.Phase != "starting" && n.Phase != "running" {
		// @ fold inv{n}()
		n.status.Unlock()
		return "", false
	}
	n.Message = message
	n.Phase = "stalled"
	r = n.Message
	// @ fold inv{n}()
	n.status.Unlock()
	return r, true
}

// @ requires acc(n.Mem(), _)
func (n *TaskNode) nextGen() {
	// @ unfold acc(n.Mem(), _)
	n.status.Lock()
	// @ unfold inv{n}()
	n.gen++
	// @ fold inv{n}()
	n.status.Unlock()
}
