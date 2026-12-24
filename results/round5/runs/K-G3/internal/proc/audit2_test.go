package proc

import (
	"context"
	"io"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// restart: run 1 has returned and its ctx is cancelled, then run 2 starts
func TestAuditContainerOldStopHitsNewRun(t *testing.T) {
	bad := 0
	for range 50 {
		f := &fakeDocker{}
		s := httptest.NewServer(f)
		t.Setenv("DOCKER_HOST", "tcp://"+s.Listener.Addr().String())
		task := types.Task{Image: "x", ImagePullPolicy: "Never"}
		run := func() context.CancelFunc {
			ctx, cancel := context.WithCancel(context.Background())
			New("t", task, log.New(io.Discard, "", 0), types.Spec{}).Run(ctx, io.Discard, io.Discard)
			return cancel
		}
		run()()
		c2 := run()
		time.Sleep(20 * time.Millisecond) // c2 not cancelled: every stop is from run 1
		f.mu.Lock()
		starts := 0
		for _, c := range f.calls {
			if strings.HasSuffix(c, "/start") {
				starts++
			}
			if strings.HasSuffix(c, "/stop") && starts == 2 {
				bad++
			}
		}
		f.mu.Unlock()
		c2()
		time.Sleep(20 * time.Millisecond)
		s.Close()
	}
	if bad > 0 {
		t.Errorf("run 1's stop reached the container after run 2 started it in %d of 50 tries", bad)
	}
}
