// Package sched models the diamond A, B -> C of run.go:346-392 and 435-444,
// 561-580. A and B are jobs. Phase 0 = running, 1 = succeeded. A variable with
// a lock is a channel of capacity 1 that holds its value: this version of
// go2lean has no shared memory in a system.
package sched

// parent is run.go:561-580 of A and B: set the phase, run the hook, nextGen,
// queue the child.
func parent(phase, gen, events chan int) {
	<-phase
	phase <- 1
	// the onSuccess hook runs here
	g := <-gen
	gen <- g + 1
	events <- 1
}

// fixed sets the phase and the gen in one step.
func fixed(phase, gen, events chan int) {
	g := <-gen
	<-phase
	phase <- 1
	gen <- g + 1
	events <- 1
}

// child is the main loop for C: it reads both phases, then both gens, and
// starts C if the event is fresh. A second start is a panic: it closes a
// channel two times.
func child(phaseA, phaseB, genA, genB, events, started, finished chan int) {
	runs, seenA, seenB := 0, 0, 0
	for i := 0; i < 2; i++ {
		<-events
		pa := <-phaseA
		phaseA <- pa
		pb := <-phaseB
		phaseB <- pb
		if pa == 1 && pb == 1 {
			ga := <-genA
			genA <- ga
			gb := <-genB
			genB <- gb
			if runs == 0 || ga > seenA || gb > seenB {
				seenA = ga
				seenB = gb
				runs++
				close(started)
			}
		}
	}
	finished <- 1
}

//lean:system
func Diamond() {
	phaseA := make(chan int, 1)
	phaseB := make(chan int, 1)
	genA := make(chan int, 1)
	genB := make(chan int, 1)
	phaseA <- 0
	phaseB <- 0
	genA <- 0
	genB <- 0
	events := make(chan int, 2)
	started := make(chan int)
	go parent(phaseA, genA, events)
	go parent(phaseB, genB, events)
	finished := make(chan int, 1)
	go child(phaseA, phaseB, genA, genB, events, started, finished)
	<-finished
}

//lean:system
func DiamondFixed() {
	phaseA := make(chan int, 1)
	phaseB := make(chan int, 1)
	genA := make(chan int, 1)
	genB := make(chan int, 1)
	phaseA <- 0
	phaseB <- 0
	genA <- 0
	genB <- 0
	events := make(chan int, 2)
	started := make(chan int)
	go fixed(phaseA, genA, events)
	go fixed(phaseB, genB, events)
	finished := make(chan int, 1)
	go child(phaseA, phaseB, genA, genB, events, started, finished)
	<-finished
}
