package c

import "sync"

// The ctx.Done branch of RunSubgraph (run.go:232-279) with two live task goroutines
// (run.go:397-582). The main loop before it is left out: Gomela bounds "for {}" loops
// and then reports a false deadlock (see skel/copy_run_ok).
func Shutdown() {
	events := make(chan int, 1)
	status := make(chan int, 1)
	drained := make(chan int)
	wg := sync.WaitGroup{}
	var node sync.Mutex
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			node.Lock()
			status <- 1
			events <- 1
			node.Unlock()
			wg.Done()
			events <- 1 // deferred poison pill, run.go:405
		}()
	}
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
}
