package internal

import (
	"testing"
	"testing/synctest"
	"time"
)

// This is a schedule model for the unguarded phase check in run.go:199-204.
// It is intentionally a model, not a claim that the production timer always
// wins this race.
func TestAuditStallCompletionInterleavingModel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		phase := "running"
		inspected := make(chan struct{})
		continueTimer := make(chan struct{})
		time.AfterFunc(time.Second, func() {
			if phase == "running" {
				close(inspected)
				<-continueTimer
				phase = "stalled"
			}
		})
		time.Sleep(time.Second)
		<-inspected
		phase = "succeeded"
		close(continueTimer)
		synctest.Wait()
		if phase != "stalled" {
			t.Fatalf("model did not produce the stale-timer overwrite: %s", phase)
		}
	})
}

