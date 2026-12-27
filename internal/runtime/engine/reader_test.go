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
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// readerTextGrammar takes texts and positions of characters of every width and of invalid UTF-8
// (codegentest.ReaderTextCase).
var readerTextGrammar = codegentest.ReaderTextCase().Src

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

// parseShape parses in read in the shape sh, with the input that a watermark drops overwritten
// (Tuning.PoisonDropped), so that a read below the floor that the floor misses changes the result.
func (prog *Program) parseShape(sh readerShape, in string, o ParseOptions) (value.Node, error) {
	o.Tune.PoisonDropped = true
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
	checkReaderMatchesStringRecording(t, prog, in, o, true)
}

// checkReaderMatchesStringRecording is checkReaderMatchesString with expectations recorded or not.
func checkReaderMatchesStringRecording(t *testing.T, prog *Program, in string, o ParseOptions, expectations bool) {
	t.Helper()
	var wantUnits, wantRecUnits runtime.ComputeReport
	o.Expectations, o.ComputeReport = expectations, &wantUnits
	n, err := prog.ParseWith("main", in, o)
	want := codegentest.ResultJSON(n, err)
	rec := o
	rec.Recognize, rec.ComputeReport = true, &wantRecUnits
	_, rerr := prog.ParseWith("main", in, rec)
	for _, sh := range readerShapes {
		var units, recUnits runtime.ComputeReport
		o.ComputeReport = &units
		gn, gerr := prog.parseShape(sh, in, o)
		got := codegentest.ResultJSON(gn, gerr)
		if got != want || units.Units != wantUnits.Units {
			t.Errorf("input %q, %s, expectations %v: reader parse differs from the string parse\n string %s (%d units)\n reader %s (%d units)", in, sh.name, expectations, want, wantUnits.Units, got, units.Units)
		}
		rec.ComputeReport = &recUnits
		_, gerr = prog.parseShape(sh, in, rec)
		if fmt.Sprint(gerr) != fmt.Sprint(rerr) || recUnits.Units != wantRecUnits.Units {
			t.Errorf("input %q, %s: reader recognition gives %v (%d units), string recognition %v (%d units)", in, sh.name, gerr, recUnits.Units, rerr, wantRecUnits.Units)
		}
	}
}

// TestReaderMatchesString checks reader parses against string parses over the corpus that compares
// the backends, and over inputs of characters of every width and of invalid UTF-8.
func TestReaderMatchesString(t *testing.T) {
	t.Parallel()
	cases := append(codegentest.GenCorpus(t), codegentest.ReaderTextCase())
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
		var units runtime.ComputeReport
		o.ComputeReport = &units
		if _, err := prog.ParseWith("main", in, o); err != nil {
			t.Fatal(err)
		}
		n := uint64(len(in))
		if o.Unit == sxirinput.CodePoints {
			n = uint64(len([]rune(in)))
		}
		for _, c := range []uint64{1, units.Units / 2, units.Units - 1, units.Units} {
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
		var units runtime.ComputeReport
		o.ComputeReport = &units
		o.Limits.Compute = runtime.Unlimited
		if _, err := prog.ParseWith("main", head, o); err != nil {
			t.Fatal(err)
		}
		if units.Units <= limits.DefaultBudget(uint64(len(head))) {
			t.Fatalf("the first record costs %d units, within the default budget of its input", units.Units)
		}
		o.Limits.Compute = 0
		in := head + strings.Repeat("k\n", int(units.Units/1024))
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

// TestReaderErrorInCharacter checks that a read error after the first bytes of a character ends
// the parse with the error, which a reader parse and a stream report as it is: the bytes before it
// may start a character that the failure cut, so they are not decoded as invalid UTF-8 and no
// element holds them. A parse that reads only the character before the cut character would
// otherwise succeed, and a stream would deliver an element of U+FFFD before the error.
func TestReaderErrorInCharacter(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = "a" .`)
	stream := mustCompile(t, "rule main = items:item* #stream $$\nrule item = .")
	boom := errors.New("boom")
	readerVariants(t, func(t *testing.T, o ParseOptions) {
		for _, chunks := range [][]string{{"a\xe6"}, {"a", "\xe6"}, {"a\xe6\x97"}} {
			for _, withData := range []bool{false, true} {
				r := &budgetStreamReader{chunks: append([]string(nil), chunks...), err: boom, dataError: withData}
				if _, err := prog.ParseReaderWith("main", r, o); !errors.Is(err, boom) {
					t.Errorf("reader parse of %q, then the error (with the data %v): %v", chunks, withData, err)
				}
				r = &budgetStreamReader{chunks: append([]string(nil), chunks...), err: boom, dataError: withData}
				elements := 0
				err := stream.ParseStreamWith("main", r, func(value.Node) error { elements++; return nil }, o)
				if !errors.Is(err, boom) || elements > 1 {
					t.Errorf("stream of %q, then the error (with the data %v): %d elements, %v", chunks, withData, elements, err)
				}
			}
		}
	})
}

// countingReaderAt counts the bytes that reads of a source with a size return.
type countingReaderAt struct {
	r    io.ReaderAt
	read int64
}

func (c *countingReaderAt) ReadAt(b []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(b, off)
	c.read += int64(n)
	return n, err
}

// TestReaderLazyCount checks that a source with a size in code points under the default budget is
// counted only when the units of the parse pass the budget of a lower bound of its code points: a
// parse that fails at its first byte reads only the bytes that it demands, while the reference build
// (state.LazyInputCount off) counts the whole source first. TestReaderDefaultBudget checks a parse
// that passes the bound and counts.
func TestReaderLazyCount(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = "a"* $$`)
	in := "b" + strings.Repeat("é", 1<<20)
	readerVariants(t, func(t *testing.T, o ParseOptions) {
		src := &countingReaderAt{r: strings.NewReader(in)}
		_, err := prog.ParseReaderAtWith("main", src, int64(len(in)), o)
		var se *value.SyntaxError
		if !errors.As(err, &se) {
			t.Fatalf("want a syntax error, got %v", err)
		}
		counted := o.Unit == sxirinput.CodePoints && !state.LazyInputCount
		if whole := src.read >= int64(len(in)); whole != counted {
			t.Errorf("read %d of %d bytes; the whole source counted: %v, want %v", src.read, len(in), whole, counted)
		}
	})
}

// commitSiteCases are the grammars of the commit-site analysis's own cases (spec/proofs/reader-input.md):
// grammars whose repetitions the conditions keep from being commit sites, each with an input that
// would read input below a commit point if the repetition were one, and grammars whose repetition
// is one: through a discard or a label, with an error at or below its commit point, and with a
// later alternative that the anchor of its choice keeps on input of characters of several widths.
// Each is compared with and without recording expectations.
var commitSiteCases = []struct {
	name, src string
	inputs    []string
}{
	{"stream with text", "rule main = xs:rec* #stream => text($xs)\nrule rec = [a-z]+ \";\"", []string{"ab;cd;", "ab;c", ""}},
	{"predicate text", "rule main = h:header items:rec* { text($h) != \"\" }\nrule header = [a-z]+ \":\"\nrule rec = [a-z]+ \";\"", []string{"h:ab;cd;", "h:ab;c"}},
	{"trivia before both", "rule main = ws \"[\" xs:item* \"]\" / ws \"#\" rest\nrule ws = \" \"*\nrule item = [a-z] \",\"?\nrule rest = .*", []string{"   [a,b", "  #xyz", "[a,b]"}},
	{"repeat two", "rule main = ((hdr rec*) #repeat(2))? tail\nrule hdr = \"h\"\nrule rec = \"r\"\nrule tail = \"t\"", []string{"hrrt", "hrrhrt", "hrrhrrx"}},
	{"missing later", "rule main = \"[\" xs:item* \"]\" / \";\" #missing tail\nrule item = [a-z]\nrule tail = \"t\"", []string{"[ab]", "[ab", "t"}},
	{"missing taken", "rule main = \";\" #missing \"[\" xs:item* \"]\" / \"[\" tail\nrule item = [a-z] \",\"?\nrule tail = \"t\"", []string{"[a,b", "[t", ";[a]"}},
	{"call under optional", "rule main = (r)? \"x\"\nrule r = items:item* \"end\"\nrule item = [a-z]", []string{"aaax", "aaaendx", "abc"}},
	{"call under repetition", "rule main = r*\nrule r = item+ \";\"\nrule item = [a-z]", []string{"ab;cd", "ab;cd;"}},
	{"cut under optional", "rule main = (\"<\" xs:(\"a\" #cut \"b\")*)? tail\nrule tail = \"t\"", []string{"<abat", "<abt", "t"}},
	{"discard", "rule main = \"<\" -(item*) \">\"\nrule item = [a-z]", []string{"<ab>", "<ab"}},
	{"label", "rule main = \"<\" (xs:item*) @error(\"items\") \">\"\nrule item = [a-z]", []string{"<ab>", "<ab"}},
	{"guarded three deep", "rule main = (a)? \"x\"\nrule a = b\nrule b = c\nrule c = items:item* \"end\"\nrule item = [a-z]", []string{"abx", "abendx", "x"}},
	{"guarded through recursion", "rule main = p\nrule p = \"(\" q\nrule q = (p)? r\nrule r = items:item* \"end\"\nrule item = [a-z]", []string{"((ab(", "(abend", "((abendend"}},
	{"loose cut in a rest", "rule main = (xs:item* (\";\" #cut item)*)? tail\nrule item = [a-z]\nrule tail = .*", []string{"ab;;", "ab;c;d", "ab"}},
	{"loose cut in a guarded rest", "rule main = (r)? tail\nrule r = xs:item* (\";\" #cut item)*\nrule item = [a-z]\nrule tail = .*", []string{"ab;;", "ab;c"}},
	{"maximum then predicate", "rule main = xs:(item #repeat(0, 2)) { false }\nrule item = [a-z]", []string{"abc", "a", ""}},
	{"lookahead in the element", "rule main = xs:(!\"end\" item)* \"!\"\nrule item = [a-z]", []string{"abend", "ab!", "abendx"}},
	{"class alternative", "rule main = \"\u00e9\" xs:item* \"!\" / [\u00e0-\u00e4] \"y\"\nrule item = [a-z]", []string{"\u00e9ab?", "\u00e9ab!", "\u00e0y", "\u00e9\U0001F600"}},
	{"nullable first terminal", "rule main = \"q\" xs:item* \"!\" / (\"z\" / _) \"q\" item*\nrule item = [a-z]", []string{"qab?", "qab!", "zqab"}},
	{"recovery in the taken alternative", "rule main = (\"h\" #recover(skip=[a-z]*)) \";\" xs:item* \"!\" / \"z\" \"y\"\nrule item = [0-9]", []string{"zzz;12?", "h;12!", "zy"}},
}

// TestReaderCommitSiteCases checks reader parses against string parses on the cases of the
// commit-site analysis.
func TestReaderCommitSiteCases(t *testing.T) {
	t.Parallel()
	for _, c := range commitSiteCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog := mustCompile(t, c.src)
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				for _, in := range c.inputs {
					checkReaderMatchesString(t, prog, in, o)
					checkReaderMatchesStringRecording(t, prog, in, o, false)
					if strings.Contains(c.src, "#missing") {
						// With missing-token insertion too.
						ins := o
						ins.MissingTokens = 4
						checkReaderMatchesString(t, prog, in, ins)
					}
				}
			})
		})
	}
}
