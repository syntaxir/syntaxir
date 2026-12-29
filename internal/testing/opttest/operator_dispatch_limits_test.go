package opttest

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestOperatorDispatchLimits checks that the dispatch tables of design record 087 (the setting
// operator-dispatch) leave the decisions of the limits where they are: on the grammars at the edges
// of a table and on the Operators Rules of the record's differential corpus, the closure engine and
// both VMs end each parse at every compute limit from 1 to the units of the unlimited parse, and at
// every nesting limit up to the depth at which it succeeds, with the same result, error and units
// with the tables and without them. A parse of the input that a reader yields one byte at a time,
// which reads the next character of a row only as the parse demands it, is compared too.
func TestOperatorDispatchLimits(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(corepass.PassOperatorDispatch, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range append(codegentest.OperatorDispatchCases(), codegentest.OperatorCases()...) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			compareDispatchRuns(t, dispatchLimitRuns(t, c, pass.Settings{}), dispatchLimitRuns(t, c, off))
		})
	}
}

// TestOperatorDispatchStream checks the dispatch tables in a stream parse: an Operators Rule under
// the #stream repetition of the start rule, read one byte at a time, delivers the same elements and
// ends with the same error and units with the tables and without them, unlimited and at every
// compute limit up to the units of the unlimited parse.
func TestOperatorDispatchStream(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(corepass.PassOperatorDispatch, 0)
	if err != nil {
		t.Fatal(err)
	}
	c := codegentest.Case{Name: "stream", Src: `rule main = (e:expr ws ";")* #stream $$
rule expr = #operators {
    skip ws
    operand [0-9]+
    operand "(" e:expr ws ")"
    level { infix left "+" / "-" }
    level { infix left "*" / "<=" / "<" }
    level { prefix "-" }
    level { postfix "!" }
}
rule ws = [ \t]*
`, Inputs: []string{"", "1;", "1+2;3*4;", "1 + 2 ;-3!;", "1<=2;1<2;", "1+;", "1é2;", "1;2", "(1+2)*3;", "1\xff;"}}
	compareDispatchRuns(t, dispatchStreamRuns(t, c, pass.Settings{}), dispatchStreamRuns(t, c, off))
}

// TestOperatorDispatchDemand checks where a parse with the dispatch tables demands its input: a reader
// that fails after each prefix of an input, and the Input limit at each length, end a reader parse and
// a stream parse with the same error, elements and units with the tables and without them, at every
// compute limit up to the units of the prefix. The read of a row demands the character at the position,
// so a row read before an operator that calls a rule would end the parse with the reader's error where
// the units of the call pass the compute limit first.
func TestOperatorDispatchDemand(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(corepass.PassOperatorDispatch, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range append(codegentest.OperatorDispatchDemandCases(), codegentest.OperatorDispatchLiteralDemandCases()...) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			compareDispatchRuns(t, dispatchDemandRuns(t, c, pass.Settings{}), dispatchDemandRuns(t, c, off))
		})
	}
}

func compareDispatchRuns(t *testing.T, on, without []string) {
	t.Helper()
	if len(on) != len(without) {
		t.Fatalf("with %s off the engines make %d runs, %d with the default build", corepass.PassOperatorDispatch, len(without), len(on))
	}
	for i := range on {
		if on[i] != without[i] {
			t.Errorf("with %s off the engines differ from the default build\n default %s\n off     %s", corepass.PassOperatorDispatch, on[i], without[i])
		}
	}
}

func compileDispatch(t *testing.T, c codegentest.Case, s pass.Settings) *engine.Program {
	t.Helper()
	g, err := compiletest.Parse(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := entry.Compile(g, entry.Options{Settings: s})
	if err != nil {
		t.Fatal(err)
	}
	return prog
}

var dispatchBackends = []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}

// dispatchLimitRuns returns what the engines of c built with the settings make of each input under
// each compute and nesting limit of the sweep, and of the input read one byte at a time.
func dispatchLimitRuns(t *testing.T, c codegentest.Case, s pass.Settings) []string {
	t.Helper()
	prog := compileDispatch(t, c, s)
	var out []string
	for _, in := range c.Inputs {
		for _, b := range dispatchBackends {
			run := func(l sxirruntime.Limits) (string, uint64, error) {
				var units uint64
				n, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, Expectations: true, ComputeReport: &units, Limits: l})
				return codegentest.ResultJSON(n, err), units, err
			}
			full, total, _ := run(sxirruntime.Limits{})
			out = append(out, fmt.Sprintf("%q %v: %s units=%d", in, b, full, total))
			for k := uint64(1); k <= total; k++ {
				got, units, _ := run(sxirruntime.Limits{Compute: k})
				out = append(out, fmt.Sprintf("%q %v compute=%d: %s units=%d", in, b, k, got, units))
			}
			for d := uint64(1); d <= 64; d++ {
				got, units, err := run(sxirruntime.Limits{Depth: d})
				out = append(out, fmt.Sprintf("%q %v depth=%d: %s units=%d", in, b, d, got, units))
				if le := (*sxirruntime.LimitError)(nil); !errors.As(err, &le) || le.Kind != sxirruntime.LimitDepth {
					break
				}
			}
			var units uint64
			n, err := prog.ParseReaderWith("", iotest.OneByteReader(strings.NewReader(in)), engine.ParseOptions{Backend: b, Expectations: true, ComputeReport: &units})
			out = append(out, fmt.Sprintf("%q %v reader: %s units=%d", in, b, codegentest.ResultJSON(n, err), units))
		}
	}
	return out
}

// dispatchStreamRuns returns the elements, error and units of the stream parses of c built with the
// settings, unlimited and at each compute limit up to the units of the unlimited parse.
func dispatchStreamRuns(t *testing.T, c codegentest.Case, s pass.Settings) []string {
	t.Helper()
	prog := compileDispatch(t, c, s)
	var out []string
	for _, in := range c.Inputs {
		for _, b := range dispatchBackends {
			run := func(l sxirruntime.Limits) (string, uint64) {
				var units uint64
				var got []string
				err := prog.ParseStreamWith("", iotest.OneByteReader(strings.NewReader(in)), func(n value.Node) error {
					got = append(got, codegentest.ResultJSON(n, nil))
					return nil
				}, engine.ParseOptions{Backend: b, Expectations: true, ComputeReport: &units, Limits: l})
				return fmt.Sprintf("%v err=%v", got, err), units
			}
			full, total := run(sxirruntime.Limits{})
			out = append(out, fmt.Sprintf("%q %v stream: %s units=%d", in, b, full, total))
			for k := uint64(1); k <= total; k++ {
				got, units := run(sxirruntime.Limits{Compute: k})
				out = append(out, fmt.Sprintf("%q %v stream compute=%d: %s units=%d", in, b, k, got, units))
			}
		}
	}
	return out
}

// dispatchDemandRuns returns the result, elements, error and units of the reader parses and the stream
// parses of c built with the settings: of each prefix of each input, after which the reader fails, and
// of each input under each Input limit up to its length, at each compute limit up to one past the
// units of the parse of the same text as a string, and without a limit.
func dispatchDemandRuns(t *testing.T, c codegentest.Case, s pass.Settings) []string {
	t.Helper()
	prog := compileDispatch(t, c, s)
	fail := errors.New("the reader fails")
	var out []string
	for _, in := range c.Inputs {
		for _, b := range dispatchBackends {
			for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
				sweep := func(name, text string, end error, limit uint64) {
					var total uint64
					// The error of the parse of the text alone does not matter: its units bound the sweep.
					_, _ = prog.ParseWith("", text, engine.ParseOptions{Backend: b, Unit: unit, Expectations: true, ComputeReport: &total})
					for k := uint64(0); k <= total+1; k++ {
						for _, stream := range []bool{false, true} {
							var r io.Reader = strings.NewReader(text)
							if end != nil {
								r = io.MultiReader(r, iotest.ErrReader(end))
							}
							r = iotest.OneByteReader(r)
							var units uint64
							o := engine.ParseOptions{Backend: b, Unit: unit, Expectations: true, ComputeReport: &units, Limits: sxirruntime.Limits{Compute: k, Input: limit}}
							var got []string
							var err error
							if stream {
								err = prog.ParseStreamWith("", r, func(n value.Node) error {
									got = append(got, codegentest.ResultJSON(n, nil))
									return nil
								}, o)
							} else {
								var n value.Node
								n, err = prog.ParseReaderWith("", r, o)
								got = append(got, codegentest.ResultJSON(n, nil))
							}
							out = append(out, fmt.Sprintf("%s %v unit=%v stream=%t compute=%d: %v err=%v units=%d", name, b, unit, stream, k, got, err, units))
						}
					}
				}
				for n := 0; n <= len(in); n++ {
					sweep(fmt.Sprintf("%q, then an error,", in[:n]), in[:n], fail, 0)
				}
				for n := 1; n <= len(in); n++ {
					sweep(fmt.Sprintf("%q with Input %d", in, n), in, nil, uint64(n))
				}
			}
		}
	}
	return out
}
