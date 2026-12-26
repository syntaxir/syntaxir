package state

import (
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// FatalOf returns the Fatal that a recovered panic value stands for: a Fatal itself, or the LengthError
// that the value model panics with when an action builds a list longer than the maximum list length,
// which is the LimitLength error (spec/runtime/parsing.md#limits). The length of a text payload is at
// most the input length, which is below the maximum, so a LengthError is always a list. It reports
// false for any other value.
func FatalOf(x any) (Fatal, bool) {
	switch x := x.(type) {
	case Fatal:
		return x, true
	case valueimpl.LengthError:
		return Fatal{Err: &runtime.LimitError{Kind: runtime.LimitLength, Limit: valueimpl.MaxLen, Requested: uint64(x)}}, true
	}
	return Fatal{}, false
}
