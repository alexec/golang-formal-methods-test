package envvar

// copy of internal/verified/envvar/envvar.go
// @ ensures -1 <= res && res < len(s)
// @ ensures res >= 0 ==> s[res] == '='
// @ ensures res >= 0 ==> forall k int :: {s[k]} 0 <= k && k < res ==> s[k] != '='
// @ ensures res == -1 ==> forall k int :: {s[k]} 0 <= k && k < len(s) ==> s[k] != '='
// @ decreases
func IndexEq(s string) (res int) {
	i := 0
	// @ invariant 0 <= i && i <= len(s)
	// @ invariant forall k int :: {s[k]} 0 <= k && k < i ==> s[k] != '='
	// @ decreases len(s) - i
	for i < len(s) && s[i] != '=' {
		i++
	}
	if i == len(s) {
		return -1
	}
	return i
}
