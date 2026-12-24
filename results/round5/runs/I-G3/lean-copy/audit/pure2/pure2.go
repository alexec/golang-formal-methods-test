// Package pure2 has more extracted parts of kit.
package pure2

type Task struct {
	Type     string
	Ports    []int
	HasProbe bool
}

// GetType is types/task.go:214-223.
//
//lean:ensures result == "Job" || result == "Service"
func GetType(t Task) string {
	if t.Type != "" {
		return t.Type
	}
	if len(t.Ports) > 0 || t.HasProbe {
		return "Service"
	}
	return "Job"
}

// RunningBlocks is TaskNode.blocked for a running task: a running job, in
// either spelling of the doc comment, blocks its children.
//
//lean:ensures typ == "job" ==> result
func RunningBlocks(typ string) bool {
	isJob := typ == "Job"
	return isJob
}

// Failure is probe.go:137-142: a threshold must be reachable (counts start at 1).
//
//lean:ensures result > 0
func Failure(threshold int32) int {
	if threshold == 0 {
		return 20
	}
	return int(threshold)
}

// PeriodSeconds is probe.go:85 for a period given in milliseconds: a positive
// period must not become 0 (0 means the default, 5 s).
//
//lean:requires ms > 0 && ms < 1000000
//lean:ensures result > 0
func PeriodSeconds(ms int) int32 {
	return int32(ms / 1000)
}
