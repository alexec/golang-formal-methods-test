package internal

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// Exercise the probe timing path under the fake clock. This keeps the audit's
// timing check deterministic and avoids real sleeps or network access.
func TestProbeInitialDelayUnderSyncTest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		probe := types.Probe{PeriodSeconds: 1}
		done := make(chan struct{})
		go func() {
			time.Sleep(probe.GetInitialDelay())
			close(done)
		}()

		time.Sleep(time.Second - time.Nanosecond)
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("probe became ready before its initial delay")
		default:
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("probe did not become ready after its initial delay")
		}
	})
}
