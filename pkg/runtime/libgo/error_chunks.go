package libgo

import (
	"strconv"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// errChunks holds the chunks of the syntax errors that a batch parse builds: the errors, their lists of
// expected entries and messages, their texts, and the error and missing values of a typed parse. A
// recovering parse builds an error for each recovery, so allocating each on its own makes the
// allocations of the parse grow with its errors; from the chunks they grow with the logarithm of the
// errors. Each chunk grows by doubling and then with the values allocated before it (chunkLimit), as
// the chunks of typed values do, and each refill adds its bytes to the memory count (Parser.memUsed).
// The first value of each chunk is allocated on its own, at its size, so that a parse that fails with
// one error takes no chunk for it. The chunks are never reused: the errors and the values made from
// them belong to the parse's results, and a retained one keeps at most its chunk and the chunks of
// the strings and the text it points into.
//
// Only a batch parse takes its errors from the chunks: a stream reports and drops its errors at its
// commits and keeps a bounded tail of them, and a Document keeps errors in its memo across parses; both
// count the errors they keep by error (BudgetControl.errs), which a pinned chunk would exceed.
type errChunks struct {
	errs     Chunk[sxirvalue.SyntaxError]
	strs     Chunk[string]
	text     Chunk[byte]
	values   Chunk[TError]
	missings Chunk[TMissing]
	// buf is the scratch buffer of the texts (errorText).
	buf []byte
}

// errsChunked reports that the syntax errors of the parse come from its chunks (errChunks).
func (p *Parser) errsChunked() bool { return p.Stream == nil && p.Document == nil }

// errTake returns n zero values of the chunk s, as takeChunk, except that the first take of s is
// exactly n values long.
func errTake[T any](p *Parser, s *Chunk[T], n, initial, limit int) []T {
	if s.allocated == 0 {
		v := make([]T, n)
		s.allocated = n
		var zero T
		p.memUsed += uint64(n) * uint64(unsafe.Sizeof(zero))
		return v[:n:n]
	}
	return takeChunk(&p.memUsed, s, n, initial, limit)
}

// newSyntaxError returns a syntax error with the descriptions of the expected IDs (ExpFar left out):
// those of messages from @error in Messages, the others in Expected, both in the order of expected and
// nil when empty. In a batch parse it and its lists come from the chunks; otherwise they are allocated
// on their own and charged to the memory count as an error (chargeError).
func (p *Parser) newSyntaxError(expected []ExpID) *sxirvalue.SyntaxError {
	if !p.errsChunked() {
		e := &sxirvalue.SyntaxError{}
		for _, x := range expected {
			if x == ExpFar {
				continue
			}
			if x&MsgBit != 0 {
				e.Messages = append(e.Messages, p.g.Descs[x&^MsgBit])
			} else {
				e.Expected = append(e.Expected, p.g.Descs[x])
			}
		}
		p.chargeError(e)
		return e
	}
	c := &p.synErrs
	e := &errTake(p, &c.errs, 1, 8, 256)[0]
	ne, nm := 0, 0
	for _, x := range expected {
		switch {
		case x == ExpFar:
		case x&MsgBit != 0:
			nm++
		default:
			ne++
		}
	}
	if ne+nm == 0 {
		return e
	}
	s := errTake(p, &c.strs, ne+nm, 64, 1024)
	i, j := 0, ne
	for _, x := range expected {
		switch {
		case x == ExpFar:
		case x&MsgBit != 0:
			s[j] = p.g.Descs[x&^MsgBit]
			j++
		default:
			s[i] = p.g.Descs[x]
			i++
		}
	}
	if ne > 0 {
		e.Expected = s[:ne:ne]
	}
	if nm > 0 {
		e.Messages = s[ne:]
	}
	return e
}

// errorText returns the text of e.Error(). In a batch parse it is built without formatting into a chunk
// of bytes, which the texts of the parse's errors share.
func (p *Parser) errorText(e *sxirvalue.SyntaxError) string {
	if !p.errsChunked() {
		return e.Error()
	}
	c := &p.synErrs
	c.buf = appendErrorText(c.buf[:0], e)
	t := errTake(p, &c.text, len(c.buf), 512, 8192)
	copy(t, c.buf)
	return unsafe.String(unsafe.SliceData(t), len(t))
}

// appendErrorText appends the text of e.Error() to b: "line:column: " and the message of e
// (SyntaxError.Message).
func appendErrorText(b []byte, e *sxirvalue.SyntaxError) []byte {
	b = strconv.AppendInt(b, int64(e.Line), 10)
	b = append(b, ':')
	b = strconv.AppendInt(b, int64(e.Col), 10)
	b = append(b, ": "...)
	if len(e.Messages) > 0 {
		for i, m := range e.Messages {
			if i > 0 {
				b = append(b, "; "...)
			}
			b = append(b, m...)
		}
		return b
	}
	if len(e.Expected) == 0 {
		return append(b, "syntax error"...)
	}
	b = append(b, "syntax error: expected "...)
	shown, omitted := e.ExpectedInMessage()
	for i, x := range shown {
		if i > 0 {
			b = append(b, ", "...)
		}
		b = append(b, x...)
	}
	if omitted > 0 {
		b = append(b, ", ... and "...)
		b = strconv.AppendInt(b, int64(omitted), 10)
		b = append(b, " more"...)
	}
	return b
}

// NewErrorValue returns a fresh error value for the input from the offset start to the current one,
// which a recovery skipped after the syntax error e, with the text of e; from the chunks in a batch
// parse.
//
// NewErrorValue is for generated parsers; not a stable API.
func (p *TParser) NewErrorValue(start int, e *sxirvalue.SyntaxError) *TError {
	var t *TError
	if p.errsChunked() {
		t = &errTake(p.Parser, &p.synErrs.values, 1, 8, 256)[0]
	} else {
		t = new(TError)
	}
	*t = TError{TErrorValue{Span: sxirinput.Span{Start: p.position(start), End: p.position(p.Pos)}, Message: p.errorText(e)}, true}
	return t
}

// NewMissingValue returns a fresh missing value of the insertion of the literal expected at the offset
// start, whose syntax error is e, with the text of e; from the chunks in a batch parse.
//
// NewMissingValue is for generated parsers; not a stable API.
func (p *TParser) NewMissingValue(start int, expected string, e *sxirvalue.SyntaxError) *TMissing {
	var m *TMissing
	if p.errsChunked() {
		m = &errTake(p.Parser, &p.synErrs.missings, 1, 8, 256)[0]
	} else {
		m = new(TMissing)
	}
	pos := p.position(start)
	*m = TMissing{TMissingValue{Span: sxirinput.Span{Start: pos, End: pos}, Expected: expected, Message: p.errorText(e)}, true}
	return m
}
