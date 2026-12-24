// Package envvar holds verified logic for parsing NAME=value environment variable strings.
package envvar

// IndexEq returns the index of the first '=' in s, or -1 if there is none.
// EnvVar.Unstring splits at this index, so the name never contains '=' and the value may.
//
func IndexEq(s string) int {
	i := 0
	for i < len(s) && s[i] != '=' {
		i++
	}
	if i == len(s) {
		return -1
	}
	return i
}
