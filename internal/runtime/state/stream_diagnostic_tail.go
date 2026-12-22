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
	Limit           int
	Errors          value.SyntaxErrors
	head            int
	Total           uint64
	Dropped         uint64
	truncated       bool
	countsSaturated bool
	// bytes counts the errors in Errors (syntaxErrorSize), for the memory limit.
	bytes uint64
	// evicted counts the errors that the ring dropped since the errors were last settled: a memo
	// entry may still reach them, so the settlement moves them to the bytes of the holders
	// (streamSettleErrors), which the next prune recounts.
	evicted uint64
}

func (t *StreamDiagnosticTail) Add(e *value.SyntaxError) {
	t.bytes += syntaxErrorSize(e)
	if t.Total == math.MaxUint64 {
		t.countsSaturated = true
	} else {
		t.Total++
	}
	if len(t.Errors) < t.Limit {
		t.Errors = append(t.Errors, e)
		return
	}
	t.truncated = true
	if t.Dropped == math.MaxUint64 {
		t.countsSaturated = true
	} else {
		t.Dropped++
	}
	t.bytes -= syntaxErrorSize(t.Errors[t.head])
	t.evicted += syntaxErrorSize(t.Errors[t.head])
	t.Errors[t.head] = e
	t.head++
	if t.head == t.Limit {
		t.head = 0
	}
}

func (t *StreamDiagnosticTail) Result(p *Parser) error {
	p.Control.Check()
	if len(t.Errors) == 0 {
		return nil
	}
	if t.head == 0 {
		if !t.truncated {
			return t.Errors
		}
		return &value.TruncatedSyntaxErrors{Errors: t.Errors, Total: t.Total, Dropped: t.Dropped, CountsSaturated: t.countsSaturated}
	}
	ordered := make(value.SyntaxErrors, 0, len(t.Errors))
	ordered = t.appendLast(p, ordered, len(t.Errors))
	p.Control.Check()
	return &value.TruncatedSyntaxErrors{Errors: ordered, Total: t.Total, Dropped: t.Dropped, CountsSaturated: t.countsSaturated}
}

// Preview includes recoveries from the successful suffix, which TraceExit
// observes before ParseStreamWith collects them for the terminal result.
func (t *StreamDiagnosticTail) Preview(p *Parser, suffix []*value.SyntaxError) []*value.SyntaxError {
	n := min(t.Limit, len(t.Errors)+len(suffix))
	if n == 0 {
		return nil
	}
	p.Control.Check()
	out := make([]*value.SyntaxError, 0, n)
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
