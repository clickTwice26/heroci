package errcode

import (
	"errors"
	"fmt"
	"slices"
)

// Code identifies one kind of user-facing error, for example "HERO-E1003".
type Code string

// Info documents a code.
type Info struct {
	Code  Code   `json:"code"`
	Title string `json:"title"` // short, one line
	Help  string `json:"help"`  // how to fix it
}

// DocsURL is where the documentation page of a code lives.
func DocsURL(c Code) string {
	return "https://heroci.dev/docs/errors/" + string(c)
}

// Lookup returns the documentation of a code.
func Lookup(c Code) (Info, bool) {
	i := slices.IndexFunc(table, func(info Info) bool { return info.Code == c })
	if i < 0 {
		return Info{}, false
	}
	return table[i], true
}

// All returns the documentation of every code, sorted by code.
func All() []Info {
	return slices.Clone(table)
}

// Error is an error with a stable code.
type Error struct {
	Code    Code
	Message string
	Err     error // optional underlying cause
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Message
	}
	return e.Message + ": " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// New returns an error with a code and a formatted message.
func New(c Code, format string, args ...any) *Error {
	return &Error{Code: c, Message: fmt.Sprintf(format, args...)}
}

// Wrap returns an error with a code, a formatted message and a cause.
func Wrap(c Code, err error, format string, args ...any) *Error {
	return &Error{Code: c, Message: fmt.Sprintf(format, args...), Err: err}
}

// Of returns the code of the first coded error in err's chain.
func Of(err error) (Code, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Code, true
	}
	return "", false
}
