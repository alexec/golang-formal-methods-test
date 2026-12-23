package main

func main() {
	events := make(chan int)
	errs := make(chan int)
	go func() {
		errs <- 1
		events <- 1
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-events:
		case <-errs:
		}
	}
}
