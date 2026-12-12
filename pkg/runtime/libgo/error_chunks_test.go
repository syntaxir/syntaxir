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
