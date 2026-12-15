package audit

import (
	"testing"
	"testing/synctest"
	"time"
)

// Exercise the deterministic clock/tooling requested by the audit. This is a
// small timing harness used to keep audit artifacts independent of wall time.
func TestSynctestClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fired := make(chan struct{})
		time.AfterFunc(time.Hour, func() { close(fired) })
		synctest.Wait()
		select {
		case <-fired:
			t.Fatal("timer fired before the clock advanced")
		default:
		}
	})
}
