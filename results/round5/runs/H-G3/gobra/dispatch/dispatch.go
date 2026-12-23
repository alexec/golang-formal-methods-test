package dispatch

// Copy of internal/dispatch.go. The lookup d[task] is done by the caller:
// Gobra does not type-check a comparison with d[task] in a contract when the
// element type is a map. The loop is unchanged.

// @ requires acc(parentGens, 1/2) && acc(seen, 1/2)
// @ ensures  acc(parentGens, _) && acc(seen, _)
// @ ensures  !ok ==> res
// @ ensures  ok && res ==> exists p string :: {p elem domain(parentGens)} p elem domain(parentGens) && parentGens[p] > seen[p]
// @ ensures  ok && !res ==> forall p string :: {p elem domain(parentGens)} p elem domain(parentGens) ==> parentGens[p] <= seen[p]
func fresh(seen map[string]int, ok bool, parentGens map[string]int) (res bool) {
	if !ok {
		return true
	}
	// @ invariant acc(parentGens, 1/2) && acc(seen, 1/2)
	// @ invariant forall p string :: {p elem visited} p elem visited ==> p elem domain(parentGens) && parentGens[p] <= seen[p]
	for parent, gen := range parentGens /*@ with visited @*/ {
		if gen > seen[parent] {
			return true
		}
	}
	return false
}
