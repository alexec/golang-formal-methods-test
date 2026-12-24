package internal

import (
	"bytes"
	"context"
	"log"
	"os"
	"testing"
	"time"

	"github.com/kitproj/kit/annotated/internal/types"
	"sigs.k8s.io/yaml"
)

// a file write reaches a job between the ctx.Err() check and "waiting"
func TestAuditSemaphoreWindow(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("f", []byte("1"), 0644)
	wf := &types.Workflow{}
	yaml.Unmarshal([]byte(`{semaphores: {m: 1}, tasks: {a: {sh: "true", watch: [f], semaphore: m}}}`), wf)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(100*time.Millisecond, func() { os.WriteFile("f", []byte("2"), 0644) })
	var out bytes.Buffer
	if err := RunSubgraph(ctx, cancel, 0, false, log.New(&out, "", log.Lmicroseconds), wf, []string{"a"}, nil); err != nil {
		t.Errorf("a cancelled, superseded run made kit exit: %v\n%s", err, out.String())
	}
}
