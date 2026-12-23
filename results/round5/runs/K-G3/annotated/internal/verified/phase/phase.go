// Package phase holds verified task-phase logic.
package phase

// Blocked reports whether a task in the given phase blocks the tasks that depend on it.
// A running or stalled task blocks only if it is a job (a service is "up" while running).
// Finished phases never block; every other phase (pending, waiting, starting, failed, ...) does.
//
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
