// Package lateprobe models run.go:485-496 with probe.go:20-59: a readiness
// probe that is in progress (net.Dial or http.Get) when the run ends still
// calls its callback. Phases: 1 starting, 2 running, 3 cancelled.
package lateprobe

// probe is past the check of ctx.Done at probe.go:22. net.Dial succeeds, and
// probeLoop does not look at ctx again before the callback.
func probe(phase, probeEnd chan int) {
	<-phase
	phase <- 2
	probeEnd <- 1
}

//lean:system
func Late() {
	phase := make(chan int, 1)
	phase <- 1
	ctxDone := make(chan int)
	probeEnd := make(chan int, 1)
	go probe(phase, probeEnd)
	close(ctxDone)
	<-phase
	phase <- 3
	<-probeEnd
	p := <-phase
	// assertion: the last phase is cancelled (else a double close panics)
	if p != 3 {
		close(ctxDone)
	}
}
