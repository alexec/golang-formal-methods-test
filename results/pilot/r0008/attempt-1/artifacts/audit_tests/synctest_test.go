package audit_tests

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// This is a small deterministic concurrency model used to exercise the
// audit harness with testing/synctest; production files are not modified.
func TestSynctestTimerAndCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var completed atomic.Bool
		go func() {
			time.Sleep(time.Second)
			completed.Store(true)
		}()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if !completed.Load() {
			t.Fatal("completion goroutine did not run")
		}
	})
}
