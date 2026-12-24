package main

import "sync"

// run.go:238-250 and 402-407: wg.Done runs before the deferred poison pill send.
func main() {
	events := make(chan int)
	drained := make(chan int)
	wg := sync.WaitGroup{}
	wg.Add(1)
	go func() {
		events <- 1
		wg.Done()
	}()
	go func() {
		for {
			select {
			case <-drained:
				return
			case <-events:
			}
		}
	}()
	wg.Wait()
	close(drained)
}
