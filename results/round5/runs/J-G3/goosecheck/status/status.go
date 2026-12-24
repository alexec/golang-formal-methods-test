// Package status is a port of internal/task_node.go (markStalled, blocked)
// and internal/verified/phase, without the lock and the message.
package status

// Blocked is a copy of internal/verified/phase/phase.go:8.
func Blocked(phase string, isJob bool) bool {
	switch phase {
	case "running", "stalled":
		return isJob
	case "succeeded", "skipped":
		return false
	default:
		return true
	}
}

// MarkStalled ports internal/task_node.go:53-63: the new phase.
func MarkStalled(phase string) string {
	if phase != "starting" && phase != "running" {
		return phase
	}
	return "stalled"
}

// BlockedAfterStall is what a child sees after the stall timer of its parent fired.
func BlockedAfterStall(phase string, isJob bool) bool {
	return Blocked(MarkStalled(phase), isJob)
}
