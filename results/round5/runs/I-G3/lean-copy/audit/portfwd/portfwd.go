// Package portfwd models kubernetes.go:344-351: Load, then Store, of
// portForwarding in two goroutines (two informer events for one pod).
package portfwd

func forward(present, active, dead, done chan int) {
	p := <-present
	present <- p
	if p == 0 {
		<-present
		present <- 1
		n := <-active
		active <- n + 1
		// assertion: one forwarder per host port (dead is closed already)
		if n > 0 {
			close(dead)
		}
		m := <-active
		active <- m - 1
		<-present
		present <- 0
	}
	done <- 1
}

//lean:system
func Forward() {
	present := make(chan int, 1)
	present <- 0
	active := make(chan int, 1)
	active <- 0
	dead := make(chan int)
	close(dead)
	done := make(chan int, 2)
	go forward(present, active, dead, done)
	go forward(present, active, dead, done)
	<-done
	<-done
}
