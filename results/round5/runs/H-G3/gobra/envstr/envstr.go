package envstr

// @ trusted
// @ ensures -1 <= res && res < len(s)
// @ ensures res >= 0 ==> s[res] == '='
func IndexEq(s string) (res int)

type EnvVar struct {
	Name  string
	Value string
}

// env_var.go:20-28; the error is a bool
// @ requires acc(v)
// @ ensures  acc(v)
// @ ensures  ok ==> len(v.Name) + 1 + len(v.Value) == len(s)
// @ ensures  !ok ==> v.Name == old(v.Name) && v.Value == old(v.Value)
func (v *EnvVar) Unstring(s string) (ok bool) {
	i := IndexEq(s)
	if i < 0 {
		return false
	}
	v.Name = s[:i]
	v.Value = s[i+1:]
	return true
}
