package internal

import (
	"testing"
	"testing/synctest"
	"time"
)

// Deterministically exercises the scheduler's stall transition boundary. This
// is a model check for the lock-protected state transition used by the real
// timer callback; it avoids wall-clock sleeps.
func TestSchedulerAudit_StallBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := &TaskNode{Phase: "running"}
		timer := time.NewTimer(time.Second)
		go func() {
			<-timer.C
			n.markStalled(time.Second)
		}()
		time.Sleep(time.Second)
		synctest.Wait()
		if got := n.getPhase(); got != "stalled" {
			t.Fatalf("phase after timer = %q, want stalled", got)
		}
		if _, ok := n.unstall(); !ok {
			t.Fatal("stalled node did not unstall")
		}
	})
}
