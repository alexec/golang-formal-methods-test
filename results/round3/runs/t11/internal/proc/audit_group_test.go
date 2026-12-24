package proc

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// Is a TERM-ignoring group member really killed after the grace period?
func TestHostGroupKilledAfterGrace(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	p := New("a", types.Task{Sh: `sh -c 'trap "" TERM; echo $$ > pid; while :; do echo x >> beat; sleep 0.1; done' >/dev/null 2>&1 & wait`}, quiet, grace(1))
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx, io.Discard, io.Discard) }()
	time.Sleep(500 * time.Millisecond)
	cancel()
	<-done
	b, _ := os.ReadFile("pid")
	size := func() int64 { s, _ := os.Stat("beat"); return s.Size() }
	a := size()
	time.Sleep(600 * time.Millisecond)
	a2 := size()
	time.Sleep(1200 * time.Millisecond)
	c := size()
	time.Sleep(500 * time.Millisecond)
	st, _ := os.ReadFile(fmt.Sprintf("/proc/%s/stat", strings.TrimSpace(string(b))))
	t.Logf("beat at Run return %d, +0.6s %d, +1.8s %d, +2.3s %d; stat %.40s", a, a2, c, size(), st)
	if a2 == a {
		t.Error("member did not survive Run")
	}
	if size() != c {
		t.Error("member survived the grace period")
	}
}
