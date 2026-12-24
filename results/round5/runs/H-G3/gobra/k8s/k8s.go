package k8s

// unstructured.NestedMap: returns nil, false, nil if the field is absent.
// @ trusted
// @ ensures found ==> m != nil && acc(m)
// @ ensures !found ==> m == nil
func nestedMap(path string) (m map[string]string, found bool)

// kubernetes.go:188-192
func setSelector(name string) {
	labels, _ := nestedMap("matchLabels")
	labels["kit.kitproj.github.com/name"] = name
}

// Get with a done ctx returns ctx.Err(), which is not NotFound.
// @ trusted
// @ decreases
// @ ensures ctxDone ==> !notFound
func getObj(ctxDone bool) (notFound bool)

// kubernetes.go:242-248. With ctx done the loop must end.
// @ requires ctxDone
// @ decreases
func waitDeleted(ctxDone bool) {
	// @ invariant ctxDone
	// @ decreases
	for {
		if getObj(ctxDone) {
			break
		}
	}
}

// kubernetes.go:242-248 with ctx done: the statement after the loop is not reachable
// @ requires ctxDone
// @ ensures  false
func waitDeletedNeverReturns(ctxDone bool) {
	// @ invariant ctxDone
	for {
		if getObj(ctxDone) {
			break
		}
	}
}
