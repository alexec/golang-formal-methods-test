package server

// server.go:78-88: the sends are before the only receiver (line 100), so the
// number of buffered values must never exceed the capacity.
// @ requires nodes >= 0
// @ ensures  buffered == nodes
func preload(nodes int) (buffered int) {
	capacity := 100
	buffered = 0
	// @ invariant 0 <= i && i <= nodes && buffered == i
	// @ invariant capacity == 100
	for i := 0; i < nodes; i++ {
		// stream <- data blocks for ever if the buffer is full
		// @ assert buffered < capacity
		buffered++
	}
	return buffered
}
