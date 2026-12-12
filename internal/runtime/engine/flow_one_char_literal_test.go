package engine_test

import (
	"errors"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestOneCharLiteralRepeatsCountAsClasses checks that a repetition of a literal of one character,
// case-insensitive or not, counts the compute units of the repetition of the class of the
// characters it matches, on every backend: it is a scan site where the class is one, and a run site
// nowhere (codegentest.OneCharLiteralRepeats).
func TestOneCharLiteralRepeatsCountAsClasses(t *testing.T) {
	literals, classes := codegentest.OneCharLiteralRepeats()
	units := func(c codegentest.Case, backend engine.Backend, in string) uint64 {
		t.Helper()
		p, err := compileTestSource(c.Src, "main")
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		var n uint64
		p.Parse(in, engine.WithBackend(backend), engine.Use(runtime.WithComputeReport(&n)))
		return n
	}
	for i, lit := range literals {
		for _, in := range lit.Inputs {
			want := units(classes[i], engine.Closure, in)
			for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
				if got := units(lit, backend, in); got != want {
					t.Errorf("%s, %s, input %q: %d units, the class counts %d", lit.Name, backend, in, got, want)
				}
				if got := units(classes[i], backend, in); got != want {
					t.Errorf("%s, %s, input %q: %d units, the closure counts %d", classes[i].Name, backend, in, got, want)
				}
			}
		}
	}
}

// TestOneCharLiteralRepeatExpectations checks that a repetition of a literal of one character, which
// is scanned as the class of the characters it matches, still names the literal where it stops, on
// every backend: as a scan site, as the repetition of a rule that calls a rule, and as the scan rule
// of alternatives skipped through their leading trivia, whose skips record what the scan would. The
// grammars are typed, so the rules whose values nothing uses are value-free and the repetitions are
// scans (pkg/compiler TestOneCharLiteralScanRuleGuardsTrivia finds the guards through trivia).
func TestOneCharLiteralRepeatExpectations(t *testing.T) {
	for _, c := range []struct {
		src  string
		want []string
	}{
		{"package t\n@start\nrule main string = r \"!\" => \"ok\"\nrule r = \"a\"i*", []string{`"!"`, `"a"i`}},
		{"package t\n@start\nrule main string = r \"!\" => \"ok\"\nrule r = w (\"a\" #ignorecase)*\nrule w = \"b\"?", []string{`"!"`, `"a"i`}},
		{"package t\n@start\nrule main string = (ws \"!\" / ws \"?\" / \"x\")* $$ => \"ok\"\nrule ws = \"a\"i*", []string{`"!"`, `"?"`, `"a"i`}},
	} {
		p, err := compileTestSource(c.src, "main")
		if err != nil {
			t.Fatalf("%q: %v", c.src, err)
		}
		for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			_, err := p.Parse("aAab", engine.WithBackend(backend), engine.WithExpectations())
			var se *value.SyntaxError
			if !errors.As(err, &se) {
				t.Fatalf("%q, %s: error %v, want a syntax error", c.src, backend, err)
			}
			if got := se.Expected; !slices.Equal(got, c.want) {
				t.Errorf("%q, %s: expected %q, want %q", c.src, backend, got, c.want)
			}
		}
	}
}
