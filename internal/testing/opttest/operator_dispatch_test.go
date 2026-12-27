package opttest

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/examinedref"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// TestOperatorDispatchEngines checks the dispatch tables of design record 087 (the setting
// operator-dispatch) on the engines, on the grammars at the edges of a table
// (codegentest.OperatorDispatchCases) and on the Operators Rules of the record's differential corpus
// (codegentest.OperatorCases). With the tables and without them, the closure engine and both VMs make
// the same of every input: the result, the expectations and the units of a parse, of a recognition
// and of a parse that may insert missing tokens; the exits of a traced parse, each with the input
// that its call examined; and the result and the statistics of a Document, parsed and parsed again
// after an insertion at each position, which reuses what the edit did not examine. The engines also
// agree with one another on what a parse returns.
func TestOperatorDispatchEngines(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(corepass.PassOperatorDispatch, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range append(codegentest.OperatorDispatchCases(), codegentest.OperatorCases()...) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			on, without := dispatchRuns(t, c, pass.Settings{}), dispatchRuns(t, c, off)
			for i := range on {
				if on[i] != without[i] {
					t.Errorf("with %s off the engines differ from the default build\n default %s\n off     %s", corepass.PassOperatorDispatch, on[i], without[i])
				}
			}
		})
	}
}

// dispatchRuns returns what the engines of c built with the settings make of each input, one line for
// each run.
func dispatchRuns(t *testing.T, c codegentest.Case, s pass.Settings) []string {
	t.Helper()
	g, err := compiletest.Parse(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := entry.Compile(g, entry.Options{Settings: s})
	if err != nil {
		t.Fatal(err)
	}
	backends := []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}
	var out []string
	for _, in := range c.Inputs {
		for _, mode := range []engine.ParseOptions{{}, {Recognize: true}, {MissingTokens: 2}} {
			var want string
			for _, b := range backends {
				o := mode
				var units uint64
				o.Backend, o.Expectations, o.ComputeReport = b, true, &units
				n, err := prog.ParseWith("", in, o)
				got := fmt.Sprintf("%s units=%d", codegentest.ResultJSON(n, err), units)
				if b == engine.Closure {
					want = got
					out = append(out, fmt.Sprintf("%q recognize=%t missing=%d: %s", in, mode.Recognize, mode.MissingTokens, got))
				} else if got != want {
					t.Errorf("%q recognize=%t missing=%d: %v differs from the closure engine\n closure %s\n %v %s", in, mode.Recognize, mode.MissingTokens, b, want, b, got)
				}
			}
		}
		for _, b := range backends {
			var units uint64
			var exits strings.Builder
			n, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, Expectations: true, ComputeReport: &units, Trace: func(e instrument.TraceEvent) {
				if o, ok := examinedref.ObservedOf(e); ok {
					fmt.Fprintf(&exits, " %+v", o)
				}
			}})
			out = append(out, fmt.Sprintf("%q %v traced: %s units=%d%s", in, b, codegentest.ResultJSON(n, err), units, exits.String()))
			for at := 0; at <= len(in); at++ {
				d, err := prog.NewDocumentWith("", in, engine.ParseOptions{Backend: b})
				if err != nil {
					out = append(out, fmt.Sprintf("%q %v document: %v", in, b, err))
					break
				}
				n, err := d.Parse()
				line := fmt.Sprintf("%q %v document: %s %+v", in, b, codegentest.ResultJSON(n, err), d.Stats())
				if err := d.Edit(at, 0, "+"); err != nil {
					// A position inside a character.
					out = append(out, line)
					continue
				}
				n, err = d.Parse()
				out = append(out, fmt.Sprintf("%s, with \"+\" inserted at %d: %s %+v", line, at, codegentest.ResultJSON(n, err), d.Stats()))
			}
		}
	}
	return out
}
