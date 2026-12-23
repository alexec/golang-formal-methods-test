//dir: internal/proc

package proc

import (
	"bytes"
	"context"
	"io"
	"log"
	"strings"
	"testing"

	"github.com/kitproj/kit/internal/types"
)

// The output of work that a script put in the background belongs to the task.
func TestC36BackgroundOutputAfterScriptExit(t *testing.T) {
	grace := int32(1)
	spec := types.Spec{TerminationGracePeriodSeconds: &grace}
	task := types.Task{Sh: "(sleep 2; echo late) & echo early"}
	out := &bytes.Buffer{}
	err := New("c36", task, log.New(io.Discard, "", 0), spec).Run(context.Background(), out, out)
	if err != nil {
		t.Fatalf("task failed: %v (output %q)", err, out.String())
	}
	if !strings.Contains(out.String(), "late") {
		t.Fatalf("output lost: %q", out.String())
	}
}
