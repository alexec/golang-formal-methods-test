package util

// zzMap is a sync.Map from a string to a mutex or a semaphore with v seats. Each new
// one is the number 1000*v+n with a new n.
type zzMap struct {
	K []string
	V []int
	n int
}

func (m *zzMap) Load(k string) (int, bool) {
	for i, x := range m.K {
		if x == k {
			return m.V[i], true
		}
	}
	return 0, false
}

func (m *zzMap) Store(k string, v int) {
	for i, x := range m.K {
		if x == k {
			m.V[i] = v
			return
		}
	}
	m.K = append(m.K, k)
	m.V = append(m.V, v)
}

func (m *zzMap) LoadOrStore(k string, v int) (int, bool) {
	for i, x := range m.K {
		if x == k {
			return m.V[i], true
		}
	}
	m.n++
	m.K = append(m.K, k)
	m.V = append(m.V, 1000*v+m.n)
	return 1000*v + m.n, false
}

// One mutex for each key.
//
//lean:ensures result
func C_Mutex() bool {
	m := &zzMap{}
	a := GetMutex(m, "a")
	b := GetMutex(m, "b")
	c := GetMutex(m, "a")
	return a == c && a != b
}

// One semaphore for each key, with the seats of the workflow, or the CPUs.
//
//lean:ensures result
func C_Semaphore() bool {
	s := NewSemaphores(map[string]int{"a": 1, "b": 3})
	a := s.Get("a")
	b := s.Get("b")
	c := s.Get("a")
	d := s.Get("d")
	return a == c && a/1000 == 1 && b/1000 == 3 && d/1000 == 8
}
