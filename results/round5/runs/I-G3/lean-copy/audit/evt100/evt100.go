// Package evt100 models /events (server.go:78-107): the handler fills the
// stream before anything reads it. Capacity 100 is scaled to 2.
package evt100

const (
	capacity = 2
	nodes    = 3
)

//lean:system
func Events() {
	stream := make(chan int, capacity)
	for i := 0; i < nodes; i++ {
		stream <- i
	}
	for i := 0; i < nodes; i++ {
		<-stream
	}
}
