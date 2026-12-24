package internal

import (
	"maps"
	"testing"

	"pgregory.net/rapid"
)

// TestChecksDispatch: a child event starts a run only if a parent let the child start since its last run.
func TestChecksDispatch(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		d := dispatches{}
		gens := map[string]int{"p": 0, "q": 0, "r": 0}
		news := map[string]bool{"a": true, "b": true} // tasks that must start at the next child event
		for i := rapid.IntRange(1, 20).Draw(t, "steps"); i > 0; i-- {
			if rapid.Bool().Draw(t, "parentEnds") {
				gens[rapid.SampledFrom([]string{"p", "q", "r"}).Draw(t, "parent")]++
				news["a"], news["b"] = true, true
				continue
			}
			task := rapid.SampledFrom([]string{"a", "b"}).Draw(t, "task")
			if got := d.fresh(task, maps.Clone(gens)); got != news[task] {
				t.Fatalf("fresh(%s, %v)=%v want %v", task, gens, got, news[task])
			}
			if news[task] || rapid.Bool().Draw(t, "forced") {
				d.record(task, maps.Clone(gens))
				news[task] = false
			}
		}
	})
}
