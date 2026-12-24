// Package pure has extracted, sequential parts of kit. Each function names
// its source lines. No behaviour is changed on purpose.
package pure

import "strconv"

type Port struct {
	ContainerPort uint16
	HostPort      uint16
}

// PortFromInt is types/ports.go:31-35 after json.Unmarshal into i.
//
//lean:ensures int(result.ContainerPort) == i
func PortFromInt(i int) Port {
	return Port{ContainerPort: uint16(i)}
}

// PrintedPort is the value that run.go:334 prints for a port.
//
//lean:requires p.ContainerPort > 0
//lean:ensures result > 0
func PrintedPort(p Port) uint16 {
	return p.HostPort
}

// ParsePort is types/probe.go:91-94.
//
//lean:ensures !(0 <= decimal(s) && decimal(s) <= 65535) ==> result == 0
func ParsePort(s string) uint16 {
	port, _ := strconv.ParseUint(s, 10, 16)
	return uint16(port)
}

// StalledThenBlocked is TaskNode.markStalled (task_node.go:56-62) followed by
// TaskNode.blocked: a phase that blocks children must still block them.
//
//lean:ensures phase == "starting" ==> result
func StalledThenBlocked(phase string, isJob bool) bool {
	if phase == "starting" || phase == "running" {
		phase = "stalled"
	}
	return Blocked(phase, isJob)
}

// Blocked is verified/phase.Blocked.
//
//lean:ensures !result == (phase == "succeeded" || phase == "skipped" || (!isJob && (phase == "running" || phase == "stalled")))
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

// RemovedFromPending is run.go:302-317 for one node: true if kit no longer
// waits for it. A task that still runs must stay pending.
//
//lean:ensures phase == "running" ==> !result
func RemovedFromPending(phase string, service bool, policy string) bool {
	isComplete := false
	switch phase {
	case "succeeded", "skipped":
		isComplete = true
	case "running", "stalled":
		isComplete = service
	}
	return isComplete && policy != "Always"
}

// ReadyCalls is the counting part of probeLoop (probe.go:19-57): results[i]
// tells if probe i succeeded. It returns how often callback(true) runs. The
// target property: with no callback(false) in between, at most one.
//
//lean:requires success > 0 && failure > 0
//lean:ensures result1 == 0 ==> result0 <= 1
func ReadyCalls(results []bool, success, failure int) (int, int) {
	ready, notReady := 0, 0
	successes, failures := 0, 0
	//lean:invariant 0 <= ready && ready <= iterations() && 0 <= notReady && notReady <= iterations() && 0 <= successes && successes <= iterations() && 0 <= failures && failures <= iterations()
	for _, ok := range results {
		if ok {
			failures = 0
			successes++
		} else {
			successes = 0
			failures++
		}
		if successes == success {
			ready++
		} else if failures == failure {
			notReady++
		}
	}
	return ready, notReady
}

// SetLabel is proc/kubernetes.go:188-192 and 199-203: NestedMap gives a nil
// map when the field is absent, and the code writes to it.
//
//lean:ensures true
func SetLabel(matchLabels map[string]string, name string) string {
	matchLabels["kit.kitproj.github.com/name"] = name
	return matchLabels["kit.kitproj.github.com/name"]
}

// FinalPhase is run.go:477-483 (liveness) then 554-574 for a run that the
// liveness probe stopped: the task must restart if the policy is not Never.
// result0 is the final phase, result1 tells if restart() is called.
//
//lean:ensures probeFailed && policy != "Never" ==> result1
//lean:ensures probeFailed ==> result0 == "failed"
func FinalPhase(probeFailed bool, runErr bool, policy string) (string, bool) {
	cancelled := false
	phase := "running"
	if probeFailed {
		phase = "failed"
		cancelled = true
	}
	if cancelled {
		return "cancelled", false
	}
	if runErr {
		phase = "failed"
		return phase, policy != "Never"
	}
	phase = "succeeded"
	return phase, policy == "Always"
}

// Debounce is run.go:159-185 for two events less than 100 ms apart: each
// event replaces the timer of the one before, and the timer ignores a target.
// result tells if the task runs again.
//
//lean:ensures !firstIsTarget || !secondIsTarget ==> result
func Debounce(firstIsTarget, secondIsTarget bool) bool {
	timer := firstIsTarget
	timer = secondIsTarget
	if timer {
		return false
	}
	return true
}

// LastLine is logWriter.Write (log_writer.go:25-32): the number of bytes that
// stay in the buffer when the process ends must be 0.
//
//lean:ensures result == 0
func LastLine(p []byte) int {
	n := 0
	//lean:invariant 0 <= n && n <= iterations()
	for _, b := range p {
		if b == '\n' {
			n = 0
		} else {
			n++
		}
	}
	return n
}

// ReadyWithoutPorts is run.go:498-504: children start when it returns true.
// A service with a readiness probe must wait for the probe.
//
//lean:ensures hasProbe ==> !result
func ReadyWithoutPorts(hasPorts, hasProbe bool) bool {
	return !hasPorts
}
