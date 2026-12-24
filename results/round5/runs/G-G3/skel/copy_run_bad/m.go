package c

import "sync"

// Annotated copy of the concurrency skeleton of RunSubgraph (run.go:92-588), reduced:
// 2 tasks started up front (the start is not driven by events), drained hoisted out of the loop
// (Gomela rejects channels made in a loop), ctx is a channel, one status + one event per phase change.
func RunSubgraph() {
	events := make(chan int, 2)
	status := make(chan int, 1)
	drained := make(chan int)
	ctx := make(chan int)
	wg := sync.WaitGroup{}
	var node sync.Mutex
	wg.Add(2)
	go func() { // signal or cancel()
		close(ctx)
	}()
	for i := 0; i < 2; i++ {
		go func() { // run.go:397-582
			node.Lock()
			status <- 1
			events <- 1
			node.Unlock()
			wg.Done()
			events <- 1 // deferred poison pill, run.go:405
		}()
	}
	for {
		select {
		case <-events:
		case <-status:
		case <-ctx:
			go func() {
				for {
					select {
					case <-drained:
						return
					case <-events:
					case <-status:
					}
				}
			}()
			wg.Wait()
			close(drained)
			return
		}
	}
}
