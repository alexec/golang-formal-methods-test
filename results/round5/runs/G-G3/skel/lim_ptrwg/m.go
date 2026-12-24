package lim

import "sync"

func PtrWG() {
	wg := &sync.WaitGroup{}
	wg.Add(1)
	go func() {}()
	wg.Wait()
}

func ValWG() {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {}()
	wg.Wait()
}
