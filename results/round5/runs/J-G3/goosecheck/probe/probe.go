// Package probe is a port of pure decisions in internal/ for Goose.
package probe

// Step ports internal/probe.go:45-57. result: 0 no callback, 1 callback(true), 2 callback(false).
func Step(successes, failures uint64, ok bool, successThreshold, failureThreshold uint64) (uint64, uint64, uint64) {
	if ok {
		failures = 0
		successes++
	} else {
		successes = 0
		failures++
	}
	if successes == successThreshold {
		return successes, failures, 1
	} else if failures == failureThreshold {
		return successes, failures, 2
	}
	return successes, failures, 0
}

// Blip is three polls of a ready service, the second of which fails.
// It counts callback(true): each one runs queueChildren.
func Blip(successThreshold, failureThreshold uint64) uint64 {
	n := uint64(0)
	s, f, r := Step(0, 0, true, successThreshold, failureThreshold)
	if r == 1 {
		n++
	}
	s, f, r = Step(s, f, false, successThreshold, failureThreshold)
	if r == 1 {
		n++
	}
	_, _, r = Step(s, f, true, successThreshold, failureThreshold)
	if r == 1 {
		n++
	}
	return n
}

// PortOfInt ports the conversion at internal/types/ports.go:33.
func PortOfInt(i int) uint16 { return uint16(i) }

// Debounce ports internal/run.go:161-170 for two writes less than 100ms
// apart: the second replaces the timer of the first, then the timer that is
// left applies the IsTarget filter. The result is "a re-run is queued".
func Debounce(firstIsTarget, secondIsTarget bool) bool {
	pending := false
	isTarget := false
	pending = true
	isTarget = firstIsTarget
	pending = true
	isTarget = secondIsTarget
	if pending && !isTarget {
		return true
	}
	return false
}
