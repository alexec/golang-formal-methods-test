// Package fmt is a stand-in for the parts of fmt that kept functions use.
package fmt

type formatted struct{ s string }

func (e *formatted) Error() string { return e.s }

// Errorf gives an error that is not nil. Its text is not modelled.
func Errorf(format string, a ...any) error { return &formatted{s: format} }

// Unspecified stands for the text of a value that is not a string.
func Unspecified() string { return "?" }
