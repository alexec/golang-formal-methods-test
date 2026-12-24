package lim

import "context"

func RunLike(ctx context.Context, n int, names []string) error {
	events := make(chan any, n*2)
	go func() { events <- 1 }()
	for {
		select {
		case <-ctx.Done():
			return nil
		case event := <-events:
			_ = event
		}
	}
}
