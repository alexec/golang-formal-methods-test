package types

import (
	"errors"
	"time"
)

// The files of the model.
type zzTime int

func (t zzTime) After(u zzTime) bool  { return t > u }
func (t zzTime) Before(u zzTime) bool { return t < u }

type zzInfo struct{ t int }

func (i zzInfo) ModTime() zzTime { return zzTime(i.t) }

func zzNow() zzTime { return zzTime(1000) }

// zzStat: the file "t<n>" or "d/t<n>" has the time n; other files do not exist.
func zzStat(p string) (zzInfo, error) {
	switch p {
	case "t1", "d/t1":
		return zzInfo{t: 1}, nil
	case "t2":
		return zzInfo{t: 2}, nil
	case "t3", "d/t3":
		return zzInfo{t: 3}, nil
	case "t4":
		return zzInfo{t: 4}, nil
	}
	return zzInfo{}, errors.New("no file")
}

func zzOpen(p string) (string, error) {
	switch p {
	case "e1", "d/e1":
		return "# c\nA=1\n\n  B=x=y  \n#D=2\n", nil
	case "e2", "d/e2":
		return "A=2", nil
	}
	return "", errors.New("no file")
}

func catS(a []string, b ...string) []string {
	var r []string
	r = append(r, a...)
	r = append(r, b...)
	return r
}

type zzDuration struct{ Duration time.Duration }

func has(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

func same(a []string, b ...string) bool {
	if len(a) != len(b) {
		return false
	}
	for i, x := range a {
		if x != b[i] {
			return false
		}
	}
	return true
}
