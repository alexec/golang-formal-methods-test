package internal

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func TestAuditJobIsNotRunTwiceByMultipleParentCompletions(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)

	wf := &types.Workflow{Tasks: types.Tasks{
		"fast": {Targets: types.Strings{"fast.done"}},
		"slow": {Targets: types.Strings{"slow.done"}},
		"job": {
			Command:      types.Strings{"sh", "-c"},
			Args:         types.Strings{"echo run >> " + filepath.Join(dir, "job.count")},
			Dependencies: types.Strings{"fast", "slow"},
		},
	}}
	if err := os.WriteFile(filepath.Join(dir, "fast.done"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "slow.done"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"job"}, nil); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "job.count"))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) == 0 {
		t.Fatal("job produced no marker")
	}
	lines := 0
	for _, c := range string(b) {
		if c == '\n' {
			lines++
		}
	}
	if lines != 1 {
		t.Fatalf("job ran %d times; output=%q", lines, b)
	}
}

func TestAuditDisabledUIDoesNotBackpressureStatusDelivery(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)

	tasks := make(types.Tasks, 40)
	names := make([]string, 0, len(tasks))
	for i := 0; i < 40; i++ {
		name := "job" + strconv.Itoa(i)
		tasks[name] = types.Task{}
		names = append(names, name)
	}
	wf := &types.Workflow{Tasks: tasks}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, names, nil)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(500 * time.Millisecond):
		cancel()
		<-done
		t.Fatal("scheduler did not complete with UI disabled")
	}
}

