package util

import "testing"

func TestMutexIsExclusiveWhenSemaphoreHasSameName(t *testing.T) {
	s := NewSemaphores(map[string]int{"db": 2})
	s.Get("db")
	m := s.GetMutex("db")
	if m.TryAcquire(1) && m.TryAcquire(1) {
		t.Error("mutex db held twice")
	}
	s = NewSemaphores(map[string]int{"db": 2})
	s.GetMutex("db")
	g := s.Get("db")
	if !(g.TryAcquire(1) && g.TryAcquire(1)) {
		t.Error("semaphore db with 2 seats has only 1")
	}
}
