package main

import "sync"

// server.go:166-173 called with "go" at run.go:205: wg.Add runs in the new goroutine.
func main() {
	wg := sync.WaitGroup{}
	ctx := make(chan int)
	go func() {
		wg.Add(1)
		go func() {
			<-ctx
			wg.Done()
		}()
	}()
	close(ctx)
	wg.Wait()
}
