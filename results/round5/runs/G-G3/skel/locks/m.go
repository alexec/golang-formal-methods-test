package main

import "sync"

// run.go:397-472: two tasks, node.mu, then the shared task mutex, then a 1-seat semaphore;
// each reports to the main loop while it holds them.
func main() {
	var shared sync.Mutex
	sema := make(chan int, 1)
	events := make(chan int, 1)
	go func() {
		var node sync.Mutex
		node.Lock()
		shared.Lock()
		sema <- 1
		events <- 1
		<-sema
		shared.Unlock()
		node.Unlock()
		events <- 1
	}()
	go func() {
		var node sync.Mutex
		node.Lock()
		shared.Lock()
		sema <- 1
		events <- 1
		<-sema
		shared.Unlock()
		node.Unlock()
		events <- 1
	}()
	for i := 0; i < 4; i++ {
		<-events
	}
}
