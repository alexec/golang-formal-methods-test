package internal

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/kitproj/kit/internal/types"
	"pgregory.net/rapid"
)

// TestChecksTitle: the terminal title tells the state of the workflow, and cannot carry control characters.
func TestChecksTitle(t *testing.T) {
	oldW, oldT := terminalWriter, isTerminalWriter
	defer func() { terminalWriter, isTerminalWriter = oldW, oldT }()
	phases := []string{"pending", "waiting", "starting", "running", "stalled", "succeeded", "failed", "skipped", "cancelled"}
	rapid.Check(t, func(t *rapid.T) {
		nodes := map[string]*TaskNode{}
		ps := phases
		if rapid.Bool().Draw(t, "good") {
			ps = []string{"succeeded", "skipped", "running", "stalled"}
		}
		var failed []string
		done, up := 0, 0
		n := rapid.IntRange(1, 4).Draw(t, "n")
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("task%d", i)
			p := rapid.SampledFrom(ps).Draw(t, "phase")
			typ := rapid.SampledFrom([]types.TaskType{types.TaskTypeJob, types.TaskTypeService}).Draw(t, "type")
			nodes[name] = &TaskNode{Name: name, Phase: p, Task: types.Task{Type: typ}}
			switch {
			case p == "failed":
				failed = append(failed, name)
			case p == "succeeded" || p == "skipped":
				done++
			case (p == "running" || p == "stalled") && typ == types.TaskTypeService:
				done++
				up++
			}
		}
		title := workflowTitle("wf", nodes)
		want := fmt.Sprintf("starting (%d/%d)", done, n)
		switch {
		case len(failed) == 1:
			want = "failed (" + failed[0] + ")"
		case len(failed) > 1:
			want = fmt.Sprintf("failed (%d)", len(failed))
		case done == n && up > 0:
			want = "ready"
		case done == n:
			want = "done"
		}
		if !strings.Contains(title, "wf") || !strings.Contains(title, want) {
			t.Fatalf("title %q want %q", title, want)
		}
		var b bytes.Buffer
		terminalWriter = &b
		isTerminalWriter = func(io.Writer) bool { return true }
		raw := rapid.StringOf(rapid.SampledFrom([]rune("ab\a\x1b\r\n"))).Draw(t, "raw")
		setTerminalTitle(raw)
		body := strings.TrimSuffix(strings.TrimPrefix(b.String(), "\x1b]0;"), "\x1b\\")
		if len(body)+6 != b.Len() || strings.ContainsAny(body, "\a\x1b\r\n") || strings.Count(body, "a") != strings.Count(raw, "a") {
			t.Fatalf("title sequence %q for %q", b.String(), raw)
		}
		b.Reset()
		isTerminalWriter = func(io.Writer) bool { return false }
		setTerminalTitle("x")
		ringTerminalBell()
		if b.Len() > 0 {
			t.Fatalf("control output without a terminal: %q", b.String())
		}
	})
}
