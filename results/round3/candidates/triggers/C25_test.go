//dir: internal

package internal

import (
	"encoding/json"
	"testing"

	"github.com/kitproj/kit/internal/types"
)

// The default readiness probe must stay on the first port after the UI reads the graph.
func TestC25ProbePortStableAfterMarshal(t *testing.T) {
	var wf types.Workflow
	if err := json.Unmarshal([]byte(`{"tasks":{"app":{"command":"app","ports":"8080 5005"}}}`), &wf); err != nil {
		t.Fatal(err)
	}
	dag := NewDAG[*TaskNode]("c25")
	node := &TaskNode{Name: "app", Task: wf.Tasks["app"]}
	dag.AddNode("app", node)
	run := func() uint16 {
		task := node.Task
		return task.GetReadinessProbe().TCPSocket.Port
	}
	first := run()
	if _, err := json.Marshal(dag); err != nil {
		t.Fatal(err)
	}
	if second := run(); first != 8080 || second != 8080 {
		t.Fatalf("probe port was %d, then %d after a restart", first, second)
	}
}
