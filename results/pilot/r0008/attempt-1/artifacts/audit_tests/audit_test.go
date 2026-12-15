package audit_tests

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kitproj/kit/internal"
	"github.com/kitproj/kit/internal/types"
)

func TestPortNumericRangeObserved(t *testing.T) {
	for _, input := range []string{`70000`, `-1`, `null`} {
		var p types.Ports
		err := json.Unmarshal([]byte(input), &p)
		if err != nil {
			t.Logf("input=%s rejected: %v", input, err)
			continue
		}
		t.Logf("input=%s accepted: len=%d value=%#v host=%d", input, len(p), p, p[0].GetHostPort())
	}
}

func TestPortUnmarshalAppendsObserved(t *testing.T) {
	var p types.Ports
	if err := json.Unmarshal([]byte(`[`+`"80"`+`]`), &p); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`[`+`"443"`+`]`), &p); err != nil {
		t.Fatal(err)
	}
	t.Logf("after two unmarshals: %#v", p)
}

func TestEmptyPortsServiceDoesNotReleaseChildObserved(t *testing.T) {
	dir := t.TempDir()
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	oldPWD := os.Getenv("PWD")
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Setenv("PWD", dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(oldDir); _ = os.Setenv("PWD", oldPWD) }()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc":   {Type: types.TaskTypeService, Ports: types.Ports{}, Command: types.Strings{"sleep", "1"}},
		"child": {Command: types.Strings{"true"}, Dependencies: types.Strings{"svc"}},
	}}
	err = internal.RunSubgraph(ctx, cancel, 0, false, log.New(os.Stderr, "", 0), wf, []string{"child"}, nil)
	// Cancellation kills the intentionally long-running service; the useful
	// observation is that the dependent child remains pending.
	t.Logf("RunSubgraph result after timeout: %v", err)
	_, statErr := os.Stat(filepath.Join(dir, "logs", "child.log"))
	t.Logf("child log after 200ms timeout: statErr=%v (nil means child ran)", statErr)
}
