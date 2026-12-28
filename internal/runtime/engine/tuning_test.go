package engine

import (
	"reflect"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// tuningRunner is the program of a Document under test, which keeps the settings of its last parse.
type tuningRunner struct {
	document.Runner
	tune *state.Tuning
}

func (r tuningRunner) PrepareRun(b state.Backend, c *state.BudgetControl) (document.Runner, error) {
	active, err := r.Runner.PrepareRun(b, c)
	return tuningRunner{active, r.tune}, err
}

func (r tuningRunner) Run(p *state.Parser, b state.Backend, start string) (*valueimpl.Node, error) {
	*r.tune = *p.Tuning()
	return r.Runner.Run(p, b, start)
}

// TestDocumentAppliesTuning checks that a Document parse runs under the test-only settings of its options,
// every field of them, so that a test that compares two Documents with different settings compares two
// different parses.
func TestDocumentAppliesTuning(t *testing.T) {
	prog := mustCompile(t, `rule main = "a"*`)
	want := state.Tuning{ContextMemoOff: true, ContextMemoExamined: true, SkipOff: true, MinRec: 3}
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		var got state.Tuning
		o := ParseOptions{Backend: b, Tune: want}
		d := document.New(tuningRunner{prog, &got}, "main", b, o, state.NewControlledDocumentInput("aa", o.Unit, nil))
		if _, err := d.ParseWith(o); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%v: the parse runs under %+v, want %+v", b, got, want)
		}
	}
}
