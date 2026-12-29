package runtime

import (
	"errors"
	"fmt"
	"math"

	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// Unlimited is the value of a limit that disables it. Every field of Limits is a uint64 and
// takes it, so one constant serves them all.
const Unlimited = math.MaxUint64

// Limits bounds one parse invocation. A zero limit selects the default of that limit, and
// Unlimited disables it, except Input, which no value disables.
//
// Compute bounds the compute units of the parse, which count its logical events in one counter:
// rule calls, the input that terminals advance over, and the values built or compared in proportion
// to their size (spec/runtime/parsing.md, Compute Units), so a bound on it bounds scanning,
// recursion and value building alike. The count is the same on every backend. The default grows
// with the length of the input.
//
// Memory bounds the bytes of storage the parser holds for the parse, counted when the parser
// takes it into use and returned when it lets it go at a point it controls (a stream's commit, a
// Document's history reset). Storage dropped by backtracking is not returned. The default is
// Unlimited. The count is checked with the compute polls, so a parse can pass the limit by what it
// allocates between two polls before it fails with a LimitError of kind LimitMemory. A
// Document's count starts at the bytes it retains from earlier parses. What is counted depends on
// the parser and its version.
//
// Input bounds the length of the input in the position unit of the parse. No input of any parse
// is longer than 2^31−1 units, so that every position fits an int32: zero, Unlimited and any
// larger value select that maximum, which is the default. A parse of an input that is longer
// fails before any work, with a LimitError of kind LimitInput; a stream fails when the parser
// reaches a unit beyond the limit.
//
// Depth bounds the nesting of recursive rule calls: the entries of rules on a cycle of calls and
// the operands of Operators Rules that nest like them. Zero selects the default of the parser
// (of the backend that runs the parse, or the default a generated parser was generated with).
// Unlimited disables it only where the call stack is on the heap, the engine's iterative bytecode
// VM; elsewhere it is an option error, because the goroutine stack would overflow first. A finite
// Depth above the largest int counts as the largest int. A deeper parse fails with a LimitError
// of kind LimitDepth.
type Limits struct {
	Compute uint64
	Memory  uint64
	Input   uint64
	Depth   uint64
}

// ErrLimit is matched by errors.Is for any LimitError.
var ErrLimit = errors.New("parse limit exceeded")

// LimitKind identifies the limit that was exhausted.
type LimitKind uint8

const (
	// LimitCompute is the kind of an exhausted Compute limit.
	LimitCompute LimitKind = iota
	// LimitInput is the kind of an input longer than the Input limit.
	LimitInput
	// LimitDepth is the kind of a parse that nests recursive rule calls deeper than the Depth
	// limit.
	LimitDepth
	// LimitMemory is the kind of a parse whose storage passed the Memory limit.
	LimitMemory
)

// LimitError reports a reservation that would exceed a limit. Used is the counter value before
// the rejected reservation; Requested is the complete atomic reservation that could not be made.
//
// Pass is the pass of the parse that the limit stopped (instrument.Pass), for every kind. A parse
// with recovery enabled runs its strict pass first, and its recovery pass only after a strict pass
// that failed with a syntax error. A parse without recovery enabled, and a stop before the parse
// starts, name the strict pass. The message of a stop in the recovery pass ends with ", in the
// recovery pass".
//
// What Limit and Used count depends on the kind:
//
//   - LimitCompute: the default limit caps the strict pass and the recovery pass each on its own,
//     so Limit is the default budget of the pass that stopped and Used counts the units of that pass
//     alone. An explicit limit caps the sum of the passes, so Limit is that limit and Used counts
//     the units of both passes, whichever pass stopped.
//   - LimitInput: Limit is the Input limit, Used is zero and Requested is the length of the input in
//     the position unit; for a stream it is the number of units the parser had asked for, or the
//     length of the stream if that is shorter. An input in code points whose encoding is longer than
//     the longest input of any parse (2^31−1 units) fails before its code points are counted:
//     Encoding names the encoding, Limit is 2^31−1 and Requested is the length of the input in units
//     of the encoding; Encoding is empty otherwise.
//   - LimitDepth: Limit is the resolved Depth limit, which each pass has whole, Used is the depth
//     reached (the limit) and Requested is one, the nested call that would exceed it.
//   - LimitMemory: Limit is the Memory limit, Used is the count of bytes at the check that failed
//     and Requested is zero, since memory is checked at polls rather than reserved. The exception is
//     the stop of a parse that released what it kept for a recovery pass, a stop of that pass: its
//     Used is the count at the release and its Requested the increase in the count since the previous
//     check.
//
// For LimitCompute, Hotspot is the rule that the Profile of the parse ranks first when the limit is
// exceeded (Profile.Hotspot: the most evaluations at one position and level, a tie going to the
// rule with more repeated evaluations, then to the first name). Every backend records the profile
// while the parse runs and ranks it this way. It is empty without a Profile and when no rule
// evaluated twice at a position. A parse without a Profile does not name one: run it again with
// WithProfile to find the hotspot.
type LimitError struct {
	Kind      LimitKind
	Limit     uint64
	Used      uint64
	Requested uint64
	Hotspot   string
	Pass      instrument.Pass
	Encoding  string
}

func (e *LimitError) Error() string {
	if e == nil {
		return ErrLimit.Error()
	}
	msg := e.message()
	if e.Pass == instrument.PassRecovery {
		msg += ", in the recovery pass"
	}
	return msg
}

// message returns the message of the stop, without the pass.
func (e *LimitError) message() string {
	switch e.Kind {
	case LimitInput:
		if e.Encoding != "" {
			return fmt.Sprintf("parse input limit exceeded: limit %d, length %d in %s", e.Limit, e.Requested, e.Encoding)
		}
		return fmt.Sprintf("parse input limit exceeded: limit %d, length %d", e.Limit, e.Requested)
	case LimitDepth:
		return fmt.Sprintf("nesting too deep: more than %d nested recursive rule calls", e.Limit)
	case LimitMemory:
		return fmt.Sprintf("parse memory limit exceeded: limit %d, used %d", e.Limit, e.Used)
	}
	msg := fmt.Sprintf("parse compute limit exceeded: limit %d, used %d, requested %d", e.Limit, e.Used, e.Requested)
	if e.Hotspot != "" {
		msg += ", hotspot rule " + e.Hotspot
	}
	return msg
}

// Is reports whether target is ErrLimit.
func (e *LimitError) Is(target error) bool { return e != nil && target == ErrLimit }
