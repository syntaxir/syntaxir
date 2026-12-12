package libgo

import (
	"testing"
	"unsafe"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// The syntax errors of a batch parse and their texts come from chunks: the allocations of the errors
// of a parse grow with the logarithm of their number, each error has the content and the text that an
// error allocated on its own has, and the memory count is the bytes of the chunks taken.
func TestSyntaxErrorChunks(t *testing.T) {
	g := &grammar{Descs: []string{"any", "begin input", "end input", "begin line", "end line", "'a'", "'b'", "bad thing"}}
	expected := []ExpID{5, ExpFar, 6, 7 | MsgBit}
	errorsOf := func(k int) float64 {
		return testing.AllocsPerRun(1, func() {
			p := &Parser{g: g}
			for range k {
				p.errorText(p.newSyntaxError(expected))
			}
		})
	}
	few, many := errorsOf(1024), errorsOf(4096)
	// Three chunk kinds (errors, strings, text) take chunks of at least 256 values past the first few.
	if grew := many - few; grew > 3*(4096-1024)/256+8 {
		t.Errorf("%v allocations for 4096 errors, %v for 1024: the errors allocate per error", many, few)
	}
	p := &Parser{g: g}
	q := &Parser{g: g, Stream: &streamInput{}} // a stream allocates each error on its own
	for i := range 1000 {
		e, want := p.newSyntaxError(expected), q.newSyntaxError(expected)
		e.Line, e.Col, want.Line, want.Col = i, 2, i, 2
		if got := p.errorText(e); got != want.Error() || got != e.Error() {
			t.Fatalf("error %d: text %q, want %q", i, got, want.Error())
		}
		if len(e.Expected) != 2 || e.Expected[0] != "'a'" || e.Expected[1] != "'b'" || len(e.Messages) != 1 || e.Messages[0] != "bad thing" {
			t.Fatalf("error %d: expected %q, messages %q", i, e.Expected, e.Messages)
		}
	}
	c := &p.synErrs
	want := uint64(c.errs.allocated)*uint64(unsafe.Sizeof(sxirvalue.SyntaxError{})) +
		uint64(c.strs.allocated)*uint64(unsafe.Sizeof("")) + uint64(c.text.allocated)
	if want == 0 || p.memUsed != want {
		t.Errorf("memory count %d after 1000 errors; the chunks taken hold %d bytes", p.memUsed, want)
	}
}

// A stream and a Document allocate each error on its own and count it in the errors of the control:
// their parsers take nothing from the chunks.
func TestSyntaxErrorChunksOnlyInBatchParses(t *testing.T) {
	g := &grammar{Descs: []string{"any", "begin input", "end input", "begin line", "end line", "'a'", "bad thing"}}
	expected := []ExpID{5, 6 | MsgBit}
	for name, p := range map[string]*Parser{
		"stream":   {g: g, Stream: &streamInput{}},
		"document": {g: g, Document: &documentState{}},
		"batch":    {g: g},
	} {
		p.Control, p.memoryLimited = &BudgetControl{}, true
		e := p.newSyntaxError(expected)
		_ = p.errorText(e)
		chunked := p.synErrs.errs.allocated+p.synErrs.strs.allocated+p.synErrs.text.allocated > 0
		switch {
		case name == "batch" && (!chunked || p.Control.errs != 0 || p.memUsed == 0):
			t.Errorf("batch: chunked %v, errors counted %d, chunks counted %d", chunked, p.Control.errs, p.memUsed)
		case name != "batch" && (chunked || p.Control.errs != syntaxErrorSize(e)):
			t.Errorf("%s: chunked %v, errors counted %d, want %d", name, chunked, p.Control.errs, syntaxErrorSize(e))
		}
	}
}

// The text of an error built without formatting is that of SyntaxError.Error in every form of the
// message: none expected, expected entries, messages, and more expected entries than the message shows.
func TestErrorTextMatchesError(t *testing.T) {
	many := make([]string, 40)
	for i := range many {
		many[i] = "'" + string(rune('a'+i%26)) + "'"
	}
	for _, e := range []*sxirvalue.SyntaxError{
		{Line: 1, Col: 1},
		{Line: 2, Col: 7, Expected: []string{"'a'"}},
		{Line: 3, Col: 12, Expected: []string{"'a'", "'b'", "digit"}},
		{Line: 4, Col: 1, Messages: []string{"bad thing"}, Expected: []string{"'a'"}},
		{Line: 5, Col: 3, Messages: []string{"bad thing", "worse thing"}},
		{Line: 6, Col: 9, Expected: many},
	} {
		if got, want := string(appendErrorText(nil, e)), e.Error(); got != want {
			t.Errorf("text %q, want %q", got, want)
		}
	}
	if _, omitted := (&sxirvalue.SyntaxError{Expected: many}).ExpectedInMessage(); omitted == 0 {
		t.Fatal("the long list shows every entry: it tests no omission")
	}
}
