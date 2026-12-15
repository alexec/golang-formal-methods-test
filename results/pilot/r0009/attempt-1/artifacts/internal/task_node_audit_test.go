package internal

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func TestAuditStallTimerCannotReplaceCompletedStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		node := &TaskNode{Phase: "running"}
		fired := make(chan struct{})
		time.AfterFunc(time.Second, func() {
			node.markStalled(time.Second)
			close(fired)
		})
		node.setStatus("succeeded", "")
		<-fired
		if got := node.getPhase(); got != "succeeded" {
			t.Fatalf("completed node was changed to %q", got)
		}
	})
}

func TestAuditDispatchDuplicateParentEventsAreSuppressedForSameGeneration(t *testing.T) {
	d := dispatches{}
	d.record("child", map[string]int{"a": 1, "b": 1})
	if d.fresh("child", map[string]int{"a": 1, "b": 1}) {
		t.Fatal("same parent generations were treated as a fresh run")
	}
}

func TestAuditServiceCompletionCanRerunDependentJob(t *testing.T) {
	workDir := t.TempDir()
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldDir)

	countFile := filepath.Join(workDir, "count")
	wf := &types.Workflow{Tasks: types.Tasks{
		"service": {Type: types.TaskTypeService, RestartPolicy: "Never", Sh: "sleep 1"},
		"child":   {Type: types.TaskTypeJob, Dependencies: types.Strings{"service"}, Sh: "printf x >> '" + countFile + "'"},
		"hold":    {Type: types.TaskTypeJob, Sh: "sleep 2"},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err = RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"child", "hold"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(data); got != 1 {
		t.Fatalf("dependent job ran %d times; count contents %q", got, data)
	}
}
