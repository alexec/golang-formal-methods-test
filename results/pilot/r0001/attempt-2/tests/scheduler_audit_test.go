package internal

import "testing"

// This is the scheduler's dispatch rule reduced to the state it uses. It
// documents the reachable duplicate-notification schedule: a service can
// queue children from readiness and then queue them again on successful exit.
func TestAuditRepeatedParentNotificationStartsChildAgain(t *testing.T) {
	last := dispatches{}
	parentGeneration := 0
	starts := 0
	queueChild := func() {
		parentGeneration++
		if last.fresh("job", map[string]int{"service": parentGeneration}) {
			last.record("job", map[string]int{"service": parentGeneration})
			starts++
		}
	}

	// No restart or file watcher is involved: these are the two calls made by
	// the readiness-success and successful-exit paths.
	queueChild()
	queueChild()
	if starts != 2 {
		t.Fatalf("model did not reproduce repeated parent notification: starts=%d", starts)
	}
}
