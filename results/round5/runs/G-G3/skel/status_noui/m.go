package main

// run.go:195-202 with a UI: a task sends status, then the event; the server and
// the main loop read them. Checks that the two channels do not block each other.
func main() {
	status := make(chan int, 1)
	events := make(chan int, 1)
	go func() {
		for i := 0; i < 3; i++ {
			status <- 1
			events <- 1
		}
		close(status)
	}()
	go func() {
		for range status {
		}
	}()
	for i := 0; i < 3; i++ {
		<-events
	}
}
