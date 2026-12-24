package probe2

// Copy of internal/probe.go probeLoop, bounded by n rounds. dial and httpGet are
// trusted stubs; open counts connections that were opened and not closed.

type W struct{ open int }

// net.Dial: on success the caller owns an open connection.
// @ trusted
// @ requires acc(w)
// @ ensures  acc(w)
// @ ensures  ok ==> w.open == old(w.open) // control: conn.Close() added
// @ ensures  !ok ==> w.open == old(w.open)
func dial(w *W) (ok bool)

// http.Get with resp.Body.Close
// @ trusted
// @ requires acc(w)
// @ ensures  acc(w) && w.open == old(w.open)
func httpGet(w *W) (ok bool)

// @ requires acc(w) && n >= 0
// @ requires succT > 0 && failT > 0
// @ ensures  acc(w)
// @ ensures  w.open == old(w.open)
func probeLoop(w *W, n int, tcp bool, http bool, succT int, failT int) {
	successes, failures := 0, 0
	// @ invariant acc(w)
	// @ invariant 0 <= i && i <= n
	// @ invariant successes >= 0 && failures >= 0 && (successes == 0 || failures == 0)
	// @ invariant w.open == old(w.open)
	for i := 0; i < n; i++ {
		var ok bool
		if tcp {
			ok = dial(w)
		} else if http {
			ok = httpGet(w)
		} else {
			// probe.go:42: panic(fmt.Errorf("probe not supported")) must be unreachable
			// @ assert false
		}
		if ok {
			failures = 0
			successes++
		} else {
			successes = 0
			failures++
		}
	}
}
