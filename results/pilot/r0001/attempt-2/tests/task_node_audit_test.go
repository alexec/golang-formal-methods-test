package internal

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestAuditStallTimerDoesNotOverwriteFinalStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		node := &TaskNode{Phase: "running"}
		time.AfterFunc(time.Second, func() { node.markStalled(time.Second) })
		node.setStatus("succeeded", "")
		synctest.Wait()
		if got := node.getPhase(); got != "succeeded" {
			t.Fatalf("completed status overwritten by stall timer: %q", got)
		}
	})
}
