package main

// server.go:78-107: the handler fills its own buffered channel before anyone reads it.
// The constant 100 is scaled to 2, nodes to 3.
func main() {
	stream := make(chan int, 3)
	for i := 0; i < 3; i++ {
		stream <- i
	}
	for i := 0; i < 3; i++ {
		<-stream
	}
}
