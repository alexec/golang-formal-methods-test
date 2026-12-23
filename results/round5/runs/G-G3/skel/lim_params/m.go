package lim

import (
	"fmt"
	"net/http"
)

func Start(nodes map[string]int) {
	mux := http.NewServeMux()
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		stream := make(chan []byte, 100)
		for range nodes {
			stream <- nil
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case d := <-stream:
				fmt.Fprint(w, d)
			}
		}
	})
}
