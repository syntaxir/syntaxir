package compose

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// TestLexicalTwinStoresFarEvaluations checks which evaluations of a value-less lexical twin a call in a
// Document parse stores (spec/runtime/documents.md, Reuse Model): a match whose end is 16 position units
// or more past its start, and, of a twin that is a threshold rule, an evaluation that is long, whether or
// not it matched. Every other evaluation stores nothing, so the next call evaluates the body again. Each
// call looks its key up, leaves the position, the recovered errors and the expectations as a call that
// stores does, and never reads or marks the start table. Another rule that only Documents memoize stores
// every evaluation.
func TestLexicalTwinStoresFarEvaluations(t *testing.T) {
	const T = ref.ThresholdUnits
	for _, form := range []struct {
		name, fn string
		on       []string
	}{
		{"node", "memoized", []string{exec.Document, exec.Observe, exec.Budget, exec.Units}},
		{"engine", "engineCall", []string{exec.Document, exec.Missing, exec.Budget}},
	} {
		mod := Build()
		f := composition(t, mod, form.fn, form.on...)
		for _, c := range []struct {
			name             string
			lexical, reaches bool
			// The body moves over reach units to the end of a repetition and then to n units.
			reach, n   int64
			ok, stored bool
		}{
			{"a match of 15 units", true, false, 0, T - 1, true, false},
			{"a match of 16 units", true, false, 0, T, true, true},
			{"a match of 17 units", true, false, 0, T + 1, true, true},
			{"a failure after 17 units", true, false, 0, T + 1, false, false},
			{"a threshold rule: a repetition of 15 units", true, true, T - 1, T - 1, true, false},
			{"a threshold rule: a failure after a repetition of 15 units", true, true, T - 1, T + 1, false, false},
			{"a threshold rule: a failure after a repetition of 16 units", true, true, T, T, false, true},
			{"a threshold rule: a match of 2 units after a repetition of 16", true, true, T, 2, true, true},
			{"a threshold rule: a match of 16 units without a repetition", true, true, 0, T, true, true},
			{"not a threshold rule: a repetition is not asked", true, false, T, 2, true, false},
			{"another transient rule: a match of one unit", false, false, 0, 1, true, true},
			{"another transient rule: a failure", false, true, 0, 1, false, true},
		} {
			t.Run(form.name+"/"+c.name, func(t *testing.T) {
				m := newMachine()
				m.docActive = form.name == "node"
				r := &trule{id: 1, memo: true, lexical: c.lexical, reaches: c.reaches, body: func(m *machine) (any, bool) {
					start := m.pos()
					m.advance(c.reach)
					m.reach()
					m.expect("x")
					m.setPos(start + c.n)
					return nil, c.ok
				}}
				// An evaluation of another rule that was long leaves nothing to this one.
				m.thrLong = true
				for i := range 3 {
					if _, ok := callAt(t, mod, m, f, r, 5); ok != c.ok {
						t.Fatalf("call %d: success %v, want %v", i, ok, c.ok)
					}
					want := int64(5)
					if c.ok {
						want += c.n
					}
					if m.pos() != want {
						t.Errorf("call %d: position %d, want %d", i, m.pos(), want)
					}
					if m.farthest() != 5+c.reach || !slices.Equal(m.expected(), []string{"x"}) {
						t.Errorf("call %d: the record holds %d %v", i, m.farthest(), m.expected())
					}
					if len(m.saved) != 0 {
						t.Errorf("call %d: %d records left set aside", i, len(m.saved))
					}
				}
				runs := 3
				if c.stored {
					runs = 1
				}
				if r.runs != runs || m.lookups != 3 || len(m.marked) != 0 {
					t.Errorf("%d evaluations, %d lookups and %d marks, want %d, 3 and 0", r.runs, m.lookups, len(m.marked), runs)
				}
			})
		}
	}
}
