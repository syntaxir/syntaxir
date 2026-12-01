//go:build !sxir_budget_controls_reference

package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// readerTextGrammar takes texts and positions of characters of every width, of invalid UTF-8 and
// across lines, so that its values and errors compare the conversions of a reader parse with those
// of a string parse.
const readerTextGrammar = `type Item = { Text string; At int; Len int }
rule main = items:item* $$ => $items
rule item Item = w:word sep => Item{Text: text($w), At: $w.Start, Len: len($w)}
rule word = (!sep .)+
rule sep = "," / "\n" / &$$`

// readerTextInputs are the inputs of readerTextGrammar: ASCII, two-, three- and four-byte
// characters, lone continuation bytes, truncated and overlong sequences and surrogates, and an
// input that fails at its end.
var readerTextInputs = []string{
	"", "a,bc\nd", "é,日本\n𝄞x,y", "a\x80b,\xe6\x97,\xc0\xaf\n\xed\xa0\x80z", "a,,b", strings.Repeat("ab,é\n", 2000),
}

// readerShape reads an input in one way: a reader of chunks, or a source with a size.
type readerShape struct {
	name string
	// chunks returns a reader of chunks of s, or nil for a source with a size.
	chunks func(s string) io.Reader
}

var readerShapes = []readerShape{
	{"whole", func(s string) io.Reader { return strings.NewReader(s) }},
	{"bytes", func(s string) io.Reader { return iotest.OneByteReader(strings.NewReader(s)) }},
	{"chunks of 3", func(s string) io.Reader { return &budgetStreamReader{chunks: chunks(s, 3)} }},
	{"half", func(s string) io.Reader { return iotest.HalfReader(strings.NewReader(s)) }},
	{"at", nil},
}

// parseShape parses in read in the shape sh.
func (prog *Program) parseShape(sh readerShape, in string, o ParseOptions) (*value.Node, error) {
	if sh.chunks == nil {
		return prog.ParseReaderAtWith("main", strings.NewReader(in), int64(len(in)), o)
	}
	return prog.ParseReaderWith("main", sh.chunks(in), o)
}

// readerVariants runs run for every backend and unit.
func readerVariants(t *testing.T, run func(t *testing.T, o ParseOptions)) {
	t.Helper()
	budgetStreamVariants(t, run)
}

// checkReaderMatchesString checks that every shape of reader parse of in gives what the string
// parse gives: the node or the error, with lines, columns and expectations, and the compute
// units, under the options o, and that recognition agrees too.
func checkReaderMatchesString(t *testing.T, prog *Program, in string, o ParseOptions) {
	t.Helper()
	var wantUnits, wantRecUnits uint64
	o.Expectations, o.ComputeReport = true, &wantUnits
	n, err := prog.ParseWith("main", in, o)
	want := codegentest.ResultJSON(n, err)
	rec := o
	rec.Recognize, rec.ComputeReport = true, &wantRecUnits
	_, rerr := prog.ParseWith("main", in, rec)
	for _, sh := range readerShapes {
		var units, recUnits uint64
		o.ComputeReport = &units
		gn, gerr := prog.parseShape(sh, in, o)
		got := codegentest.ResultJSON(gn, gerr)
		if got != want || units != wantUnits {
			t.Errorf("input %q, %s: reader parse differs from the string parse\n string %s (%d units)\n reader %s (%d units)", in, sh.name, want, wantUnits, got, units)
		}
		rec.ComputeReport = &recUnits
		_, gerr = prog.parseShape(sh, in, rec)
		if fmt.Sprint(gerr) != fmt.Sprint(rerr) || recUnits != wantRecUnits {
			t.Errorf("input %q, %s: reader recognition gives %v (%d units), string recognition %v (%d units)", in, sh.name, gerr, recUnits, rerr, wantRecUnits)
		}
	}
}

// TestReaderMatchesString checks reader parses against string parses over the corpus that compares
// the backends, and over inputs of characters of every width and of invalid UTF-8.
func TestReaderMatchesString(t *testing.T) {
	t.Parallel()
	cases := append(codegentest.GenCorpus(t), codegentest.Case{Name: "texts and positions", Src: readerTextGrammar, Inputs: readerTextInputs})
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			prog := mustCompile(t, c.Src)
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				for _, in := range c.Inputs {
					checkReaderMatchesString(t, prog, in, o)
				}
			})
		})
	}
}

// TestReaderLimits checks the limits of reader parses: an explicit compute limit decides as it does
// for the string; Input decides as for the string for a source with a size, and for a reader of
// chunks fails the parse only when it demands a unit beyond the limit, which otherwise ends as the
// string parse without the limit does.
func TestReaderLimits(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, readerTextGrammar)
	in := "é,日本\n𝄞x,y,abc,é,\x80d"
	readerVariants(t, func(t *testing.T, o ParseOptions) {
		var units uint64
		o.ComputeReport = &units
		if _, err := prog.ParseWith("main", in, o); err != nil {
			t.Fatal(err)
		}
		n := uint64(len(in))
		if o.Unit == sxirinput.CodePoints {
			n = uint64(len([]rune(in)))
		}
		for _, c := range []uint64{1, units / 2, units - 1, units} {
			o := o
			o.Limits.Compute = c
			checkReaderMatchesString(t, prog, in, o)
		}
		for _, l := range []uint64{1, n / 2, n - 1, n} {
			o := o
			o.Limits.Input = l
			// A source with a size decides as the string does.
			want := codegentest.ResultJSON(prog.ParseWith("main", in, o))
			got := codegentest.ResultJSON(prog.ParseReaderAtWith("main", strings.NewReader(in), int64(len(in)), o))
			if got != want {
				t.Errorf("Input %d: the source with a size gives %s, the string %s", l, got, want)
			}
			// A reader of chunks fails at a demand beyond the limit, or ends as the string parse
			// without it.
			o.Limits.Input = 0
			free := codegentest.ResultJSON(prog.ParseWith("main", in, o))
			o.Limits.Input = l
			for _, sh := range readerShapes[:4] {
				nd, err := prog.ParseReaderWith("main", sh.chunks(in), o)
				var le *runtime.LimitError
				if errors.As(err, &le) {
					if le.Kind != runtime.LimitInput || le.Limit != l || le.Requested <= l || le.Requested > n {
						t.Errorf("Input %d, %s: %v", l, sh.name, err)
					}
				} else if got := codegentest.ResultJSON(nd, err); got != free {
					t.Errorf("Input %d, %s: %s, want %s or a LimitInput", l, sh.name, got, free)
				}
				if l == n && err != nil {
					t.Errorf("Input %d, %s: %v", l, sh.name, err)
				}
			}
		}
	})
}

// TestReaderDefaultBudget checks the default compute budget of a reader of chunks: that of the
// furthest position the parse demands, as a stream's, while the string parse and the source with a
// size take the budget of the whole input. The first record costs more than the default budget of
// the input up to its end, and less than that of the whole input.
func TestReaderDefaultBudget(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, streamScanGrammar)
	head := "#records\n" + strings.Repeat("a", 300) + "\n"
	readerVariants(t, func(t *testing.T, o ParseOptions) {
		var units uint64
		o.ComputeReport = &units
		o.Limits.Compute = runtime.Unlimited
		if _, err := prog.ParseWith("main", head, o); err != nil {
			t.Fatal(err)
		}
		if units <= limits.DefaultBudget(uint64(len(head))) {
			t.Fatalf("the first record costs %d units, within the default budget of its input", units)
		}
		o.Limits.Compute = 0
		in := head + strings.Repeat("k\n", int(units/1024))
		if _, err := prog.ParseWith("main", in, o); err != nil {
			t.Fatalf("string: %v", err)
		}
		if _, err := prog.ParseReaderAtWith("main", strings.NewReader(in), int64(len(in)), o); err != nil {
			t.Fatalf("source with a size: %v", err)
		}
		_, err := prog.ParseReaderWith("main", strings.NewReader(in), o)
		var le *runtime.LimitError
		if !errors.As(err, &le) || le.Kind != runtime.LimitCompute || le.Limit >= limits.DefaultBudget(uint64(len(in))) {
			t.Errorf("reader of chunks: %v, want a LimitCompute below the budget of the whole input", err)
		}
	})
}

// errorReaderAt is an io.ReaderAt whose reads past off fail with err.
type errorReaderAt struct {
	s   string
	off int64
	err error
}

func (r errorReaderAt) ReadAt(b []byte, off int64) (int, error) {
	if off >= r.off {
		return 0, r.err
	}
	n := copy(b, r.s[off:min(int64(len(r.s)), r.off)])
	if n < len(b) {
		return n, r.err
	}
	return n, nil
}

// TestReaderErrors checks the errors of the sources: a read error ends the parse with it when the
// parse needs the input after it, and a parse decided before it does not read it; a source with a
// size that ends before its size fails, as does a negative size; a source in code points whose
// UTF-8 passes the longest input fails before it is read; a canceled context stops the count of
// its code points.
func TestReaderErrors(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, readerTextGrammar)
	boom := errors.New("boom")
	readerVariants(t, func(t *testing.T, o ParseOptions) {
		r := &budgetStreamReader{chunks: []string{"a,b", "c,d"}, err: boom}
		if _, err := prog.ParseReaderWith("main", r, o); !errors.Is(err, boom) {
			t.Errorf("reader error: %v", err)
		}
		if _, err := prog.ParseReaderAtWith("main", errorReaderAt{s: "a,bc,d", off: 4, err: boom}, 6, o); !errors.Is(err, boom) {
			t.Errorf("source error: %v", err)
		}
		// A parse that fails at "b" reads nothing after it, and so not the error.
		syntax := mustCompile(t, `rule main = "a"* $$`)
		r = &budgetStreamReader{chunks: []string{"ab"}, err: boom}
		if _, err := syntax.ParseReaderWith("main", r, o); err == nil || errors.Is(err, boom) {
			t.Errorf("a parse decided before the error: %v", err)
		}
		for _, size := range []int64{7, 2000} {
			if _, err := prog.ParseReaderAtWith("main", strings.NewReader("a,bc,d"), size, o); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Errorf("size %d of a 6-byte source: %v", size, err)
			}
		}
		if _, err := prog.ParseReaderAtWith("main", strings.NewReader(""), -1, o); err == nil {
			t.Error("negative size: no error")
		}
		var le *runtime.LimitError
		_, err := prog.ParseReaderAtWith("main", errorReaderAt{err: boom}, limits.MaxInput+1, o)
		if !errors.As(err, &le) || le.Kind != runtime.LimitInput || le.Requested != limits.MaxInput+1 || (le.Encoding != "") != (o.Unit == sxirinput.CodePoints) {
			t.Errorf("a source longer than the longest input: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		o.Context = ctx
		big := strings.Repeat("é,", 1000)
		if _, err := prog.ParseReaderAtWith("main", strings.NewReader(big), int64(len(big)), o); !errors.Is(err, context.Canceled) {
			t.Errorf("canceled: %v", err)
		}
	})
}

// TestReaderCountsCodePoints checks that a source with a size checks Input on its code points when
// its bytes pass the limit, counting across the blocks it reads, as the string parse does.
func TestReaderCountsCodePoints(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, readerTextGrammar)
	// Characters of every width cross the blocks of the count at every phase.
	in := strings.Repeat("a日𝄞é\x80,", countBlock/5)
	n := uint64(len([]rune(in)))
	for _, l := range []uint64{n - 1, n} {
		o := ParseOptions{Unit: sxirinput.CodePoints, Limits: runtime.Limits{Input: l}}
		want := codegentest.ResultJSON(prog.ParseWith("main", in, o))
		got := codegentest.ResultJSON(prog.ParseReaderAtWith("main", strings.NewReader(in), int64(len(in)), o))
		if got != want {
			t.Errorf("Input %d: %s, want %s", l, got, want)
		}
	}
	for _, s := range []string{"", "a", "日", "\xe6\x97", in, in + "\xf0\x9d"} {
		got, err := countCodePoints(ParseOptions{}, strings.NewReader(s), int64(len(s)))
		if err != nil || got != uint64(len([]rune(s))) {
			t.Errorf("count of %d bytes: %d, %v; want %d", len(s), got, err, len([]rune(s)))
		}
	}
}

// panicReader panics with a runtime error, as a faulty reader may.
type panicReader struct{}

func (panicReader) Read([]byte) (int, error) {
	var m map[string]int
	m["x"]++ // a panic of the caller's code, a runtime.Error
	return 0, nil
}

// TestReaderPanic checks that a panic of the caller's reader reaches the caller as it is, and is
// not reported as a fault of the parse, such as invalid bytecode.
func TestReaderPanic(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, readerTextGrammar)
	readerVariants(t, func(t *testing.T, o ParseOptions) {
		func() {
			defer func() {
				if _, ok := recover().(interface{ RuntimeError() }); !ok {
					t.Error("the reader's panic did not reach the caller")
				}
			}()
			_, err := prog.ParseReaderWith("main", panicReader{}, o)
			t.Errorf("no panic: %v", err)
		}()
	})
}
