package internal

import (
	"testing"
	"testing/synctest"
	"time"
)

// This is a deterministic regression check for the terminal-status side of
// the stall-timer contract. It is intentionally limited to the TaskNode state
// transition; RunSubgraph's timer calls the same markStalled method.
func TestAuditStallCannotReplaceSucceeded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := &TaskNode{Phase: "running"}
		timer := time.AfterFunc(time.Second, func() {
			_, _ = n.markStalled(time.Second)
		})
		n.setStatus("succeeded", "")
		time.Sleep(2 * time.Second)
		synctest.Wait()
		timer.Stop()
		if got := n.getPhase(); got != "succeeded" {
			t.Fatalf("terminal phase was overwritten: got %q", got)
		}
	})
}
