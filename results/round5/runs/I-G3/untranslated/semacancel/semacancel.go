// Package semacancel models run.go:462-472: a task waits for a semaphore that
// another task holds, and kit is interrupted.
package semacancel

func task(sema, done, failed, finished chan int) {
	select {
	case sema <- 1:
	case <-done:
		close(failed) // phase "failed": "failed to acquire semaphore: context canceled"
	}
	finished <- 1
}

//lean:system
func Wait() {
	sema := make(chan int, 1)
	sema <- 1 // held by the other task
	done := make(chan int)
	failed := make(chan int)
	finished := make(chan int, 1)
	go task(sema, done, failed, finished)
	close(done)
	<-finished
	// assertion: the interrupt did not make the task fail (else a panic)
	select {
	case <-failed:
		close(failed)
	default:
	}
}
