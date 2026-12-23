package main

// run.go:152-188: the loop reads watcher.Events but never watcher.Errors.
// The library's reader sends on both unbuffered channels from one goroutine.
func main() {
	events := make(chan int)
	errs := make(chan int)
	go func() {
		errs <- 1   // e.g. inotify queue overflow
		events <- 1 // the next file change
	}()
	<-events
}
