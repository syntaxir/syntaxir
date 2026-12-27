package state

import (
	"fmt"
	"math"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// Keep only small recovery scratch slices across stream elements. The
// diagnostic collector, not this scratch, owns committed errors.
const streamRecoveryScratchMax = 16

// ValidateStreamDiagnostics checks the diagnostic options of o for a stream parse (stream) or
// another parse, which takes none of them.
func ValidateStreamDiagnostics(o ParseOptions, stream bool) error {
	if o.DiagnosticLimit < 0 {
		return fmt.Errorf("diagnostic limit must be nonnegative")
	}
	if !stream && (o.DiagnosticCallback != nil || o.DiagnosticLimitSet || o.DiagnosticLimit != 0) {
		return fmt.Errorf("diagnostic options are only supported for stream parsing")
	}
	return nil
}

// StreamDiagnosticTail is populated only at irreversible stream boundaries.
// The ring avoids shifting a large tail for each committed recovery.
type StreamDiagnosticTail struct {
	Limit int
	// strict is the strict pass's error once the stream has reported it (AddStrict). It counts as one
	// of the Limit errors and is never dropped, so that the parse reports it first.
	strict *value.SyntaxError
	// Errors is the ring of the latest other errors, at most room of them.
	Errors          value.SyntaxErrors
	head            int
	Total           uint64
	Dropped         uint64
	truncated       bool
	countsSaturated bool
	// bytes counts the retained errors (syntaxErrorSize), for the memory limit.
	bytes uint64
}

// AddStrict adds the error e of the strict pass, the first diagnostic of the recovery pass of a stream,
// before any other error. The tail retains it whatever follows.
func (t *StreamDiagnosticTail) AddStrict(e *value.SyntaxError) {
	t.strict = e
	t.bytes += syntaxErrorSize(e)
	t.count()
}

// room returns the number of errors that the ring holds: Limit, less the strict pass's error.
func (t *StreamDiagnosticTail) room() int {
	if t.strict != nil {
		return t.Limit - 1
	}
	return t.Limit
}

// count counts an error of the stream in Total.
func (t *StreamDiagnosticTail) count() {
	if t.Total == math.MaxUint64 {
		t.countsSaturated = true
	} else {
		t.Total++
	}
}

func (t *StreamDiagnosticTail) Add(e *value.SyntaxError) {
	t.count()
	room := t.room()
	if len(t.Errors) < room {
		t.bytes += syntaxErrorSize(e)
		t.Errors = append(t.Errors, e)
		return
	}
	t.truncated = true
	if t.Dropped == math.MaxUint64 {
		t.countsSaturated = true
	} else {
		t.Dropped++
	}
	if room == 0 {
		return // the strict pass's error takes the only place
	}
	t.bytes += syntaxErrorSize(e) - syntaxErrorSize(t.Errors[t.head])
	t.Errors[t.head] = e
	t.head++
	if t.head == room {
		t.head = 0
	}
}

func (t *StreamDiagnosticTail) Result(p *Parser) error {
	p.Control.Check()
	if t.strict == nil && len(t.Errors) == 0 {
		return nil
	}
	ordered := t.Errors
	if t.strict != nil || t.head != 0 {
		ordered = make(value.SyntaxErrors, 0, len(t.Errors)+1)
		if t.strict != nil {
			ordered = append(ordered, t.strict)
		}
		ordered = t.appendLast(p, ordered, len(t.Errors))
		p.Control.Check()
	}
	if !t.truncated {
		return ordered
	}
	return &value.TruncatedSyntaxErrors{Errors: ordered, Total: t.Total, Dropped: t.Dropped, CountsSaturated: t.countsSaturated}
}

// Preview includes recoveries from the successful suffix, which TraceExit
// observes before ParseStreamWith collects them for the terminal result: it
// returns the errors that this result will retain, first the strict pass's
// error, also when the stream has yet to report it (Parser.SeedRecovered).
func (t *StreamDiagnosticTail) Preview(p *Parser, suffix []*value.SyntaxError) []*value.SyntaxError {
	strict, room := t.strict, t.room()
	if strict == nil && p.seed != nil {
		strict, room = p.seed, t.Limit-1
	}
	n := min(room, len(t.Errors)+len(suffix))
	if strict == nil && n == 0 {
		return nil
	}
	p.Control.Check()
	out := make([]*value.SyntaxError, 0, n+1)
	if strict != nil {
		out = append(out, strict)
	}
	if len(suffix) >= n {
		return append(out, suffix[len(suffix)-n:]...)
	}
	out = t.appendLast(p, out, n-len(suffix))
	return append(out, suffix...)
}

// appendLast copies the last n retained errors in occurrence order. Each
// contiguous segment is copied at once: listing the errors of the outcome is no event.
func (t *StreamDiagnosticTail) appendLast(p *Parser, dst value.SyntaxErrors, n int) value.SyntaxErrors {
	if n == 0 {
		return dst
	}
	length := len(t.Errors)
	start := length - n
	index := t.head
	if start >= length-index {
		index = start - (length - index)
	} else {
		index += start
	}
	first := min(n, length-index)
	dst = append(dst, t.Errors[index:index+first]...)
	if first < n {
		dst = append(dst, t.Errors[:n-first]...)
	}
	return dst
}
