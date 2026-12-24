package skip

// task.go:172-202 Skip. Times are ints. srcTime[i] is ModTime of the i-th watched
// path; newest[i] is the newest ModTime of a file in or under that path
// (run.go:127-142 watches a directory recursively). For a file they are equal.
// tgtOK[i]/tgtTime[i] are os.Stat of the targets.

// @ requires forall i int :: {&srcTime[i]} 0 <= i && i < len(srcTime) ==> acc(&srcTime[i], 1/2)
// @ requires forall i int :: {&tgtTime[i]} 0 <= i && i < len(tgtTime) ==> acc(&tgtTime[i], 1/2)
// @ requires forall i int :: {&tgtOK[i]} 0 <= i && i < len(tgtOK) ==> acc(&tgtOK[i], 1/2)
// @ requires len(tgtOK) == len(tgtTime)
// @ requires forall i int :: {&srcTime[i]} 0 <= i && i < len(srcTime) ==> srcTime[i] >= 0
// @ ensures  forall i int :: {&srcTime[i]} 0 <= i && i < len(srcTime) ==> acc(&srcTime[i], 1/2)
// @ ensures  forall i int :: {&tgtTime[i]} 0 <= i && i < len(tgtTime) ==> acc(&tgtTime[i], 1/2)
// @ ensures  forall i int :: {&tgtOK[i]} 0 <= i && i < len(tgtOK) ==> acc(&tgtOK[i], 1/2)
// @ ensures  res ==> len(tgtTime) > 0
// @ ensures  res ==> forall i int :: {&tgtOK[i]} 0 <= i && i < len(tgtOK) ==> tgtOK[i]
// @ ensures  res ==> forall i, j int :: {&srcTime[i], &tgtTime[j]} 0 <= i && i < len(srcTime) && 0 <= j && j < len(tgtTime) ==> srcTime[i] < tgtTime[j]
func Skip(srcTime []int, tgtOK []bool, tgtTime []int, now int) (res bool) {
	if len(tgtTime) == 0 {
		return false
	}
	youngest := 0
	// @ invariant 0 <= i && i <= len(srcTime)
	// @ invariant forall k int :: {&srcTime[k]} 0 <= k && k < len(srcTime) ==> acc(&srcTime[k], 1/2)
	// @ invariant forall k int :: {&srcTime[k]} 0 <= k && k < i ==> srcTime[k] <= youngest
	for i := 0; i < len(srcTime); i++ {
		if srcTime[i] > youngest {
			youngest = srcTime[i]
		}
	}
	oldest := now
	// @ invariant 0 <= i && i <= len(tgtTime) && len(tgtOK) == len(tgtTime)
	// @ invariant forall k int :: {&tgtTime[k]} 0 <= k && k < len(tgtTime) ==> acc(&tgtTime[k], 1/2)
	// @ invariant forall k int :: {&tgtOK[k]} 0 <= k && k < len(tgtOK) ==> acc(&tgtOK[k], 1/2)
	// @ invariant forall k int :: {&tgtTime[k]} 0 <= k && k < i ==> oldest <= tgtTime[k]
	// @ invariant forall k int :: {&tgtOK[k]} 0 <= k && k < i ==> tgtOK[k]
	for i := 0; i < len(tgtTime); i++ {
		if !tgtOK[i] {
			return false
		}
		if tgtTime[i] < oldest {
			oldest = tgtTime[i]
		}
	}
	return oldest > youngest
}

// One watched directory, one target. A write to a file in the directory
// changes newest and does not change the ModTime of the directory.
// @ requires 0 <= dirTime && dirTime <= newest && tgt <= now
// @ ensures  res ==> newest < tgt
func skipOneDir(dirTime int, newest int, tgt int, now int) (res bool) {
	youngest := 0
	if dirTime > youngest {
		youngest = dirTime
	}
	oldest := now
	if tgt < oldest {
		oldest = tgt
	}
	return oldest > youngest
}
