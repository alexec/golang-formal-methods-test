package internal

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Fan-out of n children from one root; on a hang, print the main loop's stack.
func TestFanOutDeadlockStack(t *testing.T) {
	for _, n := range []int{3, 5, 10, 40} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			for round := range 25 {
				t.Chdir(t.TempDir())
				var sb strings.Builder
				sb.WriteString("tasks:\n  root: {}\n")
				var names []string
				for i := range n {
					fmt.Fprintf(&sb, "  c%d: {dependencies: root}\n", i)
					names = append(names, fmt.Sprintf("c%d", i))
				}
				r := start(t, sb.String(), names...)
				if _, ok := r.wait(2 * time.Second); ok {
					continue
				}
				r.cancel()
				_, ok := r.wait(2 * time.Second)
				buf := make([]byte, 1<<22)
				buf = buf[:runtime.Stack(buf, true)]
				senders := 0
				main := ""
				for _, g := range strings.Split(string(buf), "\n\n") {
					if strings.Contains(g, "internal.RunSubgraph.func7") && strings.Contains(g, "[chan send") {
						senders++
					}
					if strings.Contains(g, "internal.RunSubgraph(") && !strings.Contains(g, "RunSubgraph.func") {
						main = g
					}
				}
				t.Fatalf("round %d: hung; stopped after cancel: %v; %d task goroutines blocked in send\nmain loop:\n%.900s", round, ok, senders, main)
			}
		})
	}
}
