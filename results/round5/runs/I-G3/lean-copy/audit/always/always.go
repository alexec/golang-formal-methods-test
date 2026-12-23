// Package always models run.go:577-580 for a job with restartPolicy Always
// and one child. restart() queues the job (event 1) BEFORE queueChildren
// queues the child (event 2). Phase 1 = succeeded, 2 = waiting.
package always

// rerun is the goroutine of the second run (run.go:397-433). It gets the task
// lock when the first run returned.
func rerun(phase, lock chan int) {
	<-lock
	<-phase
	phase <- 2
}

func firstRun(events, lock chan int) {
	events <- 1
	events <- 2
	lock <- 1
}

//lean:system
func Always() {
	phase := make(chan int, 1)
	phase <- 1
	lock := make(chan int, 1)
	events := make(chan int, 4)
	dead := make(chan int)
	close(dead)
	go firstRun(events, lock)
	<-events
	go rerun(phase, lock)
	<-events
	p := <-phase
	phase <- p
	// assertion: the child event finds its parent succeeded, so it starts
	if p != 1 {
		close(dead)
	}
}
