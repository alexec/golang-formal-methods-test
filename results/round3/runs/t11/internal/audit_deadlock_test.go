package internal

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Layers of no-op jobs. The main loop is the only reader of events and also
// sends to it (run.go:386), so it blocks for ever if the buffer is full there.
func TestLayeredGraphNoDeadlock(t *testing.T) {
	hung := 0
	const rounds = 15
	for i := range rounds {
		func() {
			t.Chdir(t.TempDir())
			var sb strings.Builder
			sb.WriteString("tasks:\n")
			const width, depth = 20, 4
			var names []string
			for d := range depth {
				for w := range width {
					fmt.Fprintf(&sb, "  t%d-%d: {", d, w)
					if d > 0 {
						var deps []string
						for p := range width {
							deps = append(deps, fmt.Sprintf("t%d-%d", d-1, p))
						}
						fmt.Fprintf(&sb, "dependencies: [%s]", strings.Join(deps, ","))
					}
					sb.WriteString("}\n")
					names = append(names, fmt.Sprintf("t%d-%d", d, w))
				}
			}
			r := start(t, sb.String(), names...)
			if _, ok := r.wait(4 * time.Second); !ok {
				hung++
				r.cancel()
				if _, ok := r.wait(2 * time.Second); !ok && hung == 1 {
					t.Errorf("round %d: hung, and still hung 2s after cancel", i)
				}
			}
		}()
		if hung == 2 {
			break
		}
	}
	if hung > 0 {
		t.Errorf("%d hung rounds", hung)
	}
}
