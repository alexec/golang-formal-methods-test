package main

// run.go:477-483, 510-518, 554-559. ctx is a channel closed by the liveness callback.
// The main loop waits for the restart event of a service with policy Always.
func main() {
	restart := make(chan int)
	ctx := make(chan int)
	timer := make(chan int, 1)
	go func() {
		close(ctx) // liveness callback: cancel()
	}()
	go func() {
		timer <- 1 // the 3 s backoff
	}()
	go func() {
		select {
		case <-ctx: // "cancelled": return, no restart
			return
		case <-timer:
			restart <- 1
		}
	}()
	<-restart
}
